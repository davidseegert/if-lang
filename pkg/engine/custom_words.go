package engine

import (
	"path/filepath"
	"sort"
	"strings"
)

type wordDef struct {
	Name        string
	Line        int // 1-based line number of the ^ header
	Indentation int
}

type wordEntry struct {
	section string
	path    string
	line    int // 1-based line number of the ^ header
}

// ValidCallbackNames lists all recognized global lifecycle callback names (snake_case).
var ValidCallbackNames = map[string]bool{
	"on_load":                true,
	"before_input":           true,
	"after_input":            true,
	"before_output":          true,
	"after_output":           true,
	"before_known_command":   true,
	"after_known_command":    true,
	"before_unknown_command": true,
	"after_unknown_command":  true,
}

// getWordSectionByLine returns the indented body lines following a single ^ header
// at 1-based lineNumber.
func getWordSectionByLine(file string, lineNumber int) string {
	lines := strings.Split(file, "\n")
	headerIdx := lineNumber - 1
	if headerIdx < 0 || headerIdx >= len(lines) {
		return ""
	}
	indent := leadingWhitespaceCount(lines[headerIdx])
	var b strings.Builder
	for i := headerIdx + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || leadingWhitespaceCount(lines[i]) > indent {
			b.WriteString(lines[i])
			b.WriteByte('\n')
		} else {
			break
		}
	}
	return b.String()
}

// wordTargetKind classifies a parsed word call or ~ reference.
type wordTargetKind uint8

const (
	wordTargetInvalid      wordTargetKind = iota
	wordTargetBare                        // name or ^name (bubble-up: obj -> parent -> room -> global)
	wordTargetGlobal                      // ^^name (explicit global)
	wordTargetRoom                        // #room^name
	wordTargetObject                      // @obj^name
	wordTargetGlobalObject                // @@obj^name
	wordTargetRoomObject                  // #room@obj^name
)

type parsedWordTarget struct {
	kind     wordTargetKind
	room     string // without '#'
	obj      string // without '@'
	wordName string // lowercase word name
}

// parseWordCallTarget parses an explicit word call token (^name, ^^name, #room^name,
// @obj^name, @@obj^name, #room@obj^name). Bare names without '^' return ok=false.
func parseWordCallTarget(token string) (parsedWordTarget, bool) {
	if !strings.Contains(token, "^") {
		return parsedWordTarget{}, false
	}
	return parseWordTargetBody(token, false)
}

// parseWordRefTarget parses a ~... word reference token (~name, ~^name, ~^^name,
// ~#room^name, ~@obj^name, ~@@obj^name, ~#room@obj^name).
func parseWordRefTarget(token string) (parsedWordTarget, bool) {
	if !strings.HasPrefix(token, "~") || len(token) < 2 {
		return parsedWordTarget{}, false
	}
	return parseWordTargetBody(token[1:], true)
}

