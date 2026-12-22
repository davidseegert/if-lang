package engine

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
)

const GlobalSalt = "interactive-fiction-global-salt-v1" // In a real app this would be in env or config file

/*** DIRECTORIES **/
const gameDirDefault = "data"

/*** FILES **/
const (
	currentFileName   = "_current.if"
	variablesFileName = "variables.if"
	configFileName    = "config.if"
	configDirName     = "config"
)

/** SYNTAX **/
// split character is used in definition .if files
const splitCharacter = " "
const commentCharacter = "'"

// Paths

func (e *Engine) getGameSaveFolderPath() string {
	saveRoot := e.getSaveFolderPath()
	_, name := e.storageLayoutSnapshot()
	if name == "" {
		return saveRoot
	}
	return filepath.Join(saveRoot, name)
}

func sanitizeSessionID(name string) string {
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
		} else if !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func (e *Engine) getCurrentFilePath() string {
	if e.MudMode {
		if e.CurrentUser() != "" {
			return filepath.Join(e.getGameSaveFolderPath(), e.CurrentUser()+".if")
		}
		// Use in-memory state for unauthenticated users
		return "MEMORY"
	}
	if s := sanitizeSessionID(e.SessionID); s != "" {
		return filepath.Join(e.getGameSaveFolderPath(), s+".if")
	}
	return filepath.Join(e.getGameSaveFolderPath(), currentFileName)
}
func (e *Engine) getRoomsPath() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cachedRoomsPath == "" || e.lastRoomsDir != e.RoomsDir ||
		e.lastRoomsGameDir != e.GameDir || e.lastRoomsBasePath != e.BasePath {
		e.cachedRoomsPath = filepath.Join(resolveGameDirPath(e.GameDir, e.BasePath), e.RoomsDir)
		e.lastRoomsDir = e.RoomsDir
		e.lastRoomsGameDir = e.GameDir
		e.lastRoomsBasePath = e.BasePath
	}
	return e.cachedRoomsPath
}
func (e *Engine) getVariablesFilePath() string {
	return filepath.Join(e.getGameFolderPath(), variablesFileName)
}

func (e *Engine) getConfigFilePath() string {
	return filepath.Join(e.getGameFolderPath(), configFileName)
}

func (e *Engine) getConfigFolderPath() string {
	return filepath.Join(e.getGameFolderPath(), configDirName)
}

func cleanConfigValue(val string) string {
	if unquoted, err := strconv.Unquote(val); err == nil {
		return unquoted
	}
	return val
}

func (e *Engine) loadConfigCache() {
	e.mu.RLock()
	if e.configCache != nil {
		e.mu.RUnlock()
		return
	}
	e.mu.RUnlock()

	gameDir := e.getGameFolderPath()
	cache := make(map[string]string)

	processor := func(content string, path string) bool {
		scanner := bufio.NewScanner(strings.NewReader(content))
		for scanner.Scan() {
			line := scanner.Text()
			tokens := splitQuotedString(line)
			if len(tokens) < 3 || tokens[0].Value != "$" {
				continue
			}
			key := strings.TrimPrefix(tokens[1].Value, "$")
			var val string
			if len(tokens) == 3 {
				val = cleanConfigValue(tokens[2].Value)
			} else {
				parts := make([]string, len(tokens)-2)
				for idx, t := range tokens[2:] {
					parts[idx] = t.Value
				}
				val = cleanConfigValue(strings.Join(parts, " "))
			}
			cache[key] = val
		}
		return false
	}

	// 1. Process data/config.if
	configFile := filepath.Join(gameDir, configFileName)
	if e.GameFileExists(configFile) {
		e.processFile(configFile, processor)
	}

	// 2. Process all files in data/config/
	configDir := filepath.Join(gameDir, configDirName)
	if entries, err := e.ReadGameDir(configDir); err == nil {
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".if") {
				fullPath := filepath.Join(configDir, entry.Name())
				e.processFile(fullPath, processor)
			}
		}
	}

	if id := ir.SanitizeGameID(cache["_id"]); id != "" {
		cache["_id"] = id
	} else {
		title := strings.TrimSpace(cache["_title"])
		if title == "" {
			title = filepath.Base(filepath.Clean(e.GameDir))
		}
		cache["_id"] = ir.FallbackGameID(title, cache["_language"], cache["_start_room"])
	}

	e.mu.Lock()
	for k, v := range e.configOverrides {
		cache[k] = v
	}
	e.configCache = cache
	e.mu.Unlock()
	if setter, ok := e.Storage.(interface{ SetNamespace(string) }); ok {
		setter.SetNamespace(cache["_id"])
	}
}

