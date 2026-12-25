package mudserver

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/davidseegert/if-lang/pkg/ai"
	"github.com/davidseegert/if-lang/pkg/engine"
	"github.com/davidseegert/if-lang/pkg/web"
)

// WebIO implements engine.IO for web clients
type WebIO struct {
	inputChan chan string
	output    []string
	choices   []engine.ChoiceOption
	mu        sync.Mutex
	done      chan struct{}
}

func NewWebIO() *WebIO {
	return &WebIO{
		inputChan: make(chan string, 10), // Buffered input
		output:    []string{},
		choices:   nil,
		done:      make(chan struct{}),
	}
}

func (w *WebIO) bufferRaw(s string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.output = append(w.output, s)
}

func (w *WebIO) Print(args ...interface{}) {
	w.bufferRaw(fmt.Sprint(args...))
}

func (w *WebIO) Printf(format string, args ...interface{}) {
	w.bufferRaw(fmt.Sprintf(format, args...))
}

func (w *WebIO) Println(args ...interface{}) {
	w.bufferRaw(fmt.Sprint(args...) + "\n")
}

func (w *WebIO) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.done:
		// already closed
	default:
		close(w.done)
	}
}

func (w *WebIO) ReadInput() (string, error) {
	select {
	case input := <-w.inputChan:
		w.mu.Lock()
		w.output = append(w.output, input+"\n")
		w.mu.Unlock()
		return strings.TrimSpace(input) + "\n", nil
	case <-w.done:
		return "", errors.New("IO closed")
	}
}

func (w *WebIO) ReadPassword() (string, error) {
	w.mu.Lock()
	w.output = append(w.output, engine.ProtocolStart+" password_mode "+engine.ProtocolEnd)
	w.mu.Unlock()

	select {
	case input := <-w.inputChan:
		return strings.TrimSpace(input), nil
	case <-w.done:
		return "", errors.New("IO closed")
	}
}

func (w *WebIO) SetChoices(options []engine.ChoiceOption) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(options) == 0 {
		w.choices = nil
		return
	}
	w.choices = make([]engine.ChoiceOption, len(options))
	copy(w.choices, options)
}

func (w *WebIO) SetPrompt(prompt string) {}

func (w *WebIO) GetChoices() []engine.ChoiceOption {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.choices == nil {
		return []engine.ChoiceOption{}
	}
	res := make([]engine.ChoiceOption, len(w.choices))
	copy(res, w.choices)
	return res
}

func (w *WebIO) FlushOutput() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	res := w.output
	w.output = []string{}
	return res
}

// Session represents a connected user's game state
type Session struct {
	ID         string
	Engine     *engine.Engine
	IO         *WebIO
	LastActive time.Time
}

// GameServer manages sessions and implements MudManager
type GameServer struct {
	Sessions  map[string]*Session
	Mu        sync.RWMutex
	fileLocks map[string]*sync.Mutex
	locksMu   sync.Mutex

	turnMu     sync.Mutex
	worldMu    sync.Mutex
	worldStore *engine.WorldStore

	gameDir      string
	lang         string
	debug        bool
	tagsOverride string
	logConfig    engine.LogConfig
	aiClient     *ai.Client

	sessionTimeout time.Duration
	trustProxy     bool
	loginThrottle  *engine.LoginThrottle
	cleanupStop    chan struct{}
	cleanupOnce    sync.Once
}

func NewGameServer(gameDir, lang string) *GameServer {
	return &GameServer{
		Sessions:       make(map[string]*Session),
		fileLocks:      make(map[string]*sync.Mutex),
		gameDir:        gameDir,
		lang:           lang,
		aiClient:       ai.DiscoverClient(),
		sessionTimeout: 30 * time.Minute,
		loginThrottle:  engine.NewLoginThrottle(),
		cleanupStop:    make(chan struct{}),
	}
}

func (s *GameServer) SetDebug(debug bool) {
	s.debug = debug
}

func (s *GameServer) SetLogConfig(cfg engine.LogConfig) {
	s.logConfig = cfg
}

