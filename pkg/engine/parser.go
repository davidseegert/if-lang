package engine

import (
	"io/fs"
	"path/filepath"
	"strings"
)

func (e *Engine) roomNameToRoomPath(ref string) string {
	// Handle #reference format
	if !strings.HasPrefix(ref, "#") {
		e.i18nError(ErrorNoRoom, ref)
		return ""
	}
	ref = ref[1:]
	return filepath.Join(e.getRoomsPath(), ref+".if")
}

func isMainRoomRef(name string) bool {
	return name == "" || name == "_main" || name == "#_main"
}

// readRoomFile reads a room source file. A missing _main.if is treated as an
// empty file so the game can boot into a blank room and still process global
// commands and callbacks.
func (e *Engine) readRoomFile(path string, isMain bool) ([]byte, error) {
	if isMain && !e.GameFileExists(path) {
		return []byte{}, nil
	}
	return e.ReadGameFile(path)
}

func (e *Engine) getRoom(name string) (string, bool) {
	var data []byte
	var err error
	isMain := isMainRoomRef(name)

	// Fallback to _main.if if name is empty or "#_main"
	if isMain {
		data, err = e.readRoomFile(filepath.Join(e.getRoomsPath(), "_main.if"), true)
	} else {
		path := e.roomNameToRoomPath(name)
		data, err = e.ReadGameFile(path)
	}

	if err != nil {
		e.i18nError(ErrorRoomDoesNotExist, name)
		return "", false
	}
	return string(data), true
}

func (e *Engine) getCurrentRoom() (string, bool) {
	roomName, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
	if !ok {
		return "", false
	}

	return e.getRoom(roomName)
}

func (e *Engine) getCurrentRoomPath() (string, bool) {
	roomRef, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
	if !ok {
		return "", false
	}

	fullPath := e.roomNameToRoomPath(roomRef)
	return fullPath, true
}

func identifierExists(file string, objectIdentifier string, objectName string) bool {

	lines := strings.Split(string(file), "\n")
	for _, line := range lines {
		words := tokenizeInput(line)
		if len(words) > 1 && words[0] == objectIdentifier && strings.EqualFold(strings.TrimSuffix(words[1], ","), strings.TrimSuffix(objectName, ",")) {
			return true
		}
	}
	return false
}

func (e *Engine) getAllRoomNames() []string {
	if e.StaticGameData {
		e.mu.RLock()
		cached := e.roomNamesCache
		e.mu.RUnlock()
		if cached != nil {
			return cached
		}
	}

	var roomNames []string

	fs.WalkDir(e.GameFS, e.RoomsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err // Handle errors during traversal
		}
		if !d.IsDir() { // Check if it's a file
			// Skip hidden files
			if strings.HasPrefix(d.Name(), ".") {
				return nil
			}

			relPath, err := filepath.Rel(e.RoomsDir, path)
			if err != nil {
				return nil
			}

			roomName := strings.TrimSuffix(relPath, ".if")
			roomNames = append(roomNames, roomName)
		}
		return nil
	})
	if e.StaticGameData {
		e.mu.Lock()
		if e.roomNamesCache == nil {
			e.roomNamesCache = roomNames
		}
		cached := e.roomNamesCache
		e.mu.Unlock()
		return cached
	}
	return roomNames
}

// rawLineContent reports whether line is a preformatted (|) line and
// returns its verbatim content: everything after the '|' marker. The
// marker's structural indentation is not part of the content.
func rawLineContent(line string) (string, bool) {
	i := leadingWhitespaceCount(line)
	if i < len(line) && line[i] == '|' {
		return line[i+1:], true
	}
	return "", false
}

