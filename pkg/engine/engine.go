package engine

import (
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Engine struct {
	// IO
	IO              IO
	baseIO          IO
	LogInput        bool
	logger          *sessionLogger
	resolvedGameDir string

	// Configuration
	GameDir  string
	BasePath string

	// Filesystem (read-only game data)
	GameFS fs.FS
	// StaticGameData is true when GameFS is an immutable embedded/encrypted blob
	// (WASM/embedded builds). Static definition caches and raw file contents can
	// be kept across turns because the source files cannot change at runtime.
	StaticGameData bool

	// Storage (mutable state persistence)
	Storage Storage

	// State
	mu                      sync.RWMutex
	Stack                   []string
	currentRoomName         string
	CurrentObjectName       string
	CurrentCommandVariables map[string]string
	LastInput               string
	TempVariables           map[string]string // In-memory temporary variables (&), cleared each interaction cycle
	quietVarErrors          bool              // Suppresses "variable not defined" diagnostics (used by the exists word)
	flowSignal              flowSignal
	interpretDepth          int       // Nesting depth of interpret() calls
	currentUser             string    // Canonical lowercase username of the currently logged in user (empty if none)
	currentDisplayName      string    // Original-cased display name from the account's _name field
	accountFingerprint      string    // Account record snapshot at login; changes revoke the session
	SessionID               string    // Unique ID for the session (used for temp files in MUD mode)
	MudMode                 bool      // If true, enables MUD specific logic (auth, persistence)
	Debug                   bool      // If true, enables debug/developer features
	Running                 bool      // If false, the game loop will exit
	quitOnce                sync.Once // Ensures quit logic runs only once

	// File Parsing State (Moved from parserAbstraction.go global)
	CurrentParseFile string
	CurrentLine      int
	CurrentStartCol  int
	CurrentEndCol    int
	ParseFileStack   []ParseFileStackItem
	LoopStateStack   []LoopState

	// I18n State
	Translations    map[i18nKey]map[string]string
	CurrentLanguage string

	// Script Words
	Words map[string]WordHandler

	// Input Commands
	// Input Commands
	InputCommands map[string]InputCommandHandler

	// Temp State for unauthenticated MUD users
	TempState map[string]string

	// Configuration Directories
	SaveDir  string
	I18nDir  string
	RoomsDir string

	// Cached Paths
	cachedGameFolderPath string
	cachedSaveFolderPath string
	cachedRoomsPath      string
	lastGameDir          string
	lastSaveDir          string
	lastSaveGameDir      string
	lastSaveBasePath     string
	lastRoomsDir         string
	lastRoomsGameDir     string
	lastBasePath         string
	lastRoomsBasePath    string

	// State Cache
	stateCache map[string]string
	isDirty    bool

	// Static Definition Caches
	aliasesCache        map[string]string
	phraseAliasesCache  []phraseAlias
	splitAliasesCache   []splitAlias
	ignoreLoaded        bool
	hasIgnore           bool
	ignoreCache         map[string]bool
	objectsCache        map[string]string
	configCache         map[string]string
	configOverrides     map[string]string
	objectCmdWordsCache map[string]bool
	globalWordsCache    map[string]wordEntry
	callbacksCache      map[string]wordEntry
	reportedWordErrors  map[string]bool
	sharedIndexCache    *sharedIndex

	// Static Game Data Caches (used when StaticGameData is true)
	rawFileCache         map[string][]byte
	roomAbstractionCache map[string]room
	fileTemplateCache    map[string]*fileTemplate
	globalCommandsCache  []cachedGlobalCommand
	roomNamesCache       []string
	gameFileExistsCache  map[string]bool

	// Runtime ambiguity candidates for ambiguous_objects word
	ambiguousObjects []string

	// Active room render ("look") frames for _before_look/_after_look
	// balancing when a room body triggers a transition mid-render.
	roomLookFrames []*roomLookFrame

	// Monotonic counter incremented whenever visible output is emitted.
	// Used to detect descriptions that rendered nothing (name fallback).
	outputCalls uint64

	// In-memory source buffers for inline e.interpret() unit tests without a file on disk
	inlineWaitBuffers map[string][]string
	inlineWaitSeq     int

	// MUD Manager
	Mud MudManager

	// In-memory failed-login throttling (never persisted to account files)
	loginThrottle *LoginThrottle

	// Optional AI Intent Resolver (injected by native hosts; nil on WASM/VM)
	aiResolver          AIResolver
	aiDefaultMode       AIMode
	aiTimeoutMs         int
	aiAttemptedThisTurn bool
}

type flowSignal uint8

const (
	flowNone flowSignal = iota
	flowBreak
	flowContinue
	flowReturn
	flowYield
)

type MudManager interface {
	Broadcast(roomName, message string)
	GetPlayersInRoom(roomName string) []string
	GetAllOnlineUsers() []string
	SendToUser(username, message string)
	LockFile(filePath string) func()
	ReadUserKeyValue(username, filePath, key string) (string, bool, error)
	WriteUserKeyValue(username, filePath, key, value string) error
	DeleteUserKeyValue(username, filePath, key string) error
}

// SessionTerminator is optionally implemented by a MudManager to invalidate
// older sessions when the same account logs in again.
type SessionTerminator interface {
	TerminateUserSessions(username, exceptSessionID string)
}

type ParseFileStackItem struct {
	File     string
	Line     int
	StartCol int
	EndCol   int
}

type LoopState struct {
	VariableName string
	Values       []string
	Index        int
}

func NewEngineWithStorage(ioInstance IO, gameDir string, logInput bool, mudMode bool, mudManager MudManager, storage Storage) (*Engine, error) {
	if gameDir == "" {
		gameDir = "data" // Use default from config (hardcoded here to avoid circular dep for now, but referenced from config.go ideally)
	}

	// Resolve gameDir:
	// 1. If absolute, use as is.
	// 2. Try relative to executable (preferred, allows running binary from anywhere).
	// 3. Fallback to raw path (relative to CWD).
	finalGameDir := gameDir
	if !filepath.IsAbs(gameDir) {
		ex, err := os.Executable()
		if err == nil {
			exePath := filepath.Join(filepath.Dir(ex), gameDir)
			// Check if it exists and is a directory
			if info, err := os.Stat(exePath); err == nil && info.IsDir() {
				finalGameDir = exePath
			}
		}
	}

	gameFS, err := NewDataFS(finalGameDir)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize game filesystem: %w", err)
	}
	return newEngine(ioInstance, gameDir, finalGameDir, gameFS, logInput, mudMode, mudManager, storage), nil
}