func (s *GameServer) SetTagsOverride(val string) {
	s.tagsOverride = val
}

func (s *GameServer) SetSessionTimeout(d time.Duration) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	if d > 0 {
		s.sessionTimeout = d
	}
}

func (s *GameServer) SetTrustProxy(trust bool) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.trustProxy = trust
}

// StopCleanup terminates the background session cleanup loop. Safe to call multiple times.
func (s *GameServer) StopCleanup() {
	s.cleanupOnce.Do(func() {
		close(s.cleanupStop)
	})
}

func generateSessionID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *GameServer) GetOrCreateSession(w http.ResponseWriter, r *http.Request) (*Session, error) {
	var sessionID string
	cookie, err := r.Cookie("session_id")
	if err == nil {
		sessionID = cookie.Value
	}

	s.Mu.Lock()
	defer s.Mu.Unlock()

	if sessionID != "" {
		if session, ok := s.Sessions[sessionID]; ok {
			if session.Engine.AccountChanged() {
				log.Printf("Session %s revoked after account change for user %s", sessionID, session.Engine.CurrentUser())
				delete(s.Sessions, sessionID)
				session.IO.Close()
				sessionID = ""
			} else {
				session.LastActive = time.Now()
				return session, nil
			}
		}
	}

	sessionID = generateSessionID()
	webIO := NewWebIO()

	e, err := engine.NewEngine(webIO, s.gameDir, false, true, s)
	if err != nil {
		return nil, err
	}
	if err := s.ensureWorldStore(e); err != nil {
		log.Printf("Warning: failed to initialize shared world store: %v", err)
	}
	e.SessionID = sessionID
	e.SetLoginThrottle(s.loginThrottle)
	if s.tagsOverride != "" {
		e.OverrideConfig("_tags", s.tagsOverride)
	}
	e.SetDebug(s.debug)
	if s.aiClient != nil {
		e.SetAIResolver(s.aiClient, s.aiClient.Mode, s.aiClient.TimeoutMs)
	}
	if engine.DevMode && s.logConfig.Mode != engine.LogModeOff {
		if err := e.SetLogConfig(s.logConfig); err != nil {
			log.Printf("Warning: failed to start session logger: %v", err)
		}
	}

	session := &Session{
		ID:         sessionID,
		Engine:     e,
		IO:         webIO,
		LastActive: time.Now(),
	}
	s.Sessions[sessionID] = session

	go e.Run(s.lang)

	http.SetCookie(w, &http.Cookie{
		Name:     "session_id",
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r, s.trustProxy),
	})

	return session, nil
}

// TerminateUserSessions closes other active sessions for username when a new
// login succeeds. The engine's own session (exceptSessionID) is kept.
func (s *GameServer) TerminateUserSessions(username, exceptSessionID string) {
	canonical := strings.ToLower(username)
	s.Mu.Lock()
	var terminated []*Session
	for id, sess := range s.Sessions {
		if id == exceptSessionID {
			continue
		}
		if strings.EqualFold(sess.Engine.CurrentUser(), canonical) {
			delete(s.Sessions, id)
			terminated = append(terminated, sess)
		}
	}
	s.Mu.Unlock()

	for _, sess := range terminated {
		log.Printf("Closing older session %s for user %s", sess.ID, canonical)
		sess.IO.Close()
	}
}

func (s *GameServer) Broadcast(roomName, message string) {
	s.Mu.RLock()
	defer s.Mu.RUnlock()

	for _, sess := range s.Sessions {
		if sess.Engine.CurrentRoomName() == roomName {
			sess.IO.Println("\n" + message)
		}
	}
}

func (s *GameServer) GetPlayersInRoom(roomName string) []string {
	s.Mu.RLock()
	defer s.Mu.RUnlock()

	var players []string
	for _, sess := range s.Sessions {
		if sess.Engine.CurrentRoomName() == roomName {
			if sess.Engine.CurrentUser() != "" {
				players = append(players, sess.Engine.CurrentDisplayName())
			}
		}
	}
	return players
}

