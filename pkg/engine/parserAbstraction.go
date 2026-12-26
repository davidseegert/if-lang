package engine

import (
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

/*
parseInputAbstractionObject iterates through each command in the object.
For each command, it checks if all of its defined words (or their aliases) are present within the provided input.
If all words for a command are found in the input, a match is recorded.
*/
func (e *Engine) parseInputAbstractionObject(inputWords []string, roomData string, obj object, roomName string, objectScore int) []match {
	defaultFilePath := ""
	if strings.HasPrefix(roomName, "#") {
		defaultFilePath = e.roomNameToRoomPath(roomName)
	} else if roomName != "" {
		defaultFilePath = filepath.Join(e.getGameFolderPath(), roomName)
	}
	_, objExact, pooled := e.calculateObjectScoreWithPoolDetailed(obj, inputWords)
	return e.parseInputAbstractionObjectWithContextExact(inputWords, roomData, obj, roomName, objectScore, objExact, obj.Name, defaultFilePath, pooled, make(map[string]bool))
}

// pooledWordsAfterObject returns a copy of inputWords with the words consumed
// by matching obj (its mandatory and optional names) blanked out. Object
// command matching runs against this pool, so every input word can be spent
// only once across object matching + command matching: e.g. with input
// "ask parrot about banana", the parrot object's name consumes "parrot",
// so a "! ask parrot" topic handler no longer fires unless the player
// actually typed the word twice ("ask parrot about parrot").
func (e *Engine) pooledWordsAfterObject(obj object, inputWords []string) []string {
	_, pooled := e.calculateObjectScoreWithPool(obj, inputWords)
	return pooled
}

// objectDefinedAnywhere reports whether an object with the given name is
// defined anywhere in the game (global objects folder or any room).
// It says nothing about current accessibility or visibility.
// objectMatchesRef reports whether clean (a bare name, no @) denotes obj:
// either its canonical primary name or any stacked-@ alternative (single
// name or underscored join of a multiword alternative).
func objectMatchesRef(o object, clean string) bool {
	if strings.EqualFold(strings.TrimPrefix(o.Name, "@"), clean) {
		return true
	}
	for _, alt := range o.alternatives() {
		if len(alt.Names) == 1 && strings.EqualFold(alt.Names[0], clean) {
			return true
		}
		if strings.EqualFold(strings.Join(alt.Names, "_"), clean) {
			return true
		}
	}
	return false
}

// sameObjectType reports whether two objects share the same non-empty
// parent template. Used to avoid substituting one sibling (e.g. another
// chair or person) for another in the focus fallback.
func sameObjectType(a, b object) bool {
	pa := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(a.Parent), "@"))
	pb := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(b.Parent), "@"))
	return pa != "" && pa == pb
}

// canonicalObjectName resolves any name/alias to the canonical primary name
// of its object (current room first, then global objects, then all rooms).
// Returns "" when nothing matches.
func (e *Engine) canonicalObjectName(clean string) string {
	clean = strings.TrimPrefix(clean, "@")
	if clean == "" {
		return ""
	}
	search := func(objs []object) string {
		for _, o := range objs {
			if objectMatchesRef(o, clean) {
				return strings.TrimPrefix(o.Name, "@")
			}
		}
		return ""
	}
	if rn := e.CurrentRoomName(); rn != "" {
		if room, ok := e.loadRoomAbstraction(rn, false); ok {
			if cn := search(room.Objects); cn != "" {
				return cn
			}
		}
	}
	found := ""
	e.FindDefinition("objects", clean, func(content string, path string) bool {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return false
		}
		if cn := search(abs.Objects); cn != "" {
			found = cn
			return true
		}
		return false
	})
	if found != "" {
		return found
	}
	for _, rn := range e.getAllRoomNames() {
		abs, ok := e.loadRoomAbstraction("#"+rn, false)
		if !ok {
			continue
		}
		if cn := search(abs.Objects); cn != "" {
			return cn
		}
	}
	return ""
}

func (e *Engine) objectDefinedAnywhere(ref string) bool {
	clean := strings.TrimPrefix(ref, "@")
	if strings.EqualFold(clean, "_player") {
		return true
	}
	matches := func(o object) bool {
		return objectMatchesRef(o, clean)
	}
	found := false
	e.FindDefinition("objects", clean, func(content string, path string) bool {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return false
		}
		for _, o := range abs.Objects {
			if matches(o) {
				found = true
				return true
			}
		}
		return false
	})
	if found {
		return true
	}
	for _, rn := range e.getAllRoomNames() {
		abs, ok := e.loadRoomAbstraction("#"+rn, false)
		if !ok {
			continue
		}
		for _, o := range abs.Objects {
			if matches(o) {
				return true
			}
		}
	}
	return false
}

func (e *Engine) parseInputAbstractionObjectWithContext(inputWords []string, roomData string, obj object, roomName string, objectScore int, targetObjectName string, filePath string, pooledWords []string, visited map[string]bool) []match {
	return e.parseInputAbstractionObjectWithContextExact(inputWords, roomData, obj, roomName, objectScore, 0, targetObjectName, filePath, pooledWords, visited)
}

func (e *Engine) parseInputAbstractionObjectWithContextExact(inputWords []string, roomData string, obj object, roomName string, objectScore int, objectExact int, targetObjectName string, filePath string, pooledWords []string, visited map[string]bool) []match {
	objKey := strings.ToLower(strings.TrimPrefix(obj.Name, "@"))
	if objKey != "" {
		visited[objKey] = true
	}

	matches := []match{}
	for _, cmd := range obj.Commands {
		if len(cmd.Names) > 0 && strings.HasPrefix(cmd.Names[0], "_") {
			continue
		}
		isMatch, vars, cmdExact, cmdInOrder := e.matchCommandScored(pooledWords, cmd.Names)
		if !isMatch {
			continue
		}

		primary := len(cmd.Names) + 1 + objectScore
		score := primary*64 + (cmdExact+objectExact)*2 + cmdInOrder
		section := getSectionByLine(roomData, cmd.Line)
		matches = append(matches, match{
			section:      section,
			score:        score,
			roomName:     roomName,
			objectName:   targetObjectName,
			filePath:     filePath,
			variables:    vars,
			line:         cmd.Line,
			commandNames: append([]string(nil), cmd.Names...),
		})
	}

	// Inheritance (only if no match on this object)
	parentName, implicitParent := effectiveObjectParent(obj.Name, obj.Parent)
	if len(matches) == 0 && parentName != "" {
		cleanParent := strings.TrimPrefix(parentName, "@")
		parentKey := strings.ToLower(cleanParent)
		if !visited[parentKey] {
			var parentMatches []match
			foundParent := false
			expectedFile := strings.ReplaceAll(cleanParent, " ", "_") + ".if"
			e.FindDefinition("objects", cleanParent, func(content string, path string) bool {
				parentRoomAbstraction, ok := e.loadFileAbstractionWithObjContext(content, roomName, targetObjectName, true)
				if !ok {
					return false
				}
				var parentObject object
				matchedObj := false
				for _, o := range parentRoomAbstraction.Objects {
					if strings.EqualFold(strings.TrimPrefix(o.Name, "@"), cleanParent) {
						parentObject = o
						matchedObj = true
						break
					}
				}
				if !matchedObj && len(parentRoomAbstraction.Objects) == 1 && strings.EqualFold(filepath.Base(path), expectedFile) {
					parentObject = parentRoomAbstraction.Objects[0]
					matchedObj = true
				}
				if !matchedObj {
					return false
				}
				foundParent = true
				parentMatches = e.parseInputAbstractionObjectWithContextExact(inputWords, content, parentObject, roomName, objectScore, objectExact, targetObjectName, path, pooledWords, visited)
				return true
			})
			if !foundParent {
				if !implicitParent {
					objFilePath := filepath.Join(e.getGameFolderPath(), "objects/", obj.Parent+".if")
					e.i18nError(ErrorObjectDoesNotExist, objFilePath)
					return []match{}
				}
				return []match{}
			}
			matches = append(matches, parentMatches...)
		}
	}

	return matches
}

// rememberFocus records the last explicitly referenced object. It is used
// only as a fallback when the player omits the object from a later command.
// The value is engine-managed and cleared on room changes.
func (e *Engine) rememberFocus(m match) {
	name := strings.TrimPrefix(strings.TrimSpace(m.objectName), "@")
	if name == "" {
		return
	}
	e.writeKeyValue(e.getCurrentFilePath(), "$_focus", "@"+name)
}

