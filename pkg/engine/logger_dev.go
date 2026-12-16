//go:build dev && !js

package engine

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type sessionLogger struct {
	mu            sync.Mutex
	mode          LogMode
	name          string
	dir           string
	filePath      string
	file          *os.File
	paused        bool
	inTurn        bool
	turnNum       int
	lastInputRoom string
	introBuf      strings.Builder
	turnStartRoom string
	turnInput     string
	turnOut       strings.Builder
	missKey       string
	missCmd       string
	missObj       string
	missObjects   string
	skipTurn      bool
}

type loggingIO struct {
	base   IO
	engine *Engine
}

func (l *loggingIO) captureOutput(raw string, addNewline bool) {
	if l.engine == nil {
		return
	}
	lg := l.engine.logger
	if lg == nil {
		return
	}
	filtered := FilterProtocol(raw)
	if addNewline {
		if raw != "" && filtered == "" {
			return
		}
		filtered += "\n"
	} else if filtered == "" {
		return
	}

	lg.mu.Lock()
	defer lg.mu.Unlock()
	if lg.file == nil || lg.paused || lg.mode != LogModeFull {
		return
	}
	if lg.inTurn {
		lg.turnOut.WriteString(filtered)
	} else {
		lg.introBuf.WriteString(filtered)
	}
}

func (l *loggingIO) Print(args ...interface{}) {
	raw := fmt.Sprint(args...)
	l.base.Print(args...)
	l.captureOutput(raw, false)
}

func (l *loggingIO) Printf(format string, args ...interface{}) {
	raw := fmt.Sprintf(format, args...)
	l.base.Printf(format, args...)
	l.captureOutput(raw, false)
}

func (l *loggingIO) Println(args ...interface{}) {
	raw := fmt.Sprint(args...)
	l.base.Println(args...)
	l.captureOutput(raw, true)
}

func (l *loggingIO) ReadInput() (string, error) {
	return l.base.ReadInput()
}

func (l *loggingIO) ReadPassword() (string, error) {
	// Never log passwords.
	return l.base.ReadPassword()
}

func (l *loggingIO) SetPrompt(prompt string) {
	l.base.SetPrompt(prompt)
}

func (l *loggingIO) SetChoices(options []ChoiceOption) {
	l.base.SetChoices(options)
}

func isParserMissKey(key string) bool {
	switch key {
	case "_message_unknown_command",
		"_message_object_not_found",
		"_message_cant_do_that",
		"_message_missing_object",
		"_message_ambiguous":
		return true
	default:
		return false
	}
}