// NewEngineWithFS creates an Engine backed by a caller-supplied read-only game
// filesystem. It is used by the browser playground/WASM host to run game data
// that was compiled or supplied in memory instead of read from disk.
func NewEngineWithFS(ioInstance IO, gameDir string, gameFS fs.FS, logInput bool, mudMode bool, mudManager MudManager, storage Storage) (*Engine, error) {
	if gameDir == "" {
		gameDir = "data"
	}
	if gameFS == nil {
		return nil, fmt.Errorf("failed to initialize game filesystem: nil filesystem")
	}
	return newEngine(ioInstance, gameDir, gameDir, gameFS, logInput, mudMode, mudManager, storage), nil
}

func newEngine(ioInstance IO, gameDir, resolvedGameDir string, gameFS fs.FS, logInput, mudMode bool, mudManager MudManager, storage Storage) *Engine {
	staticGameData := false
	if _, ok := gameFS.(*EncryptedFS); ok {
		staticGameData = true
	}

	e := &Engine{
		IO:              ioInstance,
		baseIO:          ioInstance,
		GameDir:         gameDir, // Keep original simplified name/path for reference
		resolvedGameDir: resolvedGameDir,
		LogInput:        logInput,
		MudMode:         mudMode,
		Mud:             mudManager,
		GameFS:          gameFS,
		StaticGameData:  staticGameData,
		Storage:         storage,
		Running:         true,
		Stack:           []string{},
		LoopStateStack:  []LoopState{},
		Translations:    make(map[i18nKey]map[string]string),
		Words:           make(map[string]WordHandler),
		InputCommands:   make(map[string]InputCommandHandler),
		TempState:       make(map[string]string),
		TempVariables:   make(map[string]string),
		loginThrottle:   NewLoginThrottle(),
		SaveDir:         "save",
		I18nDir:         "i18n",
		RoomsDir:        "rooms",
	}
	if logInput && DevMode {
		_ = e.SetLogConfig(LogConfig{Mode: LogModeFull})
	}
	return e
}