// GameID returns the resolved game identity ($ _id), falling back to a stable
// short hash if the project did not configure one.
func (e *Engine) GameID() string {
	return e.GetConfig("_id", "")
}

func (e *Engine) GetConfig(key string, defaultValue string) string {
	if val, ok := e.GetConfigOk(key); ok {
		return val
	}
	return defaultValue
}

func (e *Engine) GetConfigOk(key string) (string, bool) {
	e.loadConfigCache()
	e.mu.RLock()
	defer e.mu.RUnlock()
	cleanKey := strings.TrimPrefix(key, "$")
	val, ok := e.configCache[cleanKey]
	return val, ok
}

func (e *Engine) GetConfigBool(key string, defaultValue bool) bool {
	val, ok := e.GetConfigOk(key)
	if !ok {
		return defaultValue
	}
	val = strings.TrimSpace(strings.ToLower(val))
	if val == "true" || val == "1" {
		return true
	}
	if val == "false" || val == "0" {
		return false
	}
	return defaultValue
}

// OverrideConfig sets an in-memory config value overriding config.if for this
// run (used by CLI flags such as --tags).
func (e *Engine) OverrideConfig(key, val string) {
	cleanKey := strings.TrimPrefix(key, "$")
	e.mu.Lock()
	if e.configOverrides == nil {
		e.configOverrides = make(map[string]string)
	}
	e.configOverrides[cleanKey] = val
	if e.configCache != nil {
		e.configCache[cleanKey] = val
	}
	e.mu.Unlock()
}

func (e *Engine) GetPrompt() string {
	return e.GetConfig("_prompt", "> ")
}

// StatusLineEnabled reports whether the optional status line output is
// enabled for plain-text targets (Go/C). Only an explicit "true" enables it.
func (e *Engine) StatusLineEnabled() bool {
	val, ok := e.GetConfigOk("_status")
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(val), "true")
}

// basePath moved to Engine struct

func resolveGameDirPath(gameDir, basePath string) string {
	if basePath != "" {
		if filepath.IsAbs(gameDir) {
			return filepath.Clean(gameDir)
		}
		return filepath.Clean(filepath.Join(basePath, gameDir))
	}
	if filepath.IsAbs(gameDir) {
		return filepath.Clean(gameDir)
	}
	// Prefer a game directory next to the executable (matches NewEngineWithStorage).
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), gameDir)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return filepath.Clean(candidate)
		}
	}
	if abs, err := filepath.Abs(gameDir); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(gameDir)
}

// storageLayout derives the base storage parent and game namespace from the
// resolved game folder. With -game /path/project/data this yields base
// /path/project and name "data", so saves/users live beside the project folder
// at /path/project/save/data and /path/project/users/data.
func storageLayout(gameDir, basePath string) (base, name string) {
	cleanGameDir := filepath.Clean(gameDir)
	if basePath != "" {
		base = filepath.Clean(basePath)
		if cleanGameDir == "." || cleanGameDir == "" {
			return base, ""
		}
		if filepath.IsAbs(cleanGameDir) {
			return base, filepath.Base(cleanGameDir)
		}
		return base, cleanGameDir
	}
	gameAbs := resolveGameDirPath(gameDir, "")
	if cleanGameDir == "." || cleanGameDir == "" {
		return gameAbs, ""
	}
	return filepath.Dir(gameAbs), filepath.Base(gameAbs)
}

func (e *Engine) storageLayoutSnapshot() (base, name string) {
	e.mu.RLock()
	gameDir, basePath := e.GameDir, e.BasePath
	e.mu.RUnlock()
	return storageLayout(gameDir, basePath)
}

func (e *Engine) getGameFolderPath() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cachedGameFolderPath == "" || e.lastGameDir != e.GameDir || e.lastBasePath != e.BasePath {
		e.cachedGameFolderPath = resolveGameDirPath(e.GameDir, e.BasePath)
		e.lastGameDir = e.GameDir
		e.lastBasePath = e.BasePath
	}
	return e.cachedGameFolderPath
}

func (e *Engine) getSaveFolderPath() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cachedSaveFolderPath == "" || e.lastSaveDir != e.SaveDir ||
		e.lastSaveGameDir != e.GameDir || e.lastSaveBasePath != e.BasePath {
		if filepath.IsAbs(e.SaveDir) {
			e.cachedSaveFolderPath = filepath.Clean(e.SaveDir)
		} else {
			base, _ := storageLayout(e.GameDir, e.BasePath)
			e.cachedSaveFolderPath = filepath.Join(base, e.SaveDir)
		}
		e.lastSaveDir = e.SaveDir
		e.lastSaveGameDir = e.GameDir
		e.lastSaveBasePath = e.BasePath
	}
	return e.cachedSaveFolderPath
}
