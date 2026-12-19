package mudserver

import (
	"context"
	"crypto/rand"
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

	gameDir      string
	lang         string
	debug        bool
	tagsOverride string
	logConfig    engine.LogConfig
	aiClient     *ai.Client
}

func NewGameServer(gameDir, lang string) *GameServer {
	return &GameServer{
		Sessions:  make(map[string]*Session),
		fileLocks: make(map[string]*sync.Mutex),
		gameDir:   gameDir,
		lang:      lang,
		aiClient:  ai.DiscoverClient(),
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
			session.LastActive = time.Now()
			return session, nil
		}
	}

	sessionID = generateSessionID()
	webIO := NewWebIO()

	e, err := engine.NewEngine(webIO, s.gameDir, false, true, s)
	if err != nil {
		return nil, err
	}
	e.SessionID = sessionID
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
		Name:  "session_id",
		Value: sessionID,
		Path:  "/",
	})

	return session, nil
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
				players = append(players, sess.Engine.CurrentUser())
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
			players = append(players, sess.Engine.CurrentUser())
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

func (s *GameServer) CleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	for range ticker.C {
		s.Mu.Lock()
		now := time.Now()
		for id, sess := range s.Sessions {
			if now.Sub(sess.LastActive) > 30*time.Minute {
				log.Printf("Session %s timeout", id)
				sess.IO.Close()
				sess.Engine.CloseLogger()
				delete(s.Sessions, id)
			}
		}
		s.Mu.Unlock()
	}
}

func Run(args []string) {
	flags := flag.NewFlagSet("mud-server", flag.ExitOnError)
	lang := flags.String("lang", "EN", "Language setting for the game.")
	gameDir := flags.String("game", "data", "Setup the game directory.")
	port := flags.String("port", "8080", "Port to serve on")
	tagsFlag := flags.String("tags", "", "Enable/disable <#...#> output tags (true/false; default from config)")
	var debug bool
	var logModeStr, logName, logDir string
	if engine.DevMode {
		args = engine.NormalizeLogArgs(args)
		flags.BoolVar(&debug, "debug", false, "Enable debug features (dev build only)")
		flags.StringVar(&logModeStr, "log", "", "Enable session logging: full, misses, inputs (dev build only)")
		flags.StringVar(&logName, "log-name", "", "Optional name prefix for session log filename (dev build only)")
		flags.StringVar(&logDir, "log-dir", "", "Optional directory for session logs (dev build only)")
	}
	flags.Parse(args)
	tagsOverride := strings.TrimSpace(*tagsFlag)
	if tagsOverride != "" {
		if _, err := strconv.ParseBool(tagsOverride); err != nil {
			log.Fatalf("Invalid --tags value %q (use true or false)", tagsOverride)
		}
	}

	var logMode engine.LogMode
	if engine.DevMode {
		var err error
		logMode, err = engine.ParseLogMode(logModeStr)
		if err != nil {
			log.Fatalf("%v", err)
		}
	}

	cleanPort := strings.TrimPrefix(*port, ":")

	gameServer := NewGameServer(*gameDir, *lang)
	gameServer.SetTagsOverride(tagsOverride)
	gameServer.SetDebug(debug)
	if engine.DevMode && logMode != engine.LogModeOff {
		gameServer.SetLogConfig(engine.LogConfig{Mode: logMode, Name: logName, Dir: logDir})
	}
	go gameServer.CleanupLoop()

	mux := http.NewServeMux()
	mux.Handle("/", web.NewFileServer(*gameDir))

	mux.HandleFunc("/api/output", func(w http.ResponseWriter, r *http.Request) {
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
		session, err := gameServer.GetOrCreateSession(w, r)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to initialize game engine: %v", err), http.StatusInternalServerError)
			return
		}

		var req struct {
			Input string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}

		go func() {
			select {
			case session.IO.inputChan <- req.Input:
			case <-session.IO.done:
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}()
		w.WriteHeader(http.StatusOK)
	})

	srv := &http.Server{
		Addr:    ":" + cleanPort,
		Handler: mux,
	}

	go func() {
		log.Printf("Starting MUD server on http://localhost:%s", cleanPort)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("ListenAndServe: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down MUD server...")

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

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server graceful shutdown failed: %v", err)
	}

	log.Println("MUD server stopped cleanly")
}