func getSection(file string, identifier string, word string) string {
	lines := strings.Split(string(file), "\n")
	n := len(lines)
	i := 0
	indent := 0
	out := ""

	for i < n {
		line := lines[i]
		// Preformatted (|) lines are never section headers.
		if _, isRaw := rawLineContent(line); isRaw {
			i++
			continue
		}
		words := tokenizeInput(line)
		matchedHeader := false
		if len(words) > 1 && words[0] == identifier && strings.EqualFold(strings.TrimSuffix(words[1], ","), strings.TrimSuffix(word, ",")) {
			matchedHeader = true
		} else if identifier == "@" && len(words) > 1 && words[0] == "@*" && strings.EqualFold(strings.TrimSuffix(words[1], ","), strings.TrimSuffix(word, ",")) {
			matchedHeader = true
		} else if identifier == "@" && len(words) > 0 && strings.HasPrefix(words[0], "@*") && len(words[0]) > 2 && strings.EqualFold(strings.TrimSuffix(words[0][2:], ","), strings.TrimSuffix(word, ",")) {
			matchedHeader = true
		} else if identifier == "@" && len(words) > 0 && strings.HasPrefix(words[0], "@") && !strings.HasPrefix(words[0], "@*") && len(words[0]) > 1 && strings.EqualFold(strings.TrimSuffix(words[0][1:], ","), strings.TrimSuffix(word, ",")) {
			matchedHeader = true
		}
		if matchedHeader {
			indent = leadingWhitespaceCount(line)
			break
		}
		i++
	}

	// Skip alias definitions on same level
	for i < n && leadingWhitespaceCount(lines[i]) == indent {
		if _, isRaw := rawLineContent(lines[i]); isRaw {
			break
		}
		i++
	}

	for i < n {
		trimmed := strings.TrimSpace(lines[i])
		if leadingWhitespaceCount(lines[i]) > indent || trimmed == "" {
			out += lines[i]
			out += "\n"
		} else {
			break
		}
		i++
	}
	return out
}

func getSectionByLine(file string, lineNumber int) string {
	lines := strings.Split(string(file), "\n")
	max := len(lines)
	i := lineNumber - 1
	indent := 0
	out := ""

	indent = leadingWhitespaceCount(lines[i])

	// Skip alias definitions on same level
	for i < max && leadingWhitespaceCount(lines[i]) == indent {
		if _, isRaw := rawLineContent(lines[i]); isRaw {
			break
		}
		i++
	}

	for i < max {
		trimmed := strings.TrimSpace(lines[i])
		if leadingWhitespaceCount(lines[i]) > indent || trimmed == "" {
			out += lines[i]
			out += "\n"
		} else {
			break
		}
		i++
	}
	return out
}

type match struct {
	section      string
	score        int
	roomName     string
	objectName   string
	filePath     string
	variables    map[string]string
	line         int
	commandNames []string
}

func (e *Engine) loadObjects() {
	e.mu.Lock()
	if e.objectsCache != nil {
		e.mu.Unlock()
		return
	}
	e.objectsCache = make(map[string]string)
	e.mu.Unlock()

	// Helper to extract objects from file data
	extractObjects := func(data string) {
		lines := strings.Split(data, "\n")
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "@") {
				tokens := tokenizeInput(line)
				var objName string
				if len(tokens) > 1 && (tokens[0] == "@" || tokens[0] == "@*") {
					objName = strings.TrimSuffix(tokens[1], ",")
				} else if len(tokens) > 0 && strings.HasPrefix(tokens[0], "@*") && len(tokens[0]) > 2 {
					objName = strings.TrimSuffix(tokens[0][2:], ",")
				} else if len(tokens) > 0 && strings.HasPrefix(tokens[0], "@") && len(tokens[0]) > 1 {
					objName = strings.TrimSuffix(tokens[0][1:], ",")
				}
				if objName != "" {
					section := getSection(data, "@", objName)
					e.mu.Lock()
					e.objectsCache[objName] = section
					e.mu.Unlock()
				}
			}
		}
	}

	// 1. Scan all rooms
	for _, file := range e.getAllRoomNames() {
		if roomData, ok := e.getRoom("#" + file); ok {
			extractObjects(roomData)
		}
	}

	// 2. Scan all global object files in data/objects/
	gameDir := e.getGameFolderPath()
	objectsDir := filepath.Join(gameDir, "objects")
	if entries, err := e.ReadGameDir(objectsDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".if") {
				fullPath := filepath.Join(objectsDir, entry.Name())
				if data, err := e.ReadGameFile(fullPath); err == nil {
					extractObjects(string(data))
					// Also fallback if the file name is the object name but it didn't use @ within
					objName := strings.TrimSuffix(entry.Name(), ".if")
					e.mu.Lock()
					if _, ok := e.objectsCache[objName]; !ok {
						e.objectsCache[objName] = getSection(string(data), "@", objName)
					}
					e.mu.Unlock()
				}
			}
		}
	}
}

// TODO: Should all files be parsed or only the one with the name of the object?
func (e *Engine) getObject(objectName string) (string, bool) {
	e.loadObjects()

	e.mu.RLock()
	defer e.mu.RUnlock()
	section, ok := e.objectsCache[objectName]
	if ok && section != "" {
		return section, true
	}
	return "", false
}