func (s *GameServer) GetAllOnlineUsers() []string {
	s.Mu.RLock()
	defer s.Mu.RUnlock()

	var players []string
	for _, sess := range s.Sessions {
		if sess.Engine.CurrentUser() != "" {
			players = append(players, sess.Engine.CurrentDisplayName())
		}
	}
	return players
}

func (s *GameServer) SendToUser(username, message string) {
	s.Mu.RLock()
	defer s.Mu.RUnlock()

	for _, sess := range s.Sessions {
		if strings.EqualFold(sess.Engine.CurrentUser(), username) {
			sess.IO.Println("\n" + message)
		}
	}
}

func (s *GameServer) getOnlineSession(username string) *Session {
	s.Mu.RLock()
	defer s.Mu.RUnlock()
	for _, sess := range s.Sessions {
		if strings.EqualFold(sess.Engine.CurrentUser(), username) {
			return sess
		}
	}
	return nil
}

func (s *GameServer) LockFile(filePath string) func() {
	s.locksMu.Lock()
	if s.fileLocks == nil {
		s.fileLocks = make(map[string]*sync.Mutex)
	}
	mu, ok := s.fileLocks[filePath]
	if !ok {
		mu = &sync.Mutex{}
		s.fileLocks[filePath] = mu
	}
	s.locksMu.Unlock()

	mu.Lock()
	return func() {
		mu.Unlock()
	}
}

func (s *GameServer) ReadUserKeyValue(username, filePath, key string) (string, bool, error) {
	sess := s.getOnlineSession(username)
	if sess == nil {
		return "", false, fmt.Errorf("user %s is offline", username)
	}
	val, ok := sess.Engine.ReadKeyValueDirect(key)
	return val, ok, nil
}

func (s *GameServer) WriteUserKeyValue(username, filePath, key, value string) error {
	sess := s.getOnlineSession(username)
	if sess == nil {
		return fmt.Errorf("user %s is offline", username)
	}
	sess.Engine.WriteKeyValueDirect(key, value)
	return nil
}

func (s *GameServer) DeleteUserKeyValue(username, filePath, key string) error {
	sess := s.getOnlineSession(username)
	if sess == nil {
		return fmt.Errorf("user %s is offline", username)
	}
	sess.Engine.DeleteKeyValueDirect(key)
	return nil
}

// ensureWorldStore initializes the shared WorldStore once using the resolved
// game save layout from e.
func (s *GameServer) ensureWorldStore(e *engine.Engine) error {
	s.worldMu.Lock()
	defer s.worldMu.Unlock()
	if s.worldStore != nil {
		return nil
	}
	ws, err := engine.NewWorldStore(e.Storage, e.GetWorldDirPath())
	if err != nil {
		return err
	}
	s.worldStore = ws
	return nil
}

func (s *GameServer) getWorldStore() *engine.WorldStore {
	s.worldMu.Lock()
	defer s.worldMu.Unlock()
	return s.worldStore
}

// SetWorldStore allows tests or callers to supply a pre-initialized WorldStore.
func (s *GameServer) SetWorldStore(ws *engine.WorldStore) {
	s.worldMu.Lock()
	s.worldStore = ws
	s.worldMu.Unlock()
}

// LockTurn implements engine.TurnSerializer so multi-step scripts touching
// shared world state execute atomically across concurrent player sessions.
func (s *GameServer) LockTurn() func() {
	s.turnMu.Lock()
	return func() {
		s.turnMu.Unlock()
	}
}

func (s *GameServer) ReadSharedKeyValue(key string) (string, bool) {
	ws := s.getWorldStore()
	if ws == nil {
		return "", false
	}
	return ws.ReadSharedKeyValue(key)
}

func (s *GameServer) WriteSharedKeyValue(key, value string) {
	ws := s.getWorldStore()
	if ws == nil {
		return
	}
	ws.WriteSharedKeyValue(key, value)
}