// executeObjectMatch runs a matched object command using the normal command
// lifecycle. Shared by explicit object matches and the focus fallback.
func (e *Engine) executeObjectMatch(m match) {
	matchPath := m.filePath
	if matchPath == "" {
		if strings.HasPrefix(m.roomName, "#") {
			matchPath = e.roomNameToRoomPath(m.roomName)
		} else if m.roomName != "" {
			matchPath = filepath.Join(e.getGameFolderPath(), m.roomName)
		}
	}
	e.SetScriptContext(m.roomName, m.objectName)
	e.SetCommandVariables(m.variables)
	e.pushParseFile(matchPath, m.line+1)
	e.executeCallback("_before_known_command")
	e.interpret(m.section)
	e.flowSignal = flowNone
	e.executeCallback("_after_known_command")
	e.popParseFile()
	e.ClearCommandVariables()
}

// tryFocusMatch resolves input against the last explicitly referenced object
// when the command omitted that object. It is deliberately a late fallback:
// explicit objects, room commands, and specific global commands have already
// had their chance. The focus is dropped if the object is no longer usable in
// the current room.
func (e *Engine) tryFocusMatch(inputWords []string, room room, roomData string) bool {
	if len(inputWords) == 0 {
		return false
	}
	focusRef, ok := e.readKeyValue(e.getCurrentFilePath(), "$_focus")
	if !ok {
		return false
	}
	focusRef = strings.TrimSpace(focusRef)
	if focusRef == "" {
		return false
	}

	clean := strings.TrimPrefix(focusRef, "@")
	roomVal := "#" + strings.TrimSuffix(extractRoomName(room.Name), ".if")
	state := e.loadLocationState()
	var focusObj object
	found := false
	for _, obj := range room.Objects {
		if !objectMatchesRef(obj, clean) {
			continue
		}
		keyPrefix := roomVal + "@" + clean
		if e.GameFileExists(filepath.Join(e.getGameFolderPath(), "objects", clean+".if")) {
			keyPrefix = "@" + clean
		}
		if !e.objectInScopeRoom(keyPrefix, state, roomVal, roomVal) {
			continue
		}
		focusObj = obj
		found = true
		break
	}
	if !found {
		e.deleteKeyValue(e.getCurrentFilePath(), "$_focus")
		return false
	}

	// Do not substitute the focused object for another object of the same
	// type that the player explicitly named. For example, "pull pinechair"
	// must not fall back to the previously focused oakchair, even when a
	// guard suppressed pinechair's own handler. Topic words that merely
	// happen to be other kinds of objects (e.g. asking about a chart) still
	// reach the focused object.
	for _, obj := range e.getAccessibleObjects() {
		if objectMatchesRef(obj, clean) {
			continue
		}
		if sameObjectType(focusObj, obj) && e.calculateObjectScore(obj, inputWords) > 0 {
			return false
		}
	}

	matches := e.parseInputAbstractionObject(inputWords, roomData, focusObj, room.Name, 1)
	if len(matches) == 0 {
		return false
	}
	// Focus fills in a missing object for a topic/argument command, not for
	// bare verbs. Without this, "hello water" after greeting Tomas would be
	// answered by Tomas's one-word ! hello handler instead of the generic
	// fallback for water.
	eligible := matches[:0]
	for _, m := range matches {
		if len(m.commandNames) >= 2 {
			eligible = append(eligible, m)
		}
	}
	if len(eligible) == 0 {
		return false
	}
	matches = eligible
	slices.SortFunc(matches, func(a, b match) int {
		return b.score - a.score
	})
	e.executeObjectMatch(matches[0])
	return true
}

// Todo: 	Description
/*
	parseInputAbstraction is the main function for parsing input.
	It takes an input string and a room object as parameters.
	It returns a slice of matches.
*/
func objectIdentityKey(roomName, objName string) string {
	rn := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(roomName), "#"))
	on := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(objName), "@"))
	return rn + "@" + on
}

func objectDisplayString(objName string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(objName), "@")
	return strings.ReplaceAll(clean, "_", " ")
}

func matchedCmdDisplay(commandNames []string) string {
	var parts []string
	for _, n := range commandNames {
		if strings.HasPrefix(n, "<") && strings.HasSuffix(n, ">") {
			continue
		}
		parts = append(parts, n)
	}
	return strings.Join(parts, " ")
}

func sortedStateKeys(state map[string]string) []string {
	keys := make([]string, 0, len(state))
	for k := range state {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (e *Engine) loadObjectCommandWords() {
	e.mu.RLock()
	if e.objectCmdWordsCache != nil {
		e.mu.RUnlock()
		return
	}
	e.mu.RUnlock()

	words := make(map[string]bool)
	addCmds := func(cmds []command) {
		for _, cmd := range cmds {
			if len(cmd.Names) == 0 {
				continue
			}
			w := strings.ToLower(cmd.Names[0])
			if w == "" || strings.HasPrefix(w, "_") || strings.HasPrefix(w, "<") || strings.HasPrefix(w, "@") || strings.HasPrefix(w, "#") {
				continue
			}
			words[e.getAlias(w)] = true
		}
	}
	collectContent := func(content string, isObjFile bool) {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return
		}
		for _, o := range abs.Objects {
			addCmds(o.Commands)
		}
		if isObjFile && len(abs.Objects) == 0 {
			addCmds(abs.Commands)
		}
	}

	for _, rn := range e.getAllRoomNames() {
		if data, ok := e.getRoom("#" + rn); ok {
			collectContent(data, false)
		}
	}
	gameDir := e.getGameFolderPath()
	if data, err := e.ReadGameFile(filepath.Join(gameDir, "objects.if")); err == nil {
		collectContent(string(data), false)
	}
	if entries, err := e.ReadGameDir(filepath.Join(gameDir, "objects")); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".if") {
				if data, err := e.ReadGameFile(filepath.Join(gameDir, "objects", entry.Name())); err == nil {
					collectContent(string(data), true)
				}
			}
		}
	}

	e.mu.Lock()
	e.objectCmdWordsCache = words
	e.mu.Unlock()
}

func (e *Engine) isObjectCommandWord(w string) bool {
	if w == "" {
		return false
	}
	e.loadObjectCommandWords()
	canon := e.getAlias(w)
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.objectCmdWordsCache[canon]
}

type cachedGlobalCommand struct {
	path    string
	content string
	line    int
	names   []string
	generic bool
}

// loadGlobalCommands returns all global ! commands from commands.if and
// commands/*.if in canonical gather order. With immutable embedded game data
// the parsed command list is kept across turns; in hot-reload mode it is built
// fresh (clearStaticCaches resets the cache each turn).
func (e *Engine) loadGlobalCommands() []cachedGlobalCommand {
	if e.StaticGameData {
		e.mu.RLock()
		cached := e.globalCommandsCache
		e.mu.RUnlock()
		if cached != nil {
			return cached
		}
	}

	var commands []cachedGlobalCommand
	gameDir := e.getGameFolderPath()
	seen := make(map[string]bool)

	considerFile := func(rel string) {
		if seen[rel] {
			return
		}
		seen[rel] = true
		fullPath := filepath.Join(gameDir, rel)
		data, err := e.ReadGameFile(fullPath)
		if err != nil {
			return
		}
		content := string(data)
		commandsRoom, ok := e.loadFileAbstraction(content, "", true)
		if !ok {
			return
		}
		for _, cmd := range commandsRoom.Commands {
			if len(cmd.Names) > 0 && strings.HasPrefix(cmd.Names[0], "_") {
				continue
			}
			commands = append(commands, cachedGlobalCommand{
				path:    fullPath,
				content: content,
				line:    cmd.Line,
				names:   append([]string(nil), cmd.Names...),
				generic: hasPlaceholder(cmd.Names),
			})
		}
	}

	considerFile("commands.if")
	if entries, err := e.ReadGameDir(filepath.Join(gameDir, "commands")); err == nil {
		var names []string
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".if") {
				names = append(names, entry.Name())
			}
		}
		// Same ordering as the IR loader: filename word count
		// descending, then length descending, then name.
		slices.SortFunc(names, func(a, b string) int {
			sa := strings.TrimSuffix(a, ".if")
			sb := strings.TrimSuffix(b, ".if")
			wa := len(strings.Fields(strings.ReplaceAll(sa, "_", " ")))
			wb := len(strings.Fields(strings.ReplaceAll(sb, "_", " ")))
			if wa != wb {
				if wa > wb {
					return -1
				}
				return 1
			}
			if len(sa) != len(sb) {
				if len(sa) > len(sb) {
					return -1
				}
				return 1
			}
			switch {
			case sa < sb:
				return -1
			case sa > sb:
				return 1
			default:
				return 0
			}
		})
		for _, name := range names {
			considerFile(filepath.Join("commands", name))
		}
	}

	if e.StaticGameData {
		e.mu.Lock()
		if e.globalCommandsCache == nil {
			e.globalCommandsCache = commands
		}
		cached := e.globalCommandsCache
		e.mu.Unlock()
		return cached
	}
	return commands
}