// DebugAllowed reports whether --debug may be enabled for this game.
// Debug mode is refused for encrypted (embedded) games as a soft measure
// against one-flag cheating with a dev-capable binary; debug the plain
// data/ source instead.
func (e *Engine) DebugAllowed() bool {
	return e != nil && !e.StaticGameData
}

func (e *Engine) SetDebug(debug bool) {
	if debug && !e.DebugAllowed() {
		debug = false
	}
	e.Debug = debug
	if e.IsDebug() {
		e.RegisterDevCommands()
	}
}

func (e *Engine) bootstrapRuntime(lang string) {
	if !e.IsDebug() {
		log.SetOutput(io.Discard)
	}

	if lang == "" {
		lang = e.GetConfig("_language", "EN")
	}

	e.loadAndSetLanguage(lang)
	e.RegisterWords()
	e.RegisterInputCommands()
	e.RegisterUserCommands()
	e.RegisterMudCommands()
	if e.IsDebug() {
		e.RegisterDevCommands()
	}
}

// ResetSession deletes the current session's save file and clears cached state.
func (e *Engine) ResetSession() error {
	currentFile := e.getCurrentFilePath()
	var err error
	if !e.MudMode && e.Storage.Exists(currentFile) {
		err = e.Storage.Delete(currentFile)
	}
	e.mu.Lock()
	e.stateCache = nil
	e.isDirty = false
	e.mu.Unlock()
	if e.IO != nil {
		e.IO.SetChoices(nil)
	}
	return err
}

// ResumeSession prepares the runtime and either silently resumes an existing
// session save file (returning true) or initializes a new game (returning false).
func (e *Engine) ResumeSession(lang string) bool {
	e.bootstrapRuntime(lang)

	currentFile := e.getCurrentFilePath()
	if !e.MudMode && e.Storage.Exists(currentFile) {
		e.mu.Lock()
		e.stateCache = nil
		e.isDirty = false
		e.mu.Unlock()

		roomRef, ok := e.readKeyValue(currentFile, "$_room")
		if ok && roomRef != "" {
			e.SetScriptContext(roomRef, "")
		}
		e.syncPendingChoiceUI()
		return true
	}

	e.initNewGame()
	e.logFlushIntro()
	return false
}

func (e *Engine) Run(lang string) {
	defer e.CloseLogger()
	e.bootstrapRuntime(lang)
	e.initNewGame()
	e.logFlushIntro()
	e.gameLoop()
}

// RunSession runs the interactive game loop, resuming an existing named session
// if its save file already exists or initializing a new game otherwise.
func (e *Engine) RunSession(lang string) {
	defer e.CloseLogger()
	e.ResumeSession(lang)
	e.gameLoop()
}

// RunTurn executes a single player turn (including before_input/after_output
// callbacks, pending wait resolution, logging, and state flush).
func (e *Engine) RunTurn(input string) {
	e.clearStaticCaches()
	if !e.hasPendingWait() {
		e.executeCallback("_before_input")
		e.printStatusLine()
	}
	e.processTurnInput(input)
}

// printStatusLine runs the _status callback when enabled by config (_status true).
// On Go/C targets the callback output is printed as regular text.
func (e *Engine) printStatusLine() {
	if !e.StatusLineEnabled() {
		return
	}
	e.executeCallback("_status")
}