func parseWordTargetBody(s string, allowBare bool) (parsedWordTarget, bool) {
	if s == "" {
		return parsedWordTarget{}, false
	}
	// Explicit global: ^^name
	if strings.HasPrefix(s, "^^") {
		name := s[2:]
		if !isValidVariableName(name) {
			return parsedWordTarget{}, false
		}
		return parsedWordTarget{
			kind:     wordTargetGlobal,
			wordName: strings.ToLower(name),
		}, true
	}
	// Explicit local/bubble: ^name
	if strings.HasPrefix(s, "^") {
		name := s[1:]
		if !isValidVariableName(name) {
			return parsedWordTarget{}, false
		}
		return parsedWordTarget{
			kind:     wordTargetBare,
			wordName: strings.ToLower(name),
		}, true
	}
	// Global object: @@obj^name
	if strings.HasPrefix(s, "@@") {
		caret := strings.IndexByte(s, '^')
		if caret <= 2 {
			return parsedWordTarget{}, false
		}
		obj := s[2:caret]
		name := s[caret+1:]
		if obj == "" || strings.ContainsAny(obj, "@#$^~") || !isValidVariableName(name) {
			return parsedWordTarget{}, false
		}
		return parsedWordTarget{
			kind:     wordTargetGlobalObject,
			obj:      obj,
			wordName: strings.ToLower(name),
		}, true
	}
	// Object: @obj^name
	if strings.HasPrefix(s, "@") {
		caret := strings.IndexByte(s, '^')
		if caret <= 1 {
			return parsedWordTarget{}, false
		}
		obj := s[1:caret]
		name := s[caret+1:]
		if obj == "" || strings.ContainsAny(obj, "@#$^~") || !isValidVariableName(name) {
			return parsedWordTarget{}, false
		}
		return parsedWordTarget{
			kind:     wordTargetObject,
			obj:      obj,
			wordName: strings.ToLower(name),
		}, true
	}
	// Room or room+object: #room^name or #room@obj^name
	if strings.HasPrefix(s, "#") {
		caret := strings.IndexByte(s, '^')
		if caret <= 1 {
			return parsedWordTarget{}, false
		}
		prefix := s[1:caret]
		name := s[caret+1:]
		if !isValidVariableName(name) {
			return parsedWordTarget{}, false
		}
		if at := strings.IndexByte(prefix, '@'); at >= 0 {
			roomName := prefix[:at]
			obj := prefix[at+1:]
			if roomName == "" || obj == "" || strings.ContainsAny(roomName, "@#$^~") || strings.ContainsAny(obj, "@#$^~") {
				return parsedWordTarget{}, false
			}
			return parsedWordTarget{
				kind:     wordTargetRoomObject,
				room:     roomName,
				obj:      obj,
				wordName: strings.ToLower(name),
			}, true
		}
		if prefix == "" || strings.ContainsAny(prefix, "@#$^~") {
			return parsedWordTarget{}, false
		}
		return parsedWordTarget{
			kind:     wordTargetRoom,
			room:     prefix,
			wordName: strings.ToLower(name),
		}, true
	}
	// Bare name (only allowed for ~name)
	if allowBare && isValidVariableName(s) {
		return parsedWordTarget{
			kind:     wordTargetBare,
			wordName: strings.ToLower(s),
		}, true
	}
	return parsedWordTarget{}, false
}

func (e *Engine) reportWordErrorOnce(key string, errKey i18nKey, arg string) {
	e.mu.Lock()
	if e.reportedWordErrors == nil {
		e.reportedWordErrors = make(map[string]bool)
	}
	if e.reportedWordErrors[key] {
		e.mu.Unlock()
		return
	}
	e.reportedWordErrors[key] = true
	e.mu.Unlock()
	e.i18nError(errKey, arg)
}

func (e *Engine) isBuiltinWord(name string) bool {
	if len(e.Words) == 0 {
		return false
	}
	_, ok := e.Words[strings.ToLower(name)]
	return ok
}

// loadGlobalWords parses words.if and words/*.if for top-level ^ definitions.
func (e *Engine) loadGlobalWords() {
	e.mu.RLock()
	if e.globalWordsCache != nil {
		e.mu.RUnlock()
		return
	}
	e.mu.RUnlock()

	wordsMap := make(map[string]wordEntry)
	gameDir := e.getGameFolderPath()

	consider := func(content, fullPath string) {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return
		}
		for _, w := range abs.Words {
			low := strings.ToLower(w.Name)
			if e.isBuiltinWord(low) {
				e.reportWordErrorOnce("builtin:global:"+low, ErrorBuiltinWordOverride, w.Name)
				continue
			}
			if _, exists := wordsMap[low]; exists {
				e.reportWordErrorOnce("dup:global:"+low, ErrorDuplicateWord, w.Name)
				continue
			}
			wordsMap[low] = wordEntry{
				section: getWordSectionByLine(content, w.Line),
				path:    fullPath,
				line:    w.Line,
			}
		}
	}

	if data, err := e.ReadGameFile(filepath.Join(gameDir, "words.if")); err == nil {
		consider(string(data), filepath.Join(gameDir, "words.if"))
	}
	if entries, err := e.ReadGameDir(filepath.Join(gameDir, "words")); err == nil {
		var names []string
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && strings.HasSuffix(entry.Name(), ".if") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			fullPath := filepath.Join(gameDir, "words", name)
			if data, err := e.ReadGameFile(fullPath); err == nil {
				consider(string(data), fullPath)
			}
		}
	}

	e.mu.Lock()
	e.globalWordsCache = wordsMap
	e.mu.Unlock()
}