func (e *Engine) parseInputAbstraction(input string, room room) {
	e.ambiguousObjects = nil
	e.aiAttemptedThisTurn = false
	e.LastInput = strings.TrimSpace(input)
	if e.handleDevInput(input) {
		return
	}
	// MUD-specific input handling
	// "say" and "do" consume the entire rest of the line
	// MUD-specific input handling
	// "say" and "do" consume the entire rest of the line
	if e.MudMode && e.Mud != nil {
		fields := strings.Fields(input)
		if len(fields) > 0 {
			firstWord := strings.ToLower(fields[0])

			// Handle ' as alias for do/emote
			isApostrophe := strings.HasPrefix(input, "'")

			if firstWord == "say" || firstWord == "do" || isApostrophe {
				var message string
				var command string

				if isApostrophe {
					command = "mud_emote"
					// Handle both "' dances" and "'dances"
					message = strings.TrimSpace(input[1:])
				} else if firstWord == "do" {
					command = "mud_emote"
					parts := strings.SplitN(input, " ", 2)
					if len(parts) > 1 {
						message = strings.TrimSpace(parts[1])
					}
				} else {
					command = "mud_say"
					parts := strings.SplitN(input, " ", 2)
					if len(parts) > 1 {
						message = strings.TrimSpace(parts[1])
					}
				}

				if fn, ok := e.Words[command]; ok {
					e.executeCallback("_before_known_command")
					e.stackPushString(message)
					fn(e)
					e.executeCallback("_after_known_command")
					return // Stop regular parsing
				}
			}
		}

		// Handle private messaging: @username message
		if strings.HasPrefix(input, "@") {
			parts := strings.SplitN(input, " ", 2)
			if len(parts) > 1 {
				username := strings.TrimPrefix(parts[0], "@")
				message := strings.TrimSpace(parts[1])

				if fn, ok := e.Words["mud_whisper"]; ok {
					e.executeCallback("_before_known_command")
					e.stackPushString(message)
					e.stackPushString(username)
					fn(e)
					e.executeCallback("_after_known_command")
					return
				}
			}
		}
	}

	inputTokens := tokenizePlayerInput(input)
	if len(inputTokens) == 0 {
		if _, ok := e.GetConfigOk("_message_empty_input"); ok {
			e.SetScriptContext(room.Name, "")
			e.runConfigMessage("_message_empty_input")
			return
		}
	}

	// Convert tokens to strings for compatibility with existing functions
	inputWords := make([]string, len(inputTokens))
	for i, tok := range inputTokens {
		inputWords[i] = tok.Value
	}
	inputWords = e.applyPhraseAliases(inputWords)

	// 1. Check for objects in the room
	matches := []match{}
	roomData, _ := e.getRoom(room.Name) // Get room data once

	// AI "always" mode runs before deterministic parsing (bypassing meta/dev commands and failing open).
	if e.EffectiveAIMode() == AIModeAlways && !e.aiAttemptedThisTurn && !e.isAIMetaBypass(inputWords) {
		if e.tryAIResolve(e.LastInput, room, roomData, "always") {
			return
		}
	}

	locState := e.loadLocationState()
	for _, obj := range room.Objects {

		// New Check: Location Logic
		// Check if _location is set for this object and if it forbids interaction

		roomCleanName := strings.TrimSuffix(extractRoomName(room.Name), ".if")

		locationKey := ""
		// Check global
		// For checking file, clean name
		cleanName := strings.TrimPrefix(obj.Name, "@")
		globalPath := filepath.Join(e.getGameFolderPath(), "objects", cleanName+".if")

		if e.GameFileExists(globalPath) {
			// Global: @key$_location
			// If obj.Name is "key", we want "@key$_location"
			if strings.HasPrefix(obj.Name, "@") {
				locationKey = obj.Name + "$_location"
			} else {
				locationKey = "@" + obj.Name + "$_location"
			}
		} else {
			// Local: #room@box$_location
			// If obj.Name is "box", we want "@box".
			if strings.HasPrefix(obj.Name, "@") {
				locationKey = "#" + roomCleanName + obj.Name + "$_location"
			} else {
				locationKey = "#" + roomCleanName + "@" + obj.Name + "$_location"
			}
		}

		// Location is a parent pointer: in scope when the chain
		// reaches the current room or inventory through open
		// containers. Objects listed in this room default to it.
		{
			roomVal := "#" + strings.TrimSuffix(extractRoomName(room.Name), ".if")
			baseKey := strings.TrimSuffix(locationKey, "$_location")
			if !e.objectInScopeRoom(baseKey, locState, roomVal, roomVal) {
				continue // Skip this object
			}
		}

		objectScore := e.calculateObjectScore(obj, inputWords)
		if objectScore > 0 {
			matches = append(matches, e.parseInputAbstractionObject(inputWords, roomData, obj, room.Name, objectScore)...)
		}

	}

	// 1.25 Check objects dynamically moved into this room from elsewhere
	currentRoomVal := "#" + extractRoomName(e.CurrentRoomName())
	if len(locState) > 0 {
		state := locState
		for key := range state {
			if strings.HasSuffix(key, "$_location") {
				baseKey := strings.TrimSuffix(key, "$_location")
				if !e.objectInScope(baseKey, state, "#_hidden") {
					continue
				}
				alreadyInRoom := false
				for _, rObj := range room.Objects {
					if strings.EqualFold(strings.TrimPrefix(rObj.Name, "@"), strings.TrimPrefix(baseKey[strings.LastIndex(baseKey, "@")+1:], "@")) {
						if strings.HasPrefix(baseKey, currentRoomVal+"@") {
							alreadyInRoom = true
							break
						}
					}
				}
				if alreadyInRoom {
					continue
				}
				filePath, objName, ok := e.resolveObjectPath(baseKey)
				if !ok {
					continue
				}
				data, err := e.ReadGameFile(filePath)
				if err != nil {
					continue
				}
				objRoomCtx := ""
				if strings.HasPrefix(baseKey, "#") {
					if lastAt := strings.LastIndex(baseKey, "@"); lastAt != -1 {
						objRoomCtx = baseKey[:lastAt]
					}
				}
				loadedFile, ok := e.loadFileAbstraction(string(data), objRoomCtx, true)
				if !ok {
					continue
				}
				searchName := strings.TrimPrefix(objName, "@")
				for _, lo := range loadedFile.Objects {
					if strings.EqualFold(strings.TrimPrefix(lo.Name, "@"), searchName) {
						objScore, objExact, pooled := e.calculateObjectScoreWithPoolDetailed(lo, inputWords)
						if objScore > 0 {
							matches = append(matches, e.parseInputAbstractionObjectWithContextExact(inputWords, string(data), lo, objRoomCtx, objScore, objExact, lo.Name, filePath, pooled, make(map[string]bool))...)
						}
						break
					}
				}
			}
		}
	}

	// 1.4 Global objects placed by an authored $ _location default (no state
	// entry yet) are still visible in the room or inventory, so include them
	// in direct object matching and object commands.
	if len(matches) == 0 {
		for _, baseKey := range e.globalObjectBases() {
			if _, hasStateLoc := baseSuffixLookup(locState, baseKey, "$_location"); hasStateLoc {
				continue
			}
			if !e.objectInScope(baseKey, locState, "#_hidden") {
				continue
			}
			filePath, objName, ok := e.resolveObjectPath(baseKey)
			if !ok {
				continue
			}
			data, err := e.ReadGameFile(filePath)
			if err != nil {
				continue
			}
			loadedFile, ok := e.loadFileAbstraction(string(data), "", true)
			if !ok {
				continue
			}
			searchName := strings.TrimPrefix(objName, "@")
			for _, lo := range loadedFile.Objects {
				if strings.EqualFold(strings.TrimPrefix(lo.Name, "@"), searchName) {
					objScore, objExact, pooled := e.calculateObjectScoreWithPoolDetailed(lo, inputWords)
					if objScore > 0 {
						matches = append(matches, e.parseInputAbstractionObjectWithContextExact(inputWords, string(data), lo, "", objScore, objExact, lo.Name, filePath, pooled, make(map[string]bool))...)
					}
					break
				}
			}
		}
	}

	// 1.5 Check for objects in inventory if no matches found
	// Now using merged personal + shared state for items in inventory
	if len(matches) == 0 {
		state := e.loadLocationState()
		if len(state) > 0 {
			for key := range state {
				if strings.HasSuffix(key, "$_location") {
					if !e.objectInInventoryScope(strings.TrimSuffix(key, "$_location"), state) {
						continue
					}
					// We found an item in inventory.
					// Key format: #room@obj$_location OR @obj$_location.
					// Extract the object identifier part.
					baseKey := strings.TrimSuffix(key, "$_location")

					// We need to resolve this back to a file/object definition to load it.
					// If global: @obj -> objects/obj.if
					// If local: #room@obj -> rooms/room.if (and look for object named 'obj' inside)

					var filePath string
					var objName string

					if strings.HasPrefix(baseKey, "@") && !strings.Contains(baseKey, "#") {
						// Global: @obj — resolve via definition search so a
						// canonical name that differs from the file name
						// (stacked-@ aliases live in the canonical object's
						// file, e.g. @torch in objects/lantern.if) is found.
						objName = baseKey // e.g. @key
						cleanObjName := strings.TrimPrefix(objName, "@")
						if pth, _, ok := e.resolveObjectPath(baseKey); ok {
							filePath = pth
						} else {
							filePath = filepath.Join(e.getGameFolderPath(), "objects", cleanObjName+".if")
						}
						// Use clean name for comparison so user can type "key" instead of "@key"
						objName = cleanObjName
					} else if strings.HasPrefix(baseKey, "#") {
						// Local: #room@obj
						// Extract room name and object name.
						// format: #roomname@obj
						// Find last @ to split? Object names always have @ prefix inside the key logic I wrote?
						// My key logic was: "#" + roomName + itemName.
						// If itemName was "@box", key is "#test@box".
						// So splitting by @ should work.
						// Parts: ["#test", "box"] (if split by @).
						// Wait, split by "@":
						// "#test@box" -> ["#test", "box"]
						// "#sub/room@box" -> ["#sub/room", "box"]

						lastAt := strings.LastIndex(baseKey, "@")
						if lastAt == -1 {
							continue // Should not happen for valid local key
						}

						roomRef := baseKey[0:lastAt]  // #test
						objSuffix := baseKey[lastAt:] // @box

						// Use suffix for objName but strip @ for matching
						objName = strings.TrimPrefix(objSuffix, "@")

						// Resolve room path
						filePath = e.roomNameToRoomPath(roomRef)
					} else {
						continue
					}

					// Check if input matches this object (canonical name or
					// any stacked-@ alias of it counts as a match)
					isMatch := false
					for _, inputWord := range inputWords {
						if e.getAlias(inputWord) == e.getAlias(objName) {
							isMatch = true
							break
						}
						if cn := e.canonicalObjectName(inputWord); cn != "" && strings.EqualFold(cn, objName) {
							isMatch = true
							break
						}
					}

					if isMatch {
						// Load the file
						data, err := e.ReadGameFile(filePath)
						if err != nil {
							continue
						}

						objRoomCtx := ""
						if strings.HasPrefix(baseKey, "#") {
							if lastAt := strings.LastIndex(baseKey, "@"); lastAt != -1 {
								objRoomCtx = baseKey[:lastAt]
							}
						}

						loadedRoom, ok := e.loadFileAbstraction(string(data), objRoomCtx, true)
						if !ok {
							continue
						}

						// Find the specific object
						var loadedObject object
						found := false
						// Use simple name for comparison (no @)
						searchName := strings.TrimPrefix(objName, "@")

						for _, lo := range loadedRoom.Objects {
							// loaded objects usually have names like "apple" (from "@ apple" line)
							// or "@apple" depending on parser.
							// loadFileAbstraction uses `splitString` -> might preserve @ if spaced?
							// Actually `parseInputAbstraction` previously assumed `obj.Name` might be `box`.
							// checking `strings.EqualFold` against cleaned names.
							cleanLo := strings.TrimPrefix(lo.Name, "@")
							if strings.EqualFold(cleanLo, searchName) {
								loadedObject = lo
								found = true
								break
							}
						}

						// Fallback if file has 1 object
						if !found && len(loadedRoom.Objects) == 1 {
							loadedObject = loadedRoom.Objects[0]
							found = true
						}

						if found {
							objScore, objExact, pooled := e.calculateObjectScoreWithPoolDetailed(loadedObject, inputWords)
							matches = append(matches, e.parseInputAbstractionObjectWithContextExact(inputWords, string(data), loadedObject, objRoomCtx, objScore, objExact, loadedObject.Name, filePath, pooled, make(map[string]bool))...)
						}
					}
				}
			}
		}
	}

	// Ergebnisse nach Score sortieren und besten Treffer ausführen (mit Ambiguitätserkennung)
	if len(matches) > 0 {
		slices.SortStableFunc(matches, func(a, b match) int {
			return b.score - a.score
		})
		topScore := matches[0].score
		var tied []match
		seenObj := make(map[string]bool)
		for _, m := range matches {
			if m.score != topScore {
				break
			}
			idKey := objectIdentityKey(m.roomName, m.objectName)
			if seenObj[idKey] {
				continue
			}
			seenObj[idKey] = true
			tied = append(tied, m)
		}
		if len(tied) > 1 {
			refs := make([]string, len(tied))
			names := make([]string, len(tied))
			for i, m := range tied {
				refs[i] = "@" + strings.TrimPrefix(m.objectName, "@")
				names[i] = e.displayNameForObjectRef(m.objectName, m.roomName)
			}
			e.ambiguousObjects = refs
			e.TempVariables["_objects"] = strings.Join(names, ", ")
			e.TempVariables["_command"] = matchedCmdDisplay(tied[0].commandNames)
			e.executeCallback("_before_unknown_command")
			e.SetScriptContext(room.Name, "")
			e.runConfigMessage("_message_ambiguous")
			e.executeCallback("_after_unknown_command")
			return
		}
		e.rememberFocus(matches[0])
		e.executeObjectMatch(matches[0])
		return
	}

	// 2. Direkte Raum-Kommandos prüfen (scored by specificity + exact/order tie-breakers)
	roomPath := e.roomNameToRoomPath(room.Name)
	var bestRoomCmd *command
	var bestRoomVars map[string]string
	bestRoomScore := -1
	for idx := range room.Commands {
		cmd := &room.Commands[idx]
		if len(cmd.Names) > 0 && strings.HasPrefix(cmd.Names[0], "_") {
			continue
		}
		isMatch, vars, cmdExact, cmdInOrder := e.matchCommandScored(inputWords, cmd.Names)
		if isMatch {
			score := len(cmd.Names)*64 + cmdExact*2 + cmdInOrder
			if bestRoomCmd == nil || score > bestRoomScore {
				bestRoomCmd = cmd
				bestRoomVars = vars
				bestRoomScore = score
			}
		}
	}
	if bestRoomCmd != nil {
		roomData, ok := e.getRoom(room.Name)
		if !ok {
			// Should not happen if we are in a room
			return
		}
		commandSection := getSectionByLine(roomData, bestRoomCmd.Line)
		e.SetScriptContext(room.Name, "")
		e.SetCommandVariables(bestRoomVars)

		e.pushParseFile(roomPath, bestRoomCmd.Line+1)
		e.executeCallback("_before_known_command")
		e.interpret(commandSection)
		e.flowSignal = flowNone
		e.executeCallback("_after_known_command")
		e.popParseFile()

		e.ClearCommandVariables()
		return
	}

	// 2.1 Global commands (commands.if + commands/*.if), scored by
	// specificity: among all matching global commands the one with
	// the most name tokens wins; ties go to the earliest definition
	// in gather order. Gather order mirrors the IR loader exactly
	// (commands.if first, then commands/*.if by descending filename
	// specificity), so tie-breaking matches the compiled backends,
	// which stable-sort their global segment by pattern length,
	// making first-match == best-match there.

	if len(inputWords) > 0 {
		type globalMatch struct {
			content string
			path    string
			line    int
			vars    map[string]string
			score   int
			generic bool
		}
		var best *globalMatch
		for _, gc := range e.loadGlobalCommands() {
			isMatch, vars, cmdExact, cmdInOrder := e.matchCommandScored(inputWords, gc.names)
			if !isMatch {
				continue
			}
			if score := len(gc.names)*64 + cmdExact*2 + cmdInOrder; best == nil || score > best.score {
				best = &globalMatch{
					content: gc.content,
					path:    gc.path,
					line:    gc.line,
					vars:    vars,
					score:   score,
					generic: gc.generic,
				}
			}
		}
		if best != nil {
			// A placeholder command is a generic noun fallback. Give the
			// player's current focus a chance before falling through to it.
			if best.generic && e.tryFocusMatch(inputWords, room, roomData) {
				return
			}
			section := getSectionByLine(best.content, best.line)
			e.SetScriptContext(room.Name, "")
			e.SetCommandVariables(best.vars)
			e.pushParseFile(best.path, best.line+1)
			e.executeCallback("_before_known_command")
			e.interpret(section)
			e.flowSignal = flowNone
			e.executeCallback("_after_known_command")
			e.popParseFile()
			e.ClearCommandVariables()
			return
		}
	}

	// 3. Globale Befehle prüfen (bare object lookup + ambiguity detection)
	type bareCandidate struct {
		obj      object
		roomName string
		score    int
	}
	var bareCands []bareCandidate
	bestBareScore := 0
	seenBare := make(map[string]bool)
	addBareCandidate := func(obj object, rName string, score int) {
		if score <= 0 {
			return
		}
		idKey := objectIdentityKey(rName, obj.Name)
		if score > bestBareScore {
			bestBareScore = score
			bareCands = []bareCandidate{{obj: obj, roomName: rName, score: score}}
			seenBare = map[string]bool{idKey: true}
		} else if score == bestBareScore && !seenBare[idKey] {
			seenBare[idKey] = true
			bareCands = append(bareCands, bareCandidate{obj: obj, roomName: rName, score: score})
		}
	}

	// Find which object in the room is being referenced (respecting visibility/location)
	locState = e.loadLocationState()
	for _, obj := range room.Objects {
		keyPrefix := "#" + strings.TrimSuffix(extractRoomName(room.Name), ".if") + "@" + strings.TrimPrefix(obj.Name, "@")
		if e.GameFileExists(filepath.Join(e.getGameFolderPath(), "objects", strings.TrimPrefix(obj.Name, "@")+".if")) {
			keyPrefix = "@" + strings.TrimPrefix(obj.Name, "@")
		}
		if !e.objectInScopeRoom(keyPrefix, locState, currentRoomVal, "#"+strings.TrimSuffix(extractRoomName(room.Name), ".if")) {
			continue
		}
		score, exact := e.calculateObjectScoreDetailed(obj, inputWords)
		if score > 0 {
			addBareCandidate(obj, room.Name, score*64+exact*2)
		}
	}

	// Check objects dynamically moved into this room
	if len(locState) > 0 {
		state := locState
		for _, key := range sortedStateKeys(state) {
			if strings.HasSuffix(key, "$_location") {
				baseKey := strings.TrimSuffix(key, "$_location")
				if !e.objectInScope(baseKey, state, "#_hidden") {
					continue
				}
				filePath, objName, ok := e.resolveObjectPath(baseKey)
				if !ok {
					continue
				}
				data, err := e.ReadGameFile(filePath)
				if err != nil {
					continue
				}
				// Parse in the defining room's context (from the state
				// key, e.g. #_main@key -> #_main), not the player's
				// current room: top-level conditionals in the file
				// (e.g. ? = @drawer$status "open") must resolve there.
				objRoomCtx := ""
				if strings.HasPrefix(baseKey, "#") {
					if lastAt := strings.LastIndex(baseKey, "@"); lastAt != -1 {
						objRoomCtx = baseKey[:lastAt]
					}
				}
				if abs, ok := e.loadFileAbstraction(string(data), objRoomCtx, true); ok {
					searchName := strings.TrimPrefix(objName, "@")
					for _, lo := range abs.Objects {
						if strings.EqualFold(strings.TrimPrefix(lo.Name, "@"), searchName) {
							score, exact := e.calculateObjectScoreDetailed(lo, inputWords)
							if score > 0 {
								addBareCandidate(lo, objRoomCtx, score*64+exact*2)
							}
							break
						}
					}
				}
			}
		}
	}

	// Check global objects placed by an authored $ _location default (no state entry yet).
	for _, baseKey := range e.globalObjectBases() {
		if _, hasStateLoc := baseSuffixLookup(locState, baseKey, "$_location"); hasStateLoc {
			continue
		}
		if !e.objectInScope(baseKey, locState, "#_hidden") {
			continue
		}
		filePath, objName, ok := e.resolveObjectPath(baseKey)
		if !ok {
			continue
		}
		data, err := e.ReadGameFile(filePath)
		if err != nil {
			continue
		}
		loadedFile, ok := e.loadFileAbstraction(string(data), "", true)
		if !ok {
			continue
		}
		searchName := strings.TrimPrefix(objName, "@")
		for _, lo := range loadedFile.Objects {
			if strings.EqualFold(strings.TrimPrefix(lo.Name, "@"), searchName) {
				score, exact := e.calculateObjectScoreDetailed(lo, inputWords)
				if score > 0 {
					addBareCandidate(lo, "", score*64+exact*2)
				}
				break
			}
		}
	}

	// If no object was found in the room, check player's inventory
	if len(bareCands) == 0 {
		state := e.loadLocationState()
		if len(state) > 0 {
			for _, key := range sortedStateKeys(state) {
				if strings.HasSuffix(key, "$_location") {
					if !e.objectInInventoryScope(strings.TrimSuffix(key, "$_location"), state) {
						continue
					}
					baseKey := strings.TrimSuffix(key, "$_location")

					var targetObj object
					found := false

					if strings.HasPrefix(baseKey, "#") {
						path, objName, ok := e.resolveObjectPath(baseKey)
						if ok {
							data, err := e.ReadGameFile(path)
							if err == nil {
								roomAbs, ok := e.loadFileAbstraction(string(data), "", false)
								if ok {
									cleanSearchName := strings.TrimPrefix(objName, "@")
									for _, o := range roomAbs.Objects {
										cleanOName := strings.TrimPrefix(o.Name, "@")
										if strings.EqualFold(cleanOName, cleanSearchName) {
											targetObj = o
											found = true
											break
										}
									}
								}
							}
						}
					} else {
						objName := strings.TrimPrefix(baseKey, "@")
						processor := func(content string, path string) bool {
							roomAbs, ok := e.loadFileAbstraction(content, "", false)
							if !ok {
								return false
							}
							for _, o := range roomAbs.Objects {
								cleanOName := strings.TrimPrefix(o.Name, "@")
								if strings.EqualFold(cleanOName, objName) {
									targetObj = o
									found = true
									return true
								}
							}
							if !found && len(roomAbs.Objects) == 1 {
								targetObj = roomAbs.Objects[0]
								found = true
								return true
							}
							return false
						}
						e.FindDefinition("objects", objName, processor)
					}

					if found {
						score, exact := e.calculateObjectScoreDetailed(targetObj, inputWords)
						if score > 0 {
							candRoom := ""
							if strings.HasPrefix(baseKey, "#") {
								if lastAt := strings.LastIndex(baseKey, "@"); lastAt != -1 {
									candRoom = baseKey[:lastAt]
								}
							}
							addBareCandidate(targetObj, candRoom, score*64+exact*2)
						}
					}
				}
			}
		}
	}

	refObject := ""
	refRoom := ""
	var validBare []bareCandidate
	for _, cand := range bareCands {
		okBare := false
		if e.hasIgnoreFile() {
			pooled := e.pooledWordsAfterObject(cand.obj, inputWords)
			okBare = true
			for _, w := range pooled {
				if w != "" && !e.isIgnoredWord(w) {
					okBare = false
					break
				}
			}
		} else {
			okBare = len(inputWords) == 1
		}
		if okBare {
			validBare = append(validBare, cand)
		}
	}
	if len(validBare) > 1 {
		refs := make([]string, len(validBare))
		names := make([]string, len(validBare))
		for i, c := range validBare {
			refs[i] = "@" + strings.TrimPrefix(c.obj.Name, "@")
			names[i] = e.displayNameForObjectRef(c.obj.Name, c.roomName)
		}
		e.ambiguousObjects = refs
		e.TempVariables["_objects"] = strings.Join(names, ", ")
		e.TempVariables["_command"] = ""
		e.executeCallback("_before_unknown_command")
		e.SetScriptContext(room.Name, "")
		e.runConfigMessage("_message_ambiguous")
		e.executeCallback("_after_unknown_command")
		return
	}
	if len(validBare) == 1 {
		refObject = validBare[0].obj.Name
		refRoom = validBare[0].roomName
	} else if len(bareCands) > 0 {
		refObject = bareCands[0].obj.Name
		refRoom = bareCands[0].roomName
	}

	// Display object description
	if len(validBare) == 1 && refObject != "" {
		// Update object name to canonical form if present in inventory
		if e.playerHas(refObject) {
			refObject = e.getInventoryObjectCanonicalName(refObject)
		}

		var objectData string
		ctxRoom := ""
		if refRoom == "" || refRoom == room.Name {
			roomData, _ := e.getRoom(room.Name)
			objectData = getSection(roomData, "@", refObject)
			if objectData != "" {
				ctxRoom = room.Name
			}
		}
		if objectData == "" && refRoom != "" && refRoom != room.Name {
			if otherRoomData, ok := e.getRoom(refRoom); ok {
				objectData = getSection(otherRoomData, "@", refObject)
				if objectData != "" {
					ctxRoom = refRoom
				}
			}
		}
		if objectData == "" {
			objectData, _ = e.getObject(refObject)
			ctxRoom = ""
		}

		if objectData != "" {
			e.rememberFocus(match{objectName: refObject})
			e.executeCallback("_before_known_command")
			e.interpretObjectSectionRaw(objectData, ctxRoom, refObject)
			e.executeCallback("_after_known_command")
		}
		return
	}

	// Check for hard coded commands

	if len(inputWords) > 0 {
		// Check if the first word is a registered input command (resolving its alias)
		cmdName := e.getAlias(inputWords[0])
		if handler, ok := e.InputCommands[cmdName]; ok {
			e.executeCallback("_before_known_command")
			if handler(e, inputWords, inputTokens) {
				e.executeCallback("_after_known_command")
				return
			}
		}
	}

	if e.hasIgnoreFile() {
		for idx, word := range inputWords {
			allOthersIgnored := true
			for j, other := range inputWords {
				if j != idx && !e.isIgnoredWord(other) {
					allOthersIgnored = false
					break
				}
			}
			if allOthersIgnored && e.runCommand(word, refObject, inputWords) {
				return
			}
		}
	} else {
		for _, word := range inputWords { // Now using string slice
			if e.runCommand(word, refObject, inputWords) {
				return
			}
		}
	}

	if e.tryFocusMatch(inputWords, room, roomData) {
		return
	}

	// Near-miss diagnostics before falling back to _message_unknown_command
	if len(bareCands) > 0 && e.hasConfigMessage("_message_cant_do_that") {
		topCand := bareCands[0]
		pooled := e.pooledWordsAfterObject(topCand.obj, inputWords)
		var rem []string
		for _, w := range pooled {
			if w != "" && (!e.hasIgnoreFile() || !e.isIgnoredWord(w)) {
				rem = append(rem, w)
			}
		}
		if len(rem) > 0 {
			if e.EffectiveAIMode() == AIModeFallback && !e.aiAttemptedThisTurn {
				if e.tryAIResolve(e.LastInput, room, roomData, "cant_do_that") {
					return
				}
			}
			e.TempVariables["_command"] = strings.Join(rem, " ")
			e.TempVariables["_object"] = e.displayNameForObjectRef(topCand.obj.Name, topCand.roomName)
			e.executeCallback("_before_unknown_command")
			e.SetScriptContext(topCand.roomName, topCand.obj.Name)
			e.runConfigMessage("_message_cant_do_that")
			e.executeCallback("_after_unknown_command")
			return
		}
	}

	for cmdIdx, w := range inputWords {
		if e.isObjectCommandWord(w) {
			var other []string
			for j, ow := range inputWords {
				if j != cmdIdx && (!e.hasIgnoreFile() || !e.isIgnoredWord(ow)) {
					other = append(other, ow)
				}
			}
			if len(other) > 0 && e.hasConfigMessage("_message_object_not_found") {
				if e.EffectiveAIMode() == AIModeFallback && !e.aiAttemptedThisTurn {
					if e.tryAIResolve(e.LastInput, room, roomData, "object_not_found") {
						return
					}
				}
				e.TempVariables["_command"] = w
				e.TempVariables["_object"] = strings.Join(other, " ")
				e.executeCallback("_before_unknown_command")
				e.SetScriptContext(room.Name, "")
				e.runConfigMessage("_message_object_not_found")
				e.executeCallback("_after_unknown_command")
				return
			}
			if len(other) == 0 && e.hasConfigMessage("_message_missing_object") {
				if e.EffectiveAIMode() == AIModeFallback && !e.aiAttemptedThisTurn {
					if e.tryAIResolve(e.LastInput, room, roomData, "missing_object") {
						return
					}
				}
				e.TempVariables["_command"] = w
				e.TempVariables["_object"] = ""
				e.executeCallback("_before_unknown_command")
				e.SetScriptContext(room.Name, "")
				e.runConfigMessage("_message_missing_object")
				e.executeCallback("_after_unknown_command")
				return
			}
			break
		}
	}

	if e.EffectiveAIMode() == AIModeFallback && !e.aiAttemptedThisTurn {
		if e.tryAIResolve(e.LastInput, room, roomData, "unknown_command") {
			return
		}
	}

	e.executeCallback("_before_unknown_command")
	e.SetScriptContext(room.Name, "")
	e.runConfigMessage("_message_unknown_command")
	e.executeCallback("_after_unknown_command")
}