func (s *GameServer) DeleteSharedKeyValue(key string) {
	ws := s.getWorldStore()
	if ws == nil {
		return
	}
	ws.DeleteSharedKeyValue(key)
}

func (s *GameServer) SnapshotSharedState() map[string]string {
	ws := s.getWorldStore()
	if ws == nil {
		return map[string]string{}
	}
	return ws.SnapshotSharedState()
}

func (s *GameServer) RewriteSharedValue(oldValue, newValue string) {
	ws := s.getWorldStore()
	if ws == nil {
		return
	}
	ws.RewriteSharedValue(oldValue, newValue)
}

func (s *GameServer) UnsetSharedByValue(value string) {
	ws := s.getWorldStore()
	if ws == nil {
		return
	}
	ws.UnsetSharedByValue(value)
}

func (s *GameServer) FlushSharedState() error {
	ws := s.getWorldStore()
	if ws == nil {
		return nil
	}
	return ws.FlushSharedState()
}

func (s *GameServer) CleanupLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.cleanupStop:
			return
		case now := <-ticker.C:
			s.cleanupExpiredSessions(now)
		}
	}
}

func (s *GameServer) cleanupExpiredSessions(now time.Time) {
	s.Mu.Lock()
	timeout := s.sessionTimeout
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	var expired []*Session
	for id, sess := range s.Sessions {
		if now.Sub(sess.LastActive) > timeout {
			delete(s.Sessions, id)
			expired = append(expired, sess)
		}
	}
	s.Mu.Unlock()

	for _, sess := range expired {
		log.Printf("Session %s timeout", sess.ID)
		sess.Engine.ReleaseSharedOnDisconnect()
		sess.IO.Close()
		sess.Engine.CloseLogger()
		if err := sess.Engine.FlushState(); err != nil {
			log.Printf("Error flushing state for user %s: %v", sess.Engine.CurrentUser(), err)
		}
	}
	if len(expired) > 0 {
		if err := s.FlushSharedState(); err != nil {
			log.Printf("Error flushing shared world state: %v", err)
		}
	}
}

func setAPIHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
}

func isSecureRequest(r *http.Request, trustProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	if trustProxy {
		proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])
		return strings.EqualFold(proto, "https")
	}
	return false
}