// loadCallbacks parses callbacks.if and callbacks/*.if for top-level ^ hook definitions.
func (e *Engine) loadCallbacks() {
	e.mu.RLock()
	if e.callbacksCache != nil {
		e.mu.RUnlock()
		return
	}
	e.mu.RUnlock()

	cbMap := make(map[string]wordEntry)
	gameDir := e.getGameFolderPath()

	consider := func(content, fullPath string) {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return
		}
		for _, w := range abs.Words {
			low := strings.ToLower(w.Name)
			if _, exists := cbMap[low]; exists {
				e.reportWordErrorOnce("dup:callback:"+low, ErrorDuplicateWord, w.Name)
				continue
			}
			cbMap[low] = wordEntry{
				section: getWordSectionByLine(content, w.Line),
				path:    fullPath,
				line:    w.Line,
			}
		}
	}

	if data, err := e.ReadGameFile(filepath.Join(gameDir, "callbacks.if")); err == nil {
		consider(string(data), filepath.Join(gameDir, "callbacks.if"))
	}
	if entries, err := e.ReadGameDir(filepath.Join(gameDir, "callbacks")); err == nil {
		var names []string
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && strings.HasSuffix(entry.Name(), ".if") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			fullPath := filepath.Join(gameDir, "callbacks", name)
			if data, err := e.ReadGameFile(fullPath); err == nil {
				consider(string(data), fullPath)
			}
		}
	}

	e.mu.Lock()
	e.callbacksCache = cbMap
	e.mu.Unlock()
}

// resolvedCustomWord holds the concrete body and execution context of a resolved ^ word.
type resolvedCustomWord struct {
	entry        wordEntry
	switchCtx    bool
	targetRoom   string // "#room" or ""
	targetObject string // "obj" (no '@') or ""
	canonicalRef string // canonical "~..." ref for equality & persistence
}

// findWordInObjectAndParents looks for ^ wordName directly on obj, then walks its < parent chain.
func (e *Engine) findWordInObjectAndParents(obj object, objFileData, objFilePath, roomRef, objCanonName, wordName string) (resolvedCustomWord, bool) {
	low := strings.ToLower(wordName)
	for _, w := range obj.Words {
		if strings.EqualFold(w.Name, low) {
			ref := "~@" + objCanonName + "^" + low
			if roomRef != "" {
				ref = "~" + roomRef + "@" + objCanonName + "^" + low
			}
			return resolvedCustomWord{
				entry: wordEntry{
					section: getWordSectionByLine(objFileData, w.Line),
					path:    objFilePath,
					line:    w.Line,
				},
				switchCtx:    true,
				targetRoom:   roomRef,
				targetObject: objCanonName,
				canonicalRef: ref,
			}, true
		}
	}
	// Walk < parent chain in objects/
	visited := make(map[string]bool)
	curr := strings.TrimPrefix(obj.Parent, "@")
	for depth := 0; curr != "" && depth < 32; depth++ {
		cLow := strings.ToLower(curr)
		if visited[cLow] {
			break
		}
		visited[cLow] = true
		parentObj, parentPath, ok := e.loadGlobalObjectDef(curr)
		if !ok {
			break
		}
		parentData, err := e.ReadGameFile(parentPath)
		if err == nil {
			for _, w := range parentObj.Words {
				if strings.EqualFold(w.Name, low) {
					ref := "~@" + objCanonName + "^" + low
					if roomRef != "" {
						ref = "~" + roomRef + "@" + objCanonName + "^" + low
					}
					return resolvedCustomWord{
						entry: wordEntry{
							section: getWordSectionByLine(string(parentData), w.Line),
							path:    parentPath,
							line:    w.Line,
						},
						switchCtx:    true,
						targetRoom:   roomRef,
						targetObject: objCanonName,
						canonicalRef: ref,
					}, true
				}
			}
		}
		curr = strings.TrimPrefix(parentObj.Parent, "@")
	}
	return resolvedCustomWord{}, false
}

// findRoomWord looks up a room-scoped ^ wordName directly on roomRef.
func (e *Engine) findRoomWord(roomRef, wordName string) (resolvedCustomWord, bool) {
	if roomRef == "" || strings.EqualFold(roomRef, "#_hidden") {
		return resolvedCustomWord{}, false
	}
	if !strings.HasPrefix(roomRef, "#") {
		roomRef = "#" + extractRoomName(roomRef)
	}
	roomData, ok := e.getRoom(roomRef)
	if !ok {
		return resolvedCustomWord{}, false
	}
	rAbs, ok := e.loadRoomAbstraction(roomRef, false)
	if !ok {
		return resolvedCustomWord{}, false
	}
	roomPath := e.roomNameToRoomPath(roomRef)
	low := strings.ToLower(wordName)
	for _, w := range rAbs.Words {
		if strings.EqualFold(w.Name, low) {
			return resolvedCustomWord{
				entry: wordEntry{
					section: getWordSectionByLine(roomData, w.Line),
					path:    roomPath,
					line:    w.Line,
				},
				switchCtx:    true,
				targetRoom:   roomRef,
				targetObject: "",
				canonicalRef: "~" + roomRef + "^" + low,
			}, true
		}
	}
	return resolvedCustomWord{}, false
}