// resolveObjectPath takes an identifier like #room@obj, @@obj, or @obj
// and returns the absolute file path and the object name.
func (e *Engine) resolveObjectPath(identifier string) (string, string, bool) {
	// Case 1: #room@obj
	if strings.HasPrefix(identifier, "#") {
		parts := strings.Split(identifier, "@")
		if len(parts) == 2 {
			roomName := parts[0][1:] // Remove #
			objName := parts[1]
			return filepath.Join(e.getRoomsPath(), roomName+".if"), objName, true
		}
	}

	// Case 2 & 3: Global object reference (@@obj or @obj or plain)
	// We want to find the file that contains it.

	objName := identifier
	if strings.HasPrefix(identifier, "@@") {
		objName = identifier[2:]
	} else if strings.HasPrefix(identifier, "@") {
		objName = identifier[1:]
	}

	// Use FindDefinition to find the PATH
	foundPath := ""
	expectedFile := strings.ReplaceAll(objName, " ", "_") + ".if"
	lowerObj := strings.ToLower(objName)
	e.FindDefinition("objects", objName, func(content, path string) bool {
		// Verify object is inside?
		// For resolveObjectPath, we often just returned the constructed path "objects/name.if".
		// But now "name" could be in "objects.if".
		// To be strictly correct, we should check content.

		// If the file is specifically "objects/name.if" (case-insensitive), we accept it.
		if strings.EqualFold(filepath.Base(path), expectedFile) {
			foundPath = path
			return true
		}

		// If it's objects.if or others, check if @name is defined in content.
		lowerContent := strings.ToLower(content)
		if strings.Contains(lowerContent, "@"+lowerObj) || strings.Contains(lowerContent, "@ "+lowerObj) {
			foundPath = path
			return true
		}

		return false
	})

	if foundPath != "" {
		return foundPath, objName, true
	}

	// Fallback to simpler assumption?
	// If FindDefinition failed, maybe it doesn't exist yet (not issue here) or we default.
	// Default to objects/identifier.if
	return filepath.Join(e.getGameFolderPath(), "objects", objName+".if"), objName, true
}