func (e *Engine) initNewGame() {
	e.LastInput = ""
	e.RegisterWords()
	e.RegisterInputCommands()
	e.RegisterUserCommands()
	e.RegisterMudCommands()
	if e.IsDebug() {
		e.RegisterDevCommands()
	}

	if e.IO != nil {
		e.IO.SetChoices(nil)
	}

	currentFile := e.getCurrentFilePath()

	// Remove current save file if it exists, BUT NOT IN MUD MODE (shared state handling)
	if !e.MudMode {
		if e.Storage.Exists(currentFile) {
			if err := e.Storage.Delete(currentFile); err != nil {
				log.Println("Warning: Could not delete current save file:", err)
			}
		}
	}

	e.mu.Lock()
	e.stateCache = nil
	e.isDirty = false
	e.mu.Unlock()
	e.roomLookFrames = nil

	startRoom := e.resolveStartRoom()
	startFile := strings.TrimPrefix(startRoom, "#") + ".if"

	e.writeKeyValue(e.getCurrentFilePath(), "$_player", defaultPlayerBase)
	e.writeKeyValue(e.getCurrentFilePath(), defaultPlayerBase+"$_location", startRoom)
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", startRoom)
	e.deleteKeyValue(e.getCurrentFilePath(), "$_focus")

	startPath := filepath.Join(e.getRoomsPath(), startFile)
	if _, err := e.readRoomFile(startPath, isMainRoomRef(startRoom)); err != nil {
		e.i18nError(ErrorReadingFile, err)
		e.Running = false
		return
	}

	// Set script context so room variables resolve correctly during interpretation
	e.SetScriptContext(startRoom, "")

	e.executeRoomLifecycle(startRoom, "_enter")

	e.renderCurrentRoomWithLook()

	// Execute _load callback in global context so variables are global.
	// Restore whatever room is now active (in case _load called goto or player_set).
	e.SetScriptContext("", "")
	e.executeCallback("_load")
	activeRoom, _ := e.readKeyValue(e.getCurrentFilePath(), "$_room")
	if activeRoom == "" {
		activeRoom = startRoom
	}
	e.SetScriptContext(activeRoom, "")

	e.printUsersInRoom()
	if err := e.FlushState(); err != nil {
		log.Println("Warning: Could not flush initial state cache to disk:", err)
	}
}

func (e *Engine) printUsersInRoom() {
	if !e.MudMode || e.Mud == nil {
		return
	}
	if !e.GetConfigBool("_mud_describe_room_players", true) {
		return
	}
	// List users in room
	players := e.Mud.GetPlayersInRoom(e.CurrentRoomName())
	for _, p := range players {
		if strings.EqualFold(p, e.CurrentUser()) {
			continue
		}
		msg := e.getTranslation(MudUserInRoom, p)
		e.printlnOut(msg)
	}
}

func (e *Engine) gameLoop() {
	for e.Running {
		e.clearStaticCaches()
		if !e.hasPendingWait() {
			e.executeCallback("_before_input")
		}
		e.printStatusLine()
		var input string
		var err error
		if e.isPendingPassword() {
			input, err = e.IO.ReadPassword()
		} else {
			input, err = e.getUserInput()
		}
		if !e.Running || err != nil {
			return
		}
		e.processTurnInput(input)
	}
}