func withSecurityHeaders(next http.Handler, trustProxy bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if isSecureRequest(r, trustProxy) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func Run(args []string) {
	flags := flag.NewFlagSet("mud-server", flag.ExitOnError)
	lang := flags.String("lang", "EN", "Language setting for the game.")
	gameDir := flags.String("game", "data", "Setup the game directory.")
	port := flags.String("port", "8080", "HTTP port to serve on (use off to disable HTTP)")
	tlsPort := flags.String("tls-port", "", "HTTPS port to serve on (requires -tls-cert and -tls-key)")
	tlsCert := flags.String("tls-cert", "", "Path to PEM TLS certificate for -tls-port")
	tlsKey := flags.String("tls-key", "", "Path to PEM TLS private key for -tls-port")
	trustProxy := flags.Bool("trust-proxy", false, "Trust X-Forwarded-Proto from a reverse proxy for Secure cookies/HSTS")
	sessionTimeout := flags.Duration("session-timeout", 30*time.Minute, "Disconnect idle MUD sessions after this duration")
	setPassword := flags.Bool("set-password", false, "Reset an existing user's password and exit: -set-password <username> <new-password>")
	setName := flags.Bool("set-name", false, "Rename an existing user and exit: -set-name <username> <new-name>")
	resetWorld := flags.Bool("reset-world", false, "Reset shared world state (_world/) and exit")
	tagsFlag := flags.String("tags", "", "Enable/disable <#...#> output tags (true/false; default from config)")
	var debug bool
	var logModeStr, logName, logDir string
	if engine.DevMode {
		args = engine.NormalizeLogArgs(args)
		flags.BoolVar(&debug, "debug", false, "Enable debug features (dev build only; unavailable for encrypted games)")
		flags.StringVar(&logModeStr, "log", "", "Enable session logging: full, misses, inputs (dev build only)")
		flags.StringVar(&logName, "log-name", "", "Optional name prefix for session log filename (dev build only)")
		flags.StringVar(&logDir, "log-dir", "", "Optional directory for session logs (dev build only)")
	}
	flags.Parse(args)
	if *resetWorld {
		adminEngine, err := engine.NewEngine(nil, *gameDir, false, true, nil)
		if err != nil {
			log.Fatalf("Failed to initialize engine: %v", err)
		}
		ws, err := engine.NewWorldStore(adminEngine.Storage, adminEngine.GetWorldDirPath())
		if err != nil {
			log.Fatalf("Failed to open world store: %v", err)
		}
		if err := ws.Reset(); err != nil {
			log.Fatalf("Failed to reset shared world state: %v", err)
		}
		fmt.Printf("Shared world state reset: %s\n", adminEngine.GetWorldDirPath())
		return
	}
	if *setPassword || *setName {
		if *setPassword && *setName {
			log.Fatalf("Use only one of -set-password or -set-name")
		}
		rest := flags.Args()
		if len(rest) != 2 || strings.TrimSpace(rest[0]) == "" || rest[1] == "" {
			if *setName {
				log.Fatalf("Usage: -set-name <username> <new-name>")
			}
			log.Fatalf("Usage: -set-password <username> <new-password>")
		}
		adminEngine, err := engine.NewEngine(nil, *gameDir, false, true, nil)
		if err != nil {
			log.Fatalf("Failed to initialize engine: %v", err)
		}
		if *setName {
			if err := adminEngine.RenameUser(rest[0], rest[1]); err != nil {
				log.Fatalf("Failed to rename user %q: %v", rest[0], err)
			}
			fmt.Printf("Name updated for %s -> %s\n", rest[0], rest[1])
			return
		}
		if err := adminEngine.ResetUserPassword(rest[0], rest[1]); err != nil {
			log.Fatalf("Failed to reset password for %q: %v", rest[0], err)
		}
		fmt.Printf("Password updated for %s\n", rest[0])
		return
	}
	tagsOverride := strings.TrimSpace(*tagsFlag)
	if tagsOverride != "" {
		b, err := strconv.ParseBool(tagsOverride)
		if err != nil {
			log.Fatalf("Invalid --tags value %q (use true or false)", tagsOverride)
		}
		tagsOverride = strconv.FormatBool(b)
	}

	var logMode engine.LogMode
	if engine.DevMode {
		var err error
		logMode, err = engine.ParseLogMode(logModeStr)
		if err != nil {
			log.Fatalf("%v", err)
		}
	}

	cleanPort := strings.TrimSpace(strings.TrimPrefix(*port, ":"))
	httpDisabled := cleanPort == "" || strings.EqualFold(cleanPort, "off")
	cleanTLSPort := strings.TrimSpace(strings.TrimPrefix(*tlsPort, ":"))
	tlsCertPath := strings.TrimSpace(*tlsCert)
	tlsKeyPath := strings.TrimSpace(*tlsKey)
	useTLS := cleanTLSPort != ""
	if useTLS && (tlsCertPath == "" || tlsKeyPath == "") {
		log.Fatalf("Both -tls-cert and -tls-key are required with -tls-port")
	}
	if !useTLS && (tlsCertPath != "" || tlsKeyPath != "") {
		log.Fatalf("Set -tls-port to enable HTTPS with -tls-cert and -tls-key")
	}
	if httpDisabled && !useTLS {
		log.Fatalf("At least one of -port (HTTP) or -tls-port (HTTPS) must be enabled")
	}
	if *sessionTimeout <= 0 {
		log.Fatalf("Invalid -session-timeout value %q (use a positive duration such as 30m)", *sessionTimeout)
	}

	if debug {
		probe, err := engine.NewEngine(nil, *gameDir, false, true, nil)
		if err != nil {
			log.Fatalf("Initialization failed: %v", err)
		}
		if !probe.DebugAllowed() {
			log.Fatalf("--debug is unavailable for encrypted games (debug the plain data/ source instead)")
		}
	}

	gameServer := NewGameServer(*gameDir, *lang)
	gameServer.SetTagsOverride(tagsOverride)
	gameServer.SetDebug(debug)
	gameServer.SetSessionTimeout(*sessionTimeout)
	gameServer.SetTrustProxy(*trustProxy)
	if engine.DevMode && logMode != engine.LogModeOff {
		gameServer.SetLogConfig(engine.LogConfig{Mode: logMode, Name: logName, Dir: logDir})
	}
	go gameServer.CleanupLoop()

	mux := http.NewServeMux()
	mux.Handle("/", web.NewFileServer(*gameDir))

	mux.HandleFunc("/api/output", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		setAPIHeaders(w)
		session, err := gameServer.GetOrCreateSession(w, r)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to initialize game engine: %v", err), http.StatusInternalServerError)
			return
		}

		out := session.IO.FlushOutput()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})

	mux.HandleFunc("/api/choices", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		setAPIHeaders(w)
		session, err := gameServer.GetOrCreateSession(w, r)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to initialize game engine: %v", err), http.StatusInternalServerError)
			return
		}

		choices := session.IO.GetChoices()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(choices)
	})

	mux.HandleFunc("/api/input", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		setAPIHeaders(w)
		session, err := gameServer.GetOrCreateSession(w, r)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to initialize game engine: %v", err), http.StatusInternalServerError)
			return
		}

		var req struct {
			Input string `json:"input"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(req.Input) > 16<<10 {
			http.Error(w, "input too large", http.StatusRequestEntityTooLarge)
			return
		}

		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case session.IO.inputChan <- req.Input:
			w.WriteHeader(http.StatusOK)
		case <-session.IO.done:
			http.Error(w, "session closed", http.StatusGone)
		case <-r.Context().Done():
		case <-timer.C:
			http.Error(w, "input queue full", http.StatusServiceUnavailable)
		}
	})

	perIPLimiter := newRateLimiter(defaultPerIPRate, defaultPerIPBurst, time.Now)
	globalLimiter := newRateLimiter(defaultGlobalRate, defaultGlobalBurst, time.Now)
	apiLimited := withRateLimit(mux, perIPLimiter, globalLimiter, *trustProxy)
	handler := withSecurityHeaders(apiLimited, *trustProxy)
	newHTTPServer := func(addr string) *http.Server {
		return &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    1 << 20,
		}
	}

	var servers []*http.Server
	if !httpDisabled {
		srv := newHTTPServer(":" + cleanPort)
		servers = append(servers, srv)
		go func() {
			log.Printf("Starting MUD server on http://localhost:%s", cleanPort)
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("ListenAndServe: %v", err)
			}
		}()
	}
	if useTLS {
		srv := newHTTPServer(":" + cleanTLSPort)
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		servers = append(servers, srv)
		go func() {
			log.Printf("Starting MUD server on https://localhost:%s", cleanTLSPort)
			if err := srv.ListenAndServeTLS(tlsCertPath, tlsKeyPath); err != nil && err != http.ErrServerClosed {
				log.Fatalf("ListenAndServeTLS: %v", err)
			}
		}()
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down MUD server...")
	gameServer.StopCleanup()

	gameServer.Mu.Lock()
	for id, sess := range gameServer.Sessions {
		log.Printf("Closing session %s and flushing state for user %s", id, sess.Engine.CurrentUser())
		sess.IO.Close()
		sess.Engine.CloseLogger()
		if err := sess.Engine.FlushState(); err != nil {
			log.Printf("Error flushing state for user %s: %v", sess.Engine.CurrentUser(), err)
		}
	}
	gameServer.Mu.Unlock()
	if err := gameServer.FlushSharedState(); err != nil {
		log.Printf("Error flushing shared world state: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("Server graceful shutdown failed: %v", err)
		}
	}

	log.Println("MUD server stopped cleanly")
}