func (e *Engine) getAccessibleObjects() []object {
	var objs []object
	seen := make(map[string]bool)
	addObj := func(o object) {
		key := strings.ToLower(strings.TrimPrefix(o.Name, "@"))
		if seen[key] {
			return
		}
		seen[key] = true
		objs = append(objs, o)
	}

	state := e.loadLocationState()
	curRoomRef := e.CurrentRoomName()
	curRoomVal := ""
	if curRoomRef != "" {
		curRoomVal = "#" + extractRoomName(curRoomRef)
		if room, ok := e.loadRoomAbstraction(curRoomRef, true); ok {
			for _, obj := range room.Objects {
				cleanName := strings.TrimPrefix(obj.Name, "@")
				locKey := "#" + extractRoomName(curRoomRef) + "@" + cleanName + "$_location"
				if e.GameFileExists(filepath.Join(e.getGameFolderPath(), "objects", cleanName+".if")) {
					locKey = "@" + cleanName + "$_location"
				}
				if !e.objectInScope(strings.TrimSuffix(locKey, "$_location"), state, curRoomVal) {
					continue
				}
				addObj(obj)
			}
		}
	}

	if len(state) > 0 {
		for key := range state {
			if strings.HasSuffix(key, "$_location") {
				baseKey := strings.TrimSuffix(key, "$_location")
				if !e.objectInScope(baseKey, state, "#_hidden") {
					continue
				}
				if isAnyInventoryParent(e.effectiveParent(baseKey, state)) {
					if amtStr, ok := state[baseKey+"$_amount"]; ok {
						if amt, err := strconv.Atoi(amtStr); err == nil && amt <= 0 {
							continue
						}
					}
				}
				filePath, objName, ok := e.resolveObjectPath(baseKey)
				if !ok {
					continue
				}
				data, err := e.ReadGameFile(filePath)
				if err != nil {
					continue
				}
				// Defining-room context, as above: conditionals in the
				// object's home file resolve in that room, not the
				// player's current room.
				objRoomCtx := ""
				if strings.HasPrefix(baseKey, "#") {
					if lastAt := strings.LastIndex(baseKey, "@"); lastAt != -1 {
						objRoomCtx = baseKey[:lastAt]
					}
				}
				if abs, ok := e.loadFileAbstraction(string(data), objRoomCtx, true); ok {
					searchName := strings.TrimPrefix(objName, "@")
					for _, lo := range abs.Objects {
						if strings.EqualFold(strings.TrimPrefix(lo.Name, "@"), searchName) {
							addObj(lo)
							break
						}
					}
				}
			}
		}
	}

	for _, baseKey := range e.globalObjectBases() {
		if _, hasStateLoc := baseSuffixLookup(state, baseKey, "$_location"); hasStateLoc {
			continue
		}
		if !e.objectInScope(baseKey, state, "#_hidden") {
			continue
		}
		if isAnyInventoryParent(e.effectiveParent(baseKey, state)) {
			if amtStr, ok := state[baseKey+"$_amount"]; ok {
				if amt, err := strconv.Atoi(amtStr); err == nil && amt <= 0 {
					continue
				}
			}
		}
		filePath, objName, ok := e.resolveObjectPath(baseKey)
		if !ok {
			continue
		}
		data, err := e.ReadGameFile(filePath)
		if err != nil {
			continue
		}
		abs, ok := e.loadFileAbstraction(string(data), "", true)
		if !ok {
			continue
		}
		searchName := strings.TrimPrefix(objName, "@")
		for _, lo := range abs.Objects {
			if strings.EqualFold(strings.TrimPrefix(lo.Name, "@"), searchName) {
				addObj(lo)
				break
			}
		}
	}

	return objs
}