func (e *Engine) processTurnInput(input string) {
	if e.MudMode && e.Mud != nil {
		if ts, ok := e.Mud.(TurnSerializer); ok {
			unlock := ts.LockTurn()
			defer unlock()
		}
	}
	trimmed := strings.TrimSpace(input)

	// If a multiple-choice dialog or typed '>' input is pending, validate/resolve it
	// without re-running before_input/after_input/before_output command hooks.
	if e.hasPendingWait() {
		isPassword := e.isPendingPassword()
		startRoom, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
		if !ok || startRoom == "" {
			startRoom = e.CurrentRoomName()
		}
		loggedInput := trimmed
		if isPassword {
			loggedInput = "<password>"
		}
		e.logBeginTurn(startRoom, loggedInput)

		if !isPassword && e.IsDebug() && e.handleDevInput(input) {
			e.logEndTurn(e.CurrentRoomName())
			if err := e.FlushState(); err != nil {
				log.Println("Warning: Could not flush state cache to disk:", err)
			}
			return
		}

		completed := e.resolvePendingWait(trimmed)
		if completed {
			e.executeCallback("_after_output")
			e.ClearTempVariables()
		}
		e.flushPreBlock()
		e.logEndTurn(e.CurrentRoomName())
		if err := e.FlushState(); err != nil {
			log.Println("Warning: Could not flush state cache to disk:", err)
		}
		if store := e.sharedStore(); store != nil {
			if err := store.FlushSharedState(); err != nil {
				log.Println("Warning: Could not flush shared world state to disk:", err)
			}
		}
		return
	}

	e.LastInput = trimmed
	e.executeCallback("_after_input")
	e.executeCallback("_before_output")

	roomRef, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
	startRoom := roomRef
	if !ok || startRoom == "" {
		startRoom = e.CurrentRoomName()
	}
	e.logBeginTurn(startRoom, e.LastInput)

	if !ok {
		e.i18nError(ErrorNoRoom)
		// Load the starting room to ensure it parses correctly
		_, _ = e.loadRoomAbstraction(roomRef, true)
		e.logEndTurn("")
		return
	}

	room, ok := e.loadRoomAbstraction(roomRef, true)
	if !ok {
		e.i18nError(ErrorLoadingRoom)
		e.logEndTurn("")
		return
	}

	// Set script context so variable resolution works correctly
	e.SetScriptContext(roomRef, "")

	// Seed temporary variables from room definitions at start of each cycle
	e.seedTempVariables(room)

	e.parseInputAbstraction(input, room)
	e.flushPreBlock()
	if !e.hasPendingWait() {
		e.executeCallback("_after_output")
		e.ClearTempVariables()
	}
	e.flushPreBlock()
	e.logEndTurn(e.CurrentRoomName())

	// Flush in-memory state cache (and any dirty shared world shards) to disk
	if err := e.FlushState(); err != nil {
		log.Println("Warning: Could not flush state cache to disk:", err)
	}
	if store := e.sharedStore(); store != nil {
		if err := store.FlushSharedState(); err != nil {
			log.Println("Warning: Could not flush shared world state to disk:", err)
		}
	}
}

func (e *Engine) getUserInput() (string, error) {
	prompt := e.GetPrompt()
	if e.IO != nil {
		e.IO.SetPrompt(prompt)
	}
	e.logPauseOutput(true)
	e.printOut("\n" + prompt)
	e.logPauseOutput(false)
	input, err := e.IO.ReadInput()
	if err != nil {
		e.i18nError(ErrorReadingInput, err)
		return "", err
	}

	return input, nil
}

func (e *Engine) setParseFileColumns(start, end int) {
	e.CurrentStartCol = start
	e.CurrentEndCol = end
}

func (e *Engine) setParseFileToken(token Token) {
	e.CurrentStartCol = token.StartPosition
	e.CurrentEndCol = token.EndPosition
}

// Filesystem Helpers