func sanitizeLogName(name string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.TrimSpace(name) {
		isAllowed := (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			r == '-' || r == '_'
		if isAllowed {
			if r == '_' {
				if prevUnderscore {
					continue
				}
				prevUnderscore = true
			} else {
				prevUnderscore = false
			}
			b.WriteRune(r)
		} else {
			if !prevUnderscore {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

func (e *Engine) resolveLogDir(override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	if e.BasePath != "" {
		return filepath.Join(e.BasePath, "log")
	}
	gameDir := e.resolvedGameDir
	if gameDir == "" {
		gameDir = e.GameDir
	}
	if gameDir == "" {
		gameDir = "data"
	}
	return filepath.Join(filepath.Dir(filepath.Clean(gameDir)), "log")
}

func (e *Engine) openUniqueLogFile(dir, sanitizedName string, now time.Time) (*os.File, string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, "", err
	}

	var parts []string
	if sanitizedName != "" {
		parts = append(parts, sanitizedName)
	}
	if e.MudMode && e.SessionID != "" {
		sessPrefix := e.SessionID
		if len(sessPrefix) > 8 {
			sessPrefix = sessPrefix[:8]
		}
		parts = append(parts, sessPrefix)
	}
	parts = append(parts, now.Format("2006-01-02_15-04-05"))
	stem := strings.Join(parts, "_")

	for suffix := 1; ; suffix++ {
		filename := stem + ".log"
		if suffix > 1 {
			filename = fmt.Sprintf("%s_%d.log", stem, suffix)
		}
		fullPath := filepath.Join(dir, filename)
		f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			return f, fullPath, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
	}
}

func scanExistingLogState(path string) (maxTurn int, lastRoom string) {
	f, err := os.Open(path)
	if err != nil {
		return 0, ""
	}
	defer f.Close()

	inputLines := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if idx := strings.Index(line, "[turn "); idx >= 0 {
			rest := line[idx+len("[turn "):]
			if end := strings.IndexByte(rest, ']'); end > 0 {
				if n, err := strconv.Atoi(rest[:end]); err == nil && n > maxTurn {
					maxTurn = n
				}
			}
		}
		if strings.HasPrefix(line, "# #") {
			lastRoom = strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
		if strings.HasPrefix(line, "> ") {
			inputLines++
		}
	}
	if maxTurn == 0 && inputLines > 0 {
		maxTurn = inputLines
	}
	return maxTurn, lastRoom
}

func (e *Engine) buildLogHeader(now time.Time, mode LogMode, sanitizedName string) string {
	gameName := filepath.Base(filepath.Clean(e.GameDir))
	if gameName == "" || gameName == "." {
		gameName = "data"
	}
	var header strings.Builder
	fmt.Fprintf(&header, "# session: %s | game: %s | mode: %s", now.Format("2006-01-02 15:04:05"), gameName, mode)
	if sanitizedName != "" {
		fmt.Fprintf(&header, " | name: %s", sanitizedName)
	}
	if e.MudMode && e.SessionID != "" {
		fmt.Fprintf(&header, " | session: %s", e.SessionID)
	}
	header.WriteByte('\n')
	return header.String()
}

func (e *Engine) baseIOInstance() IO {
	if e.baseIO != nil {
		return e.baseIO
	}
	if lio, ok := e.IO.(*loggingIO); ok {
		return lio.base
	}
	return e.IO
}

// SetLogConfig starts, reconfigures, or stops dev-build session logging.
func (e *Engine) SetLogConfig(cfg LogConfig) error {
	mode, err := ParseLogMode(string(cfg.Mode))
	if err != nil {
		return err
	}
	if mode == LogModeOff {
		e.CloseLogger()
		return nil
	}

	dir := e.resolveLogDir(cfg.Dir)
	sanitizedName := sanitizeLogName(cfg.Name)

	if e.logger != nil {
		e.logger.mu.Lock()
		canReuse := e.logger.file != nil && e.logger.dir == dir && sanitizedName == "" && !cfg.Append && !cfg.Reset
		if canReuse {
			e.logger.mode = mode
			_, writeErr := e.logger.file.WriteString(fmt.Sprintf("# mode: %s\n", mode))
			e.logger.mu.Unlock()
			return writeErr
		}
		e.logger.mu.Unlock()
		e.CloseLogger()
	}

	now := time.Now()
	var f *os.File
	var fullPath string
	var startTurn int
	var lastRoom string

	if cfg.Append {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		label := sanitizedName
		if label == "" {
			label = sanitizeLogName(e.SessionID)
		}
		if label == "" {
			label = "session"
		}
		fullPath = filepath.Join(dir, label+".log")

		_, statErr := os.Stat(fullPath)
		fileExists := statErr == nil
		if cfg.Reset || !fileExists {
			f, err = os.OpenFile(fullPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
			if err != nil {
				return err
			}
			if _, err := f.WriteString(e.buildLogHeader(now, mode, label)); err != nil {
				f.Close()
				return err
			}
		} else {
			startTurn, lastRoom = scanExistingLogState(fullPath)
			f, err = os.OpenFile(fullPath, os.O_APPEND|os.O_WRONLY, 0644)
			if err != nil {
				return err
			}
		}
	} else {
		f, fullPath, err = e.openUniqueLogFile(dir, sanitizedName, now)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(e.buildLogHeader(now, mode, sanitizedName)); err != nil {
			f.Close()
			return err
		}
	}

	e.logger = &sessionLogger{
		mode:          mode,
		name:          sanitizedName,
		dir:           dir,
		filePath:      fullPath,
		file:          f,
		turnNum:       startTurn,
		lastInputRoom: lastRoom,
	}

	base := e.baseIOInstance()
	e.baseIO = base
	if base != nil {
		e.IO = &loggingIO{base: base, engine: e}
	}
	return nil
}

// CloseLogger closes the active session log file and restores the unwrapped IO.
func (e *Engine) CloseLogger() {
	if e.logger != nil {
		e.logger.mu.Lock()
		if e.logger.file != nil {
			_ = e.logger.file.Close()
			e.logger.file = nil
		}
		e.logger.mu.Unlock()
		e.logger = nil
	}
	if e.baseIO != nil {
		e.IO = e.baseIO
	}
}

// LogStatus returns the active logging mode and file path.
func (e *Engine) LogStatus() (LogMode, string) {
	if e.logger == nil {
		return LogModeOff, ""
	}
	e.logger.mu.Lock()
	defer e.logger.mu.Unlock()
	if e.logger.file == nil {
		return LogModeOff, ""
	}
	return e.logger.mode, e.logger.filePath
}

// LogNote appends a manual playtester note into the active session log.
func (e *Engine) LogNote(text string) error {
	if e.logger == nil {
		return errors.New("logging is not active")
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return errors.New("note text is empty")
	}
	roomName := e.CurrentRoomName()
	if roomName == "" {
		roomName = "-"
	}

	e.logger.mu.Lock()
	defer e.logger.mu.Unlock()
	if e.logger.file == nil {
		return errors.New("logging is not active")
	}
	_, err := e.logger.file.WriteString(fmt.Sprintf("[note | turn %d | %s] %s\n", e.logger.turnNum, roomName, trimmed))
	return err
}

func (e *Engine) logPauseOutput(paused bool) {
	if e.logger == nil {
		return
	}
	e.logger.mu.Lock()
	e.logger.paused = paused
	e.logger.mu.Unlock()
}

func (e *Engine) logFlushIntro() {
	if e.logger == nil {
		return
	}
	startRoom := e.CurrentRoomName()

	e.logger.mu.Lock()
	defer e.logger.mu.Unlock()
	if e.logger.file == nil {
		return
	}

	introText := strings.TrimSpace(e.logger.introBuf.String())
	e.logger.introBuf.Reset()

	if e.logger.mode == LogModeFull && introText != "" {
		var b strings.Builder
		if startRoom != "" {
			fmt.Fprintf(&b, "--- [intro] %s ---\n", startRoom)
		} else {
			b.WriteString("--- [intro] ---\n")
		}
		b.WriteString(introText)
		b.WriteString("\n\n")
		_, _ = e.logger.file.WriteString(b.String())
	}
}

func (e *Engine) logBeginTurn(room, input string) {
	if e.logger == nil {
		return
	}
	e.logger.mu.Lock()
	defer e.logger.mu.Unlock()
	if e.logger.file == nil {
		return
	}
	e.logger.turnNum++
	e.logger.inTurn = true
	e.logger.turnStartRoom = room
	e.logger.turnInput = input
	e.logger.turnOut.Reset()
	e.logger.missKey = ""
	e.logger.missCmd = ""
	e.logger.missObj = ""
	e.logger.missObjects = ""
	e.logger.skipTurn = false
}

func (e *Engine) logRecordConfigMessage(key string) {
	if e.logger == nil || !isParserMissKey(key) {
		return
	}
	cmd := e.TempVariables["_command"]
	obj := e.TempVariables["_object"]
	objs := e.TempVariables["_objects"]

	e.logger.mu.Lock()
	defer e.logger.mu.Unlock()
	if e.logger.file == nil || !e.logger.inTurn {
		return
	}
	e.logger.missKey = key
	e.logger.missCmd = cmd
	e.logger.missObj = obj
	e.logger.missObjects = objs
}

func (e *Engine) logSkipCurrentTurn() {
	if e.logger == nil {
		return
	}
	e.logger.mu.Lock()
	if e.logger.inTurn {
		e.logger.skipTurn = true
	}
	e.logger.mu.Unlock()
}

func formatMissDetails(cmd, obj, objs string) string {
	var parts []string
	if cmd != "" {
		parts = append(parts, "cmd="+cmd)
	}
	if obj != "" {
		parts = append(parts, "obj="+obj)
	}
	if objs != "" {
		parts = append(parts, "objects="+objs)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " ") + ")"
}

func (e *Engine) logEndTurn(endRoom string) {
	if e.logger == nil {
		return
	}
	var userTag string
	if e.MudMode && e.CurrentUser() != "" {
		userTag = " (@" + e.CurrentUser() + ")"
	}

	e.logger.mu.Lock()
	defer e.logger.mu.Unlock()
	if e.logger.file == nil || !e.logger.inTurn {
		return
	}
	e.logger.inTurn = false
	if e.logger.skipTurn {
		e.logger.turnOut.Reset()
		return
	}

	detail := formatMissDetails(e.logger.missCmd, e.logger.missObj, e.logger.missObjects)
	startRoom := e.logger.turnStartRoom

	switch e.logger.mode {
	case LogModeFull:
		var b strings.Builder
		roomLabel := startRoom
		if roomLabel == "" {
			roomLabel = "-"
		}
		if endRoom != "" && endRoom != startRoom {
			roomLabel = roomLabel + " -> " + endRoom
		}
		fmt.Fprintf(&b, "--- [turn %d] %s%s ---\n", e.logger.turnNum, roomLabel, userTag)
		fmt.Fprintf(&b, "> %s\n", e.logger.turnInput)
		if e.logger.missKey != "" {
			fmt.Fprintf(&b, "[miss: %s%s]\n", e.logger.missKey, detail)
		}
		outText := strings.TrimSpace(e.logger.turnOut.String())
		if outText != "" {
			b.WriteString(outText)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
		_, _ = e.logger.file.WriteString(b.String())

	case LogModeMisses:
		if e.logger.missKey != "" {
			roomLabel := startRoom
			if roomLabel == "" {
				roomLabel = "-"
			}
			line := fmt.Sprintf("[turn %d] %s%s | > %s | %s%s\n",
				e.logger.turnNum, roomLabel, userTag, e.logger.turnInput, e.logger.missKey, detail)
			_, _ = e.logger.file.WriteString(line)
		}

	case LogModeInputs:
		var b strings.Builder
		if startRoom != "" && startRoom != e.logger.lastInputRoom {
			fmt.Fprintf(&b, "# %s\n", startRoom)
			e.logger.lastInputRoom = startRoom
		}
		fmt.Fprintf(&b, "> %s\n", e.logger.turnInput)
		_, _ = e.logger.file.WriteString(b.String())
	}

	e.logger.turnOut.Reset()
}