func (e *Engine) firstObjectWordPos(obj object, tempInputWords []string) int {
	earliest := len(tempInputWords)
	for _, alt := range obj.alternatives() {
		targets := alt.Names
		if len(targets) == 0 {
			targets = []string{obj.Name}
		}
		for _, name := range targets {
			for i, w := range tempInputWords {
				if w != "" && e.getAlias(w) == e.getAlias(name) {
					if i < earliest {
						earliest = i
					}
					break
				}
			}
		}
		for _, optName := range alt.OptionalNames {
			for i, w := range tempInputWords {
				if w != "" && e.getAlias(w) == e.getAlias(optName) {
					if i < earliest {
						earliest = i
					}
					break
				}
			}
		}
	}
	return earliest
}

func (e *Engine) consumeObjectWords(obj object, tempInputWords []string) {
	// Preferred: consume the first fully-present alternative (mandatory
	// words, then any present optionals of that alternative).
	for _, alt := range obj.alternatives() {
		names := alt.Names
		if len(names) == 0 {
			names = []string{obj.Name}
		}
		used := make(map[int]bool)
		idxs := []int{}
		ok := true
		for _, name := range names {
			found := -1
			for i, w := range tempInputWords {
				if w != "" && !used[i] && e.getAlias(w) == e.getAlias(name) {
					found = i
					break
				}
			}
			if found < 0 {
				ok = false
				break
			}
			used[found] = true
			idxs = append(idxs, found)
		}
		if !ok {
			continue
		}
		for _, i := range idxs {
			tempInputWords[i] = ""
		}
		for _, optName := range alt.OptionalNames {
			for i, w := range tempInputWords {
				if w != "" && e.getAlias(w) == e.getAlias(optName) {
					tempInputWords[i] = ""
					break
				}
			}
		}
		return
	}
	// Legacy fallback: greedily consume canonical words even if incomplete.
	if len(obj.Names) == 0 {
		for i, w := range tempInputWords {
			if w != "" && e.getAlias(w) == e.getAlias(obj.Name) {
				tempInputWords[i] = ""
				break
			}
		}
	} else {
		for _, name := range obj.Names {
			for i, w := range tempInputWords {
				if w != "" && e.getAlias(w) == e.getAlias(name) {
					tempInputWords[i] = ""
					break
				}
			}
		}
	}
	for _, optName := range obj.OptionalNames {
		for i, w := range tempInputWords {
			if w != "" && e.getAlias(w) == e.getAlias(optName) {
				tempInputWords[i] = ""
				break
			}
		}
	}
}