// findObjectWordInRoom resolves objName inside a specific roomRef (walking < parent).
func (e *Engine) findObjectWordInRoom(roomRef, objName, wordName string) (resolvedCustomWord, bool) {
	if roomRef == "" {
		return resolvedCustomWord{}, false
	}
	if !strings.HasPrefix(roomRef, "#") {
		roomRef = "#" + extractRoomName(roomRef)
	}
	roomData, ok := e.getRoom(roomRef)
	if !ok {
		return resolvedCustomWord{}, false
	}
	rAbs, ok := e.loadRoomAbstraction(roomRef, false)
	if !ok {
		return resolvedCustomWord{}, false
	}
	cleanObj := strings.TrimPrefix(objName, "@")
	roomPath := e.roomNameToRoomPath(roomRef)
	for _, obj := range rAbs.Objects {
		if objectMatchesRef(obj, cleanObj) {
			canon := strings.TrimPrefix(obj.Name, "@")
			return e.findWordInObjectAndParents(obj, roomData, roomPath, roomRef, canon, wordName)
		}
	}
	return resolvedCustomWord{}, false
}

// findObjectWordAny resolves @objName in current room, all rooms, or global objects/.
func (e *Engine) findObjectWordAny(objName, wordName string) (resolvedCustomWord, bool) {
	cleanObj := strings.TrimPrefix(objName, "@")
	if cleanObj == "" {
		return resolvedCustomWord{}, false
	}
	// 1. Current room first
	if curRoom := e.CurrentRoomName(); curRoom != "" {
		if res, ok := e.findObjectWordInRoom(curRoom, cleanObj, wordName); ok {
			return res, true
		}
	}
	// 2. All rooms
	for _, rName := range e.getAllRoomNames() {
		roomRef := "#" + rName
		if res, ok := e.findObjectWordInRoom(roomRef, cleanObj, wordName); ok {
			return res, true
		}
	}
	// 3. Global object definition
	return e.findGlobalObjectWord(cleanObj, wordName)
}

func (e *Engine) findGlobalObjectWord(objName, wordName string) (resolvedCustomWord, bool) {
	cleanObj := strings.TrimPrefix(objName, "@")
	obj, objPath, ok := e.loadGlobalObjectDef(cleanObj)
	if !ok {
		return resolvedCustomWord{}, false
	}
	data, err := e.ReadGameFile(objPath)
	if err != nil {
		return resolvedCustomWord{}, false
	}
	canon := strings.TrimPrefix(obj.Name, "@")
	return e.findWordInObjectAndParents(obj, string(data), objPath, "", canon, wordName)
}

func (e *Engine) findGlobalWord(wordName string) (resolvedCustomWord, bool) {
	e.loadGlobalWords()
	low := strings.ToLower(wordName)
	e.mu.RLock()
	entry, ok := e.globalWordsCache[low]
	e.mu.RUnlock()
	if !ok {
		return resolvedCustomWord{}, false
	}
	return resolvedCustomWord{
		entry:        entry,
		switchCtx:    false,
		canonicalRef: "~" + low,
	}, true
}

// resolveBubbleWord resolves a bare/unqualified custom word in current scope:
// Local Object (+ parents) -> Current Room -> Global words.
func (e *Engine) resolveBubbleWord(wordName string) (resolvedCustomWord, bool) {
	curRoom := e.CurrentRoomName()
	curObj := e.CurrentObjectName
	if curObj != "" {
		if curRoom != "" {
			if res, ok := e.findObjectWordInRoom(curRoom, curObj, wordName); ok {
				return res, true
			}
		}
		if res, ok := e.findGlobalObjectWord(curObj, wordName); ok {
			return res, true
		}
	}
	if curRoom != "" {
		if res, ok := e.findRoomWord(curRoom, wordName); ok {
			return res, true
		}
	}
	return e.findGlobalWord(wordName)
}