func (e *Engine) isGamePath(path string) (string, bool) {
	gameDir := e.getGameFolderPath()
	// Normalize paths for comparison
	cleanPath := filepath.Clean(path)
	cleanGameDir := filepath.Clean(gameDir)

	if strings.HasPrefix(cleanPath, cleanGameDir) {
		rel, err := filepath.Rel(cleanGameDir, cleanPath)
		if err == nil {
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}

func (e *Engine) ReadGameFile(path string) ([]byte, error) {
	if rel, ok := e.isGamePath(path); ok {
		if e.StaticGameData {
			e.mu.RLock()
			if data, ok := e.rawFileCache[rel]; ok {
				e.mu.RUnlock()
				return data, nil
			}
			e.mu.RUnlock()
		}

		data, err := fs.ReadFile(e.GameFS, rel)
		if err != nil {
			return nil, err
		}

		if e.StaticGameData {
			e.mu.Lock()
			if e.rawFileCache == nil {
				e.rawFileCache = make(map[string][]byte)
			}
			e.rawFileCache[rel] = data
			e.mu.Unlock()
		}
		return data, nil
	}
	return e.Storage.Read(path)
}

func (e *Engine) GameFileExists(path string) bool {
	if rel, ok := e.isGamePath(path); ok {
		if e.StaticGameData {
			e.mu.RLock()
			if exists, ok := e.gameFileExistsCache[rel]; ok {
				e.mu.RUnlock()
				return exists
			}
			e.mu.RUnlock()
		}
		f, err := e.GameFS.Open(rel)
		exists := err == nil
		if exists {
			f.Close()
		}
		if e.StaticGameData {
			e.mu.Lock()
			if e.gameFileExistsCache == nil {
				e.gameFileExistsCache = make(map[string]bool)
			}
			e.gameFileExistsCache[rel] = exists
			e.mu.Unlock()
		}
		return exists
	}
	return e.Storage.Exists(path)
}

func (e *Engine) ReadGameDir(path string) ([]fs.DirEntry, error) {
	if rel, ok := e.isGamePath(path); ok {
		return fs.ReadDir(e.GameFS, rel)
	}
	// Fallback to OS filesystem for non-game paths.
	// This path is unreachable in embedded/WASM builds where all game data is in GameFS.
	return os.ReadDir(path)
}

// ClearTempVariables clears all temporary variables at the end of an interaction cycle.
func (e *Engine) ClearTempVariables() {
	e.TempVariables = make(map[string]string)
}

// seedTempVariables loads default temporary variable values from room and object definitions.
// This is called at the start of each interaction cycle so &-variables reset to their defaults.
func (e *Engine) seedTempVariables(room room) {
	for key, value := range room.TempVariables {
		e.TempVariables[key] = value
	}
	for _, obj := range room.Objects {
		var chain []object
		visited := make(map[string]bool)
		curr, _ := effectiveObjectParent(obj.Name, obj.Parent)
		for depth := 0; curr != "" && depth < 32; depth++ {
			low := strings.ToLower(curr)
			if visited[low] {
				break
			}
			visited[low] = true
			parentObj, _, ok := e.loadGlobalObjectDef(curr)
			if !ok {
				break
			}
			chain = append(chain, parentObj)
			curr, _ = effectiveObjectParent(parentObj.Name, parentObj.Parent)
		}
		for i := len(chain) - 1; i >= 0; i-- {
			for key, value := range chain[i].TempVariables {
				e.TempVariables[key] = value
			}
		}
		for key, value := range obj.TempVariables {
			e.TempVariables[key] = value
		}
	}
}

func (e *Engine) CurrentRoomName() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.currentRoomName
}

func (e *Engine) SetCurrentRoomName(room string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.currentRoomName = room
}

func (e *Engine) CurrentUser() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.currentUser
}

// CurrentDisplayName returns the original-cased account _name, falling back to
// the canonical lowercase username when no display name is available.
func (e *Engine) CurrentDisplayName() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.currentDisplayName != "" {
		return e.currentDisplayName
	}
	return e.currentUser
}

func (e *Engine) SetCurrentUser(user string) {
	canonical := strings.ToLower(user)
	display := user
	fingerprint := ""
	if canonical != "" {
		if rec, err := e.readUserRecordFile(e.getUserFilePath(canonical)); err == nil {
			if rec.name != "" {
				display = rec.name
			}
			fingerprint = userRecordFingerprint(rec)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.currentUser = canonical
	e.currentDisplayName = display
	e.accountFingerprint = fingerprint
}

func (e *Engine) usernameFromSavePath(filePath string) (string, bool) {
	if !e.MudMode {
		return "", false
	}
	saveDir := e.getGameSaveFolderPath()
	rel, err := filepath.Rel(saveDir, filePath)
	if err != nil {
		return "", false
	}
	// If it's a direct child of the save folder and ends with .if
	if !strings.Contains(rel, string(filepath.Separator)) && strings.HasSuffix(rel, ".if") {
		username := strings.TrimSuffix(rel, ".if")
		return username, true
	}
	return "", false
}

func (e *Engine) clearStaticCaches() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.StaticGameData {
		// Game data is embedded and immutable: keep aliases, ignore words,
		// config, object/command caches, custom words, callbacks and templates.
		// Only per-turn word diagnostics reset.
		e.reportedWordErrors = nil
		return
	}
	e.aliasesCache = nil
	e.sharedIndexCache = nil
	e.phraseAliasesCache = nil
	e.splitAliasesCache = nil
	e.ignoreLoaded = false
	e.hasIgnore = false
	e.ignoreCache = nil
	e.objectsCache = nil
	e.configCache = nil
	e.objectCmdWordsCache = nil
	e.globalWordsCache = nil
	e.callbacksCache = nil
	e.reportedWordErrors = nil
	e.rawFileCache = nil
	e.roomAbstractionCache = nil
	e.fileTemplateCache = nil
	e.globalCommandsCache = nil
	e.roomNamesCache = nil
	e.gameFileExistsCache = nil
}