// hasPlaceholder reports whether a command pattern contains a variable
// placeholder such as <word$topic> or <text$msg>. Such commands are treated
// as generic noun fallbacks for focus precedence.
func hasPlaceholder(commandNames []string) bool {
	for _, name := range commandNames {
		if strings.HasPrefix(name, "<") && strings.HasSuffix(name, ">") {
			return true
		}
	}
	return false
}

func (e *Engine) matchCommand(inputWords []string, commandNames []string) (bool, map[string]string) {
	matched, vars, _, _ := e.matchCommandScored(inputWords, commandNames)
	return matched, vars
}

func (e *Engine) matchCommandScored(inputWords []string, commandNames []string) (bool, map[string]string, int, int) {
	return e.matchCommandCore(inputWords, commandNames, e.hasIgnoreFile())
}

func (e *Engine) matchCommandCore(inputWords []string, commandNames []string, checkLeftovers bool) (bool, map[string]string, int, int) {
	tempInputWords := make([]string, len(inputWords))
	copy(tempInputWords, inputWords)
	variables := make(map[string]string)
	exactCount := 0
	var matchPositions []int

	// Pass 1: match everything except <text$...>
	for _, cmdName := range commandNames {
		foundThisWord := false

		// Check for placeholder syntax: <type$name[:min..max]> or <type&name[:min..max]>
		if spec, isPlaceholder := ParsePlaceholderSpec(cmdName); isPlaceholder {
			paramType := spec.Type
			bindKey := spec.VarName
			if spec.IsTemp {
				bindKey = "&" + spec.VarName
			}

			if paramType == "text" {
				continue // Handled in Pass 2 after all other tokens/placeholders
			}

			if paramType == "object" {
				bestScore := 0
				bestPos := len(tempInputWords) + 1
				var bestObj object
				for _, obj := range e.getAccessibleObjects() {
					score, exact := e.calculateObjectScoreDetailed(obj, tempInputWords)
					if score > 0 {
						total := score*64 + exact*2
						pos := e.firstObjectWordPos(obj, tempInputWords)
						if total > bestScore || (total == bestScore && pos < bestPos) {
							bestScore = total
							bestPos = pos
							bestObj = obj
						}
					}
				}
				if bestScore > 0 {
					e.consumeObjectWords(bestObj, tempInputWords)
					variables[bindKey] = "@" + strings.TrimPrefix(bestObj.Name, "@")
					matchPositions = append(matchPositions, bestPos)
					foundThisWord = true
				}
				if !foundThisWord {
					return false, nil, 0, 0
				}
				continue
			}

			for i, inputWord := range tempInputWords {
				if inputWord == "" {
					continue
				}
				if paramType == "word" && checkLeftovers && e.isIgnoredWord(inputWord) {
					continue
				}

				match := false
				if paramType == "number" || paramType == "float" {
					match = e.matchNumericToken(spec, inputWord)
				} else if paramType == "word" {
					match = true
				}

				if match {
					variables[bindKey] = inputWord
					tempInputWords[i] = "" // Mark as used
					matchPositions = append(matchPositions, i)
					foundThisWord = true
					break
				}
			}
		}

		if foundThisWord {
			continue
		}

		// 1. Check for exact match first
		for i, inputWord := range tempInputWords {
			if inputWord == "" {
				continue
			}
			if inputWord == cmdName {
				foundThisWord = true
				exactCount++
				matchPositions = append(matchPositions, i)
				tempInputWords[i] = "" // Mark as used
				break
			}
		}

		// 2. If no exact match, check for alias
		if !foundThisWord {
			for i, inputWord := range tempInputWords {
				if inputWord == "" {
					continue
				}
				if e.getAlias(inputWord) == e.getAlias(cmdName) {
					foundThisWord = true
					matchPositions = append(matchPositions, i)
					tempInputWords[i] = "" // Mark as used
					break
				}
			}
		}

		if !foundThisWord {
			return false, nil, 0, 0
		}
	}

	// Pass 2: match <text$...> / <text&...> placeholders with remaining unused tokens
	for _, cmdName := range commandNames {
		if spec, isPlaceholder := ParsePlaceholderSpec(cmdName); isPlaceholder && spec.Type == "text" {
			bindKey := spec.VarName
			if spec.IsTemp {
				bindKey = "&" + spec.VarName
			}
			var remaining []string
			started := false
			for i, w := range tempInputWords {
				if w == "" {
					continue
				}
				if checkLeftovers && !started && e.isIgnoredWord(w) {
					continue
				}
				started = true
				remaining = append(remaining, w)
				tempInputWords[i] = ""
			}
			if len(remaining) == 0 {
				return false, nil, 0, 0
			}
			variables[bindKey] = strconv.Quote(strings.Join(remaining, " "))
		}
	}

	if checkLeftovers {
		for _, w := range tempInputWords {
			if w != "" && !e.isIgnoredWord(w) {
				return false, nil, 0, 0
			}
		}
	}

	inOrder := 0
	if len(matchPositions) >= 2 {
		ordered := true
		for k := 1; k < len(matchPositions); k++ {
			if matchPositions[k] <= matchPositions[k-1] {
				ordered = false
				break
			}
		}
		if ordered {
			inOrder = 1
		}
	}

	return true, variables, exactCount, inOrder
}