// resolveParsedWordTarget resolves any parsedWordTarget into its concrete word body & context.
func (e *Engine) resolveParsedWordTarget(pt parsedWordTarget) (resolvedCustomWord, bool) {
	switch pt.kind {
	case wordTargetBare:
		return e.resolveBubbleWord(pt.wordName)
	case wordTargetGlobal:
		return e.findGlobalWord(pt.wordName)
	case wordTargetRoom:
		return e.findRoomWord("#"+pt.room, pt.wordName)
	case wordTargetObject:
		return e.findObjectWordAny(pt.obj, pt.wordName)
	case wordTargetGlobalObject:
		return e.findGlobalObjectWord(pt.obj, pt.wordName)
	case wordTargetRoomObject:
		return e.findObjectWordInRoom("#"+pt.room, pt.obj, pt.wordName)
	default:
		return resolvedCustomWord{}, false
	}
}

// executeResolvedCustomWord runs a resolved custom word, switching script context if scoped
// and isolating flowReturn so `return` exits only the called word.
func (e *Engine) executeResolvedCustomWord(res resolvedCustomWord) {
	oldRoom := e.CurrentRoomName()
	oldObj := e.CurrentObjectName
	if res.switchCtx {
		targetRoom := res.targetRoom
		if targetRoom == "" {
			targetRoom = oldRoom
		}
		e.SetScriptContext(targetRoom, res.targetObject)
	}
	savedSignal := e.flowSignal
	e.flowSignal = flowNone
	e.pushParseFile(res.entry.path, res.entry.line+1)
	e.interpret(res.entry.section)
	e.popParseFile()
	if e.flowSignal == flowReturn {
		e.flowSignal = savedSignal
	}
	if res.switchCtx {
		e.SetScriptContext(oldRoom, oldObj)
	}
}

// canonicalizeWordRefForPush binds/canonicalizes a ~... token when pushed onto the stack.
// If the target resolves in current scope, returns its canonical scoped ~... ref so passing
// it across scopes preserves its target object/room. If unresolved (e.g. ~on_ask passed to
// word_of or exists), returns the normalized ~... token without erroring.
func (e *Engine) canonicalizeWordRefForPush(token string) string {
	pt, ok := parseWordRefTarget(token)
	if !ok {
		return token
	}
	if res, found := e.resolveParsedWordTarget(pt); found {
		return res.canonicalRef
	}
	// Preserve canonical form even when unresolved (e.g. for `exists` or `word_of`)
	switch pt.kind {
	case wordTargetBare:
		return "~" + pt.wordName
	case wordTargetGlobal:
		return "~^^" + pt.wordName
	case wordTargetRoom:
		return "~#" + pt.room + "^" + pt.wordName
	case wordTargetObject:
		return "~@" + pt.obj + "^" + pt.wordName
	case wordTargetGlobalObject:
		return "~@@" + pt.obj + "^" + pt.wordName
	case wordTargetRoomObject:
		return "~#" + pt.room + "@" + pt.obj + "^" + pt.wordName
	default:
		return token
	}
}

// wordRefExists checks whether a ~... word ref resolves to a defined custom word.
func (e *Engine) wordRefExists(ref string) bool {
	pt, ok := parseWordRefTarget(ref)
	if !ok {
		return false
	}
	_, found := e.resolveParsedWordTarget(pt)
	return found
}

// wordOfScope resolves wordName (from a ~... ref) on a runtime @obj, #room@obj, or #room target.
// Returns the canonical ~... ref, or "" (empty quoted string) if not found.
func (e *Engine) wordOfScope(target, wordRef string) string {
	pt, ok := parseWordRefTarget(wordRef)
	if !ok || pt.wordName == "" {
		return `""`
	}
	wordName := pt.wordName
	target = strings.TrimSpace(target)
	if strings.HasPrefix(target, "@@") {
		if res, found := e.findGlobalObjectWord(target[2:], wordName); found {
			return res.canonicalRef
		}
		return `""`
	}
	if strings.HasPrefix(target, "@") {
		if res, found := e.findObjectWordAny(target[1:], wordName); found {
			return res.canonicalRef
		}
		return `""`
	}
	if strings.HasPrefix(target, "#") {
		if at := strings.IndexByte(target, '@'); at > 1 {
			roomRef := target[:at]
			objName := target[at+1:]
			if res, found := e.findObjectWordInRoom(roomRef, objName, wordName); found {
				return res.canonicalRef
			}
			return `""`
		}
		if res, found := e.findRoomWord(target, wordName); found {
			return res.canonicalRef
		}
		return `""`
	}
	return `""`
}