// tryExecuteCommandFromFile attempts to parse and execute a command from a given .if file.
// Returns true if a matching command was found and executed.
func (e *Engine) tryExecuteCommandFromFile(filePath string, inputWords []string, roomName string) bool {
	data, err := e.ReadGameFile(filePath)
	if err != nil {
		return false
	}

	commandsRoom, ok := e.loadFileAbstraction(string(data), "", true)
	if !ok {
		return false
	}

	for _, cmd := range commandsRoom.Commands {
		if len(cmd.Names) > 0 && strings.HasPrefix(cmd.Names[0], "_") {
			continue
		}
		isMatch, vars := e.matchCommand(inputWords, cmd.Names)
		if isMatch {
			commandSection := getSectionByLine(string(data), cmd.Line)
			e.SetScriptContext(roomName, "")
			e.SetCommandVariables(vars)

			e.pushParseFile(filePath, cmd.Line+1)
			e.interpret(commandSection)
			e.flowSignal = flowNone
			e.popParseFile()

			e.ClearCommandVariables()
			return true
		}
	}

	return false
}

// calculateObjectScore determines how well an object matches the input.
// Returns 0 if no alternative's mandatory names are present.
// Returns higher score for more optional matches.
func (e *Engine) calculateObjectScore(obj object, inputWords []string) int {
	score, _ := e.calculateObjectScoreWithPool(obj, inputWords)
	return score
}

func (e *Engine) calculateObjectScoreDetailed(obj object, inputWords []string) (int, int) {
	score, exact, _ := e.calculateObjectScoreWithPoolDetailed(obj, inputWords)
	return score, exact
}

// calculateObjectScoreWithPool scores every stacked-@ alternative of obj
// and returns the best score plus the input pool with that alternative's
// matched mandatory/optional words blanked out (word-consumption pooling).
func (e *Engine) calculateObjectScoreWithPool(obj object, inputWords []string) (int, []string) {
	score, _, pool := e.calculateObjectScoreWithPoolDetailed(obj, inputWords)
	return score, pool
}

func (e *Engine) calculateObjectScoreWithPoolDetailed(obj object, inputWords []string) (int, int, []string) {
	bestScore := 0
	bestExact := 0
	bestTotal := 0
	bestPool := make([]string, len(inputWords))
	copy(bestPool, inputWords)
	for _, alt := range obj.alternatives() {
		score, exact, pool := e.scoreAlternativeDetailed(obj, alt, inputWords)
		if score > 0 {
			total := score*64 + exact*2
			if total > bestTotal {
				bestTotal = total
				bestScore = score
				bestExact = exact
				bestPool = pool
			}
		}
	}
	return bestScore, bestExact, bestPool
}

func (e *Engine) scoreAlternativeDetailed(obj object, alt nameAlt, inputWords []string) (int, int, []string) {
	tempInput := make([]string, len(inputWords))
	copy(tempInput, inputWords)

	// Internal objects (leading '_' or containing ':') cannot be matched
	// directly by player input unless an explicit non-internal alias exists.
	if len(alt.Names) == 0 {
		if strings.HasPrefix(obj.Name, "_") || strings.Contains(obj.Name, ":") {
			return 0, 0, tempInput
		}
	} else {
		for _, n := range alt.Names {
			if strings.HasPrefix(n, "_") || strings.Contains(n, ":") {
				return 0, 0, tempInput
			}
		}
	}

	exactCount := 0
	var score int

	if len(alt.Names) == 0 {
		matchName := false
		for i, word := range tempInput {
			if word != "" && strings.EqualFold(word, obj.Name) {
				matchName = true
				exactCount++
				tempInput[i] = ""
				break
			}
		}
		if !matchName {
			for i, word := range tempInput {
				if word != "" && e.getAlias(word) == e.getAlias(obj.Name) {
					matchName = true
					tempInput[i] = ""
					break
				}
			}
		}
		if !matchName {
			return 0, 0, tempInput
		}
		score = 10
	} else {
		// 1. Mandatory Names Check (exact first, then alias)
		for _, name := range alt.Names {
			found := false
			for i, w := range tempInput {
				if w != "" && strings.EqualFold(w, name) {
					tempInput[i] = ""
					exactCount++
					found = true
					break
				}
			}
			if !found {
				for i, w := range tempInput {
					if w != "" && e.getAlias(w) == e.getAlias(name) {
						tempInput[i] = ""
						found = true
						break
					}
				}
			}
			if !found {
				return 0, 0, tempInput
			}
		}
		score = 10 + len(alt.Names)
	}

	for _, optName := range alt.OptionalNames {
		found := false
		for i, w := range tempInput {
			if w != "" && strings.EqualFold(w, optName) {
				score += 5
				exactCount++
				tempInput[i] = "" // Mark as used
				found = true
				break
			}
		}
		if !found {
			for i, w := range tempInput {
				if w != "" && e.getAlias(w) == e.getAlias(optName) {
					score += 5
					tempInput[i] = "" // Mark as used
					found = true
					break
				}
			}
		}
		if !found {
			// Penalty for unmatched optional word (disambiguation scoring).
			score -= 1
		}
	}

	if score <= 0 {
		return 0, 0, tempInput
	}
	return score, exactCount, tempInput
}
