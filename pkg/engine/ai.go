package engine

import (
	"context"
	"log"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// AIMode controls when the external AI intent resolver runs.
type AIMode string

const (
	AIModeOff      AIMode = "off"
	AIModeFallback AIMode = "fallback"
	AIModeAlways   AIMode = "always"
)

const (
	defaultAITimeoutMs = 5000
	maxAICommandLen    = 200
)

// ParseAIMode parses a mode string into a valid AIMode.
func ParseAIMode(raw string) (AIMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "off":
		return AIModeOff, true
	case "fallback":
		return AIModeFallback, true
	case "always":
		return AIModeAlways, true
	default:
		return "", false
	}
}

// AIRequest is sent from the engine to an external AIResolver implementation.
type AIRequest struct {
	Input     string
	Catalog   string
	Room      string
	Reason    string
	Context   string
	Prompt    string
	TimeoutMs int
}

// AIResult is the normalized output from an AIResolver.
type AIResult struct {
	Command string // Single-line .if-native command (empty means no match)
	Stderr  string // Optional bounded diagnostic output from the sidecar
}

// AIResolver resolves free-form player input into a single canonical .if command.
type AIResolver interface {
	Resolve(ctx context.Context, req AIRequest) (AIResult, error)
}

// SetAIResolver attaches an external AI resolver and host-configured defaults.
// Passing nil disables AI resolution regardless of game state.
func (e *Engine) SetAIResolver(resolver AIResolver, defaultMode AIMode, timeoutMs int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.aiResolver = resolver
	if mode, ok := ParseAIMode(string(defaultMode)); ok {
		e.aiDefaultMode = mode
	} else {
		e.aiDefaultMode = AIModeOff
	}
	if timeoutMs > 0 {
		e.aiTimeoutMs = timeoutMs
	} else {
		e.aiTimeoutMs = defaultAITimeoutMs
	}
}

// EffectiveAIMode returns the active AI mode for the current turn.
// Order: no resolver -> "off"; otherwise game variable ($_ai_mode) -> host ai.if default -> "off".
func (e *Engine) EffectiveAIMode() AIMode {
	e.mu.RLock()
	resolver := e.aiResolver
	defaultMode := e.aiDefaultMode
	e.mu.RUnlock()

	if resolver == nil {
		return AIModeOff
	}
	if saved, ok := e.readKeyValue(e.getCurrentFilePath(), "$_ai_mode"); ok {
		if mode, valid := ParseAIMode(saved); valid {
			return mode
		}
	}
	if mode, valid := ParseAIMode(string(defaultMode)); valid {
		return mode
	}
	return AIModeOff
}

// aiTurnCatalog holds both the plain-text catalog sent to the sidecar and the
// strict allowlist used to validate and dispatch any returned command.
type aiTurnCatalog struct {
	text     string
	objects  map[string]*aiCatalogObject
	commands []aiCatalogCommand
}

type aiCatalogObject struct {
	canonicalName string
	roomCtx       string
	allowBare     bool
	bareSection   string
	commands      []aiCatalogObjectCmd
}

type aiCatalogObjectCmd struct {
	names    []string
	section  string
	filePath string
	roomCtx  string
	line     int
}

type aiCatalogCommand struct {
	names   []string
	section string
	path    string
	line    int
	isRoom  bool
}

var aiMetaCommands = map[string]bool{
	"quit":    true,
	"exit":    true,
	"save":    true,
	"load":    true,
	"restart": true,
	"reset":   true,
	"debug":   true,
}

func (e *Engine) isAIMetaWord(word string) bool {
	w := strings.ToLower(strings.TrimSpace(word))
	if w == "" {
		return false
	}
	if aiMetaCommands[w] {
		return true
	}
	canonical := e.getAlias(w)
	return aiMetaCommands[canonical]
}

// isAIMetaBypass reports whether raw player input invokes a meta or dev command
// that must bypass AI even in "always" mode so the player can always save/quit.
func (e *Engine) isAIMetaBypass(inputWords []string) bool {
	if len(inputWords) == 0 {
		return false
	}
	first := e.getAlias(inputWords[0])
	if _, ok := e.InputCommands[first]; ok {
		return true
	}
	return e.isAIMetaWord(first)
}

func hasPasswordPlaceholder(names []string) bool {
	for _, tok := range names {
		if spec, ok := ParsePlaceholderSpec(tok); ok && spec.Type == "password" {
			return true
		}
	}
	return false
}

func (e *Engine) isExcludedAICommand(names []string) bool {
	if len(names) == 0 {
		return true
	}
	if strings.HasPrefix(names[0], "_") {
		return true
	}
	if hasPasswordPlaceholder(names) {
		return true
	}
	if e.isAIMetaWord(names[0]) {
		return true
	}
	return false
}

func (e *Engine) tryAIResolve(input string, room room, roomData string, reason string) bool {
	e.mu.RLock()
	resolver := e.aiResolver
	timeoutMs := e.aiTimeoutMs
	e.mu.RUnlock()

	if resolver == nil {
		return false
	}
	e.aiAttemptedThisTurn = true

	trimmedInput := strings.TrimSpace(input)
	if trimmedInput == "" {
		return false
	}

	cat := e.buildAICatalog(room, roomData)
	if strings.TrimSpace(cat.text) == "" {
		return false
	}

	if timeoutMs <= 0 {
		timeoutMs = defaultAITimeoutMs
	}

	req := AIRequest{
		Input:     trimmedInput,
		Catalog:   cat.text,
		Room:      strings.TrimPrefix(room.Name, "#"),
		Reason:    reason,
		Context:   e.buildAIContext(),
		Prompt:    e.loadAIPrompt(),
		TimeoutMs: timeoutMs,
	}

	res, err := resolver.Resolve(context.Background(), req)
	if res.Stderr != "" && e.IsDebug() {
		log.Printf("if-ai stderr: %s", res.Stderr)
	}
	if err != nil {
		if e.IsDebug() {
			log.Printf("if-ai resolve error: %v", err)
		}
		return false
	}

	return e.executeAIResolvedCommand(res.Command, cat, room, roomData)
}

func (e *Engine) buildAIContext() string {
	if focus, ok := e.readKeyValue(e.getCurrentFilePath(), "$_focus"); ok {
		focus = strings.TrimSpace(focus)
		if focus != "" {
			return "Focus: " + focus
		}
	}
	return ""
}

func (e *Engine) loadAIPrompt() string {
	promptPath := filepath.Join(e.getGameFolderPath(), "ai", "prompt.if")
	data, err := e.ReadGameFile(promptPath)
	if err != nil {
		return ""
	}
	raw := strings.ReplaceAll(string(data), "\r\n", "\n")
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "'") {
			continue
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func (e *Engine) buildAICatalog(room room, roomData string) *aiTurnCatalog {
	cat := &aiTurnCatalog{
		objects: make(map[string]*aiCatalogObject),
	}

	var aliasHints []string
	var objLines []string
	var cmdLines []string
	seenLines := make(map[string]bool)

	addLine := func(dst *[]string, line string) {
		if line == "" || seenLines[line] {
			return
		}
		seenLines[line] = true
		*dst = append(*dst, line)
	}

	roomCleanName := strings.TrimSuffix(extractRoomName(room.Name), ".if")
	roomVal := "#" + roomCleanName
	roomPath := e.roomNameToRoomPath(room.Name)
	locState := e.loadLocationState()

	registerObject := func(obj object, srcData string, objRoomCtx string, filePath string) {
		canonical := strings.TrimPrefix(strings.TrimSpace(obj.Name), "@")
		if canonical == "" {
			return
		}
		key := strings.ToLower(canonical)
		if _, exists := cat.objects[key]; exists {
			return
		}

		bareSec := getSection(srcData, "@", obj.Name)
		if bareSec == "" {
			bareSec = getSection(srcData, "@", canonical)
		}

		entry := &aiCatalogObject{
			canonicalName: canonical,
			roomCtx:       objRoomCtx,
			allowBare:     objectSectionHasDirectContent(bareSec),
			bareSection:   bareSec,
		}

		// Collect direct + inherited commands
		seenCmdSig := make(map[string]bool)
		e.collectObjectAICommands(obj, srcData, objRoomCtx, filePath, make(map[string]bool), seenCmdSig, &entry.commands)

		if !entry.allowBare && len(entry.commands) == 0 {
			return
		}
		cat.objects[key] = entry

		if hint := formatObjectAliasHint(canonical, obj); hint != "" {
			aliasHints = append(aliasHints, hint)
		}
		if entry.allowBare {
			addLine(&objLines, "@"+canonical)
		}
		for _, oc := range entry.commands {
			addLine(&objLines, "@"+canonical+"!"+strings.Join(oc.names, " "))
		}
	}

	// 1. Reachable room objects
	for _, obj := range room.Objects {
		cleanName := strings.TrimPrefix(obj.Name, "@")
		globalPath := filepath.Join(e.getGameFolderPath(), "objects", cleanName+".if")
		baseKey := roomVal + "@" + cleanName
		if e.GameFileExists(globalPath) {
			baseKey = "@" + cleanName
		}
		if !e.objectInScopeRoom(baseKey, locState, roomVal, roomVal) {
			continue
		}
		registerObject(obj, roomData, room.Name, roomPath)
	}

	// 2. Dynamically moved objects & inventory objects in scope (sorted for determinism)
	if len(locState) > 0 {
		for _, key := range sortedStateKeys(locState) {
			if !strings.HasSuffix(key, "$_location") {
				continue
			}
			baseKey := strings.TrimSuffix(key, "$_location")
			if !e.objectInScope(baseKey, locState, "#_hidden") {
				continue
			}
			if e.isCurrentPlayerInventoryParent(e.effectiveParent(baseKey, locState)) {
				if amtStr, ok := locState[baseKey+"$_amount"]; ok {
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
			objRoomCtx := ""
			if strings.HasPrefix(baseKey, "#") {
				if lastAt := strings.LastIndex(baseKey, "@"); lastAt != -1 {
					objRoomCtx = baseKey[:lastAt]
				}
			}
			loaded, ok := e.loadFileAbstraction(string(data), objRoomCtx, true)
			if !ok {
				continue
			}
			searchName := strings.TrimPrefix(objName, "@")
			var matched *object
			for i := range loaded.Objects {
				if strings.EqualFold(strings.TrimPrefix(loaded.Objects[i].Name, "@"), searchName) {
					matched = &loaded.Objects[i]
					break
				}
			}
			if matched == nil && len(loaded.Objects) == 1 {
				matched = &loaded.Objects[0]
			}
			if matched != nil {
				registerObject(*matched, string(data), objRoomCtx, filePath)
			}
		}
	}

	// 3. Room commands
	for _, cmd := range room.Commands {
		if e.isExcludedAICommand(cmd.Names) {
			continue
		}
		sec := getSectionByLine(roomData, cmd.Line)
		cat.commands = append(cat.commands, aiCatalogCommand{
			names:   append([]string(nil), cmd.Names...),
			section: sec,
			path:    roomPath,
			line:    cmd.Line,
			isRoom:  true,
		})
		addLine(&cmdLines, "!"+strings.Join(cmd.Names, " "))
	}

	// 4. Global commands (commands.if + commands/*.if)
	for _, gc := range e.loadGlobalCommands() {
		if e.isExcludedAICommand(gc.names) {
			continue
		}
		sec := getSectionByLine(gc.content, gc.line)
		cat.commands = append(cat.commands, aiCatalogCommand{
			names:   append([]string(nil), gc.names...),
			section: sec,
			path:    gc.path,
			line:    gc.line,
			isRoom:  false,
		})
		addLine(&cmdLines, "!"+strings.Join(gc.names, " "))
	}

	sort.Strings(aliasHints)

	var sections []string
	if len(aliasHints) > 0 {
		sections = append(sections, strings.Join(aliasHints, "\n"))
	}
	if len(cmdLines) > 0 {
		sections = append(sections, strings.Join(cmdLines, "\n"))
	}
	if len(objLines) > 0 {
		sections = append(sections, strings.Join(objLines, "\n"))
	}
	cat.text = strings.Join(sections, "\n")
	return cat
}

func (e *Engine) collectObjectAICommands(obj object, srcData string, roomCtx string, filePath string, visited map[string]bool, seenCmdSig map[string]bool, out *[]aiCatalogObjectCmd) {
	objKey := strings.ToLower(strings.TrimPrefix(obj.Name, "@"))
	if objKey != "" {
		if visited[objKey] {
			return
		}
		visited[objKey] = true
	}

	for _, cmd := range obj.Commands {
		if e.isExcludedAICommand(cmd.Names) {
			continue
		}
		sig := strings.ToLower(strings.Join(cmd.Names, " "))
		if seenCmdSig[sig] {
			continue
		}
		seenCmdSig[sig] = true
		*out = append(*out, aiCatalogObjectCmd{
			names:    append([]string(nil), cmd.Names...),
			section:  getSectionByLine(srcData, cmd.Line),
			filePath: filePath,
			roomCtx:  roomCtx,
			line:     cmd.Line,
		})
	}

	if parentName, _ := effectiveObjectParent(obj.Name, obj.Parent); parentName != "" {
		cleanParent := strings.TrimPrefix(parentName, "@")
		parentKey := strings.ToLower(cleanParent)
		if !visited[parentKey] {
			expectedFile := strings.ReplaceAll(cleanParent, " ", "_") + ".if"
			e.FindDefinition("objects", cleanParent, func(content string, path string) bool {
				parentAbs, ok := e.loadFileAbstractionWithObjContext(content, roomCtx, obj.Name, true)
				if !ok {
					return false
				}
				var parentObj object
				matched := false
				for _, o := range parentAbs.Objects {
					if strings.EqualFold(strings.TrimPrefix(o.Name, "@"), cleanParent) {
						parentObj = o
						matched = true
						break
					}
				}
				if !matched && len(parentAbs.Objects) == 1 && strings.EqualFold(filepath.Base(path), expectedFile) {
					parentObj = parentAbs.Objects[0]
					matched = true
				}
				if !matched {
					return false
				}
				e.collectObjectAICommands(parentObj, content, roomCtx, path, visited, seenCmdSig, out)
				return true
			})
		}
	}
}

// objectSectionHasDirectContent reports whether an object definition contains
// top-level body lines outside of `!` command definitions and `$`/`&` declarations.
func objectSectionHasDirectContent(section string) bool {
	if strings.TrimSpace(section) == "" {
		return false
	}
	inCommand := false
	cmdIndent := 0
	for _, rawLine := range strings.Split(strings.ReplaceAll(section, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}
		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		if inCommand {
			if indent > cmdIndent {
				continue
			}
			inCommand = false
		}
		if strings.HasPrefix(trimmed, "!") {
			inCommand = true
			cmdIndent = indent
			continue
		}
		if strings.HasPrefix(trimmed, "$") || strings.HasPrefix(trimmed, "&") {
			continue
		}
		return true
	}
	return false
}

// formatObjectAliasHint returns a compact alias hint line only when the object
// has multi-word or alternative names beyond its canonical identifier.
func formatObjectAliasHint(canonical string, obj object) string {
	var extras []string
	seen := map[string]bool{strings.ToLower(canonical): true}
	for _, alt := range obj.alternatives() {
		parts := append([]string(nil), alt.OptionalNames...)
		parts = append(parts, alt.Names...)
		phrase := strings.TrimSpace(strings.Join(parts, " "))
		if phrase != "" && !seen[strings.ToLower(phrase)] {
			seen[strings.ToLower(phrase)] = true
			extras = append(extras, phrase)
		}
	}
	if len(extras) == 0 {
		return ""
	}
	return "# @" + canonical + " (" + strings.Join(extras, ", ") + ")"
}

func (e *Engine) announceAIResolved(cmdLine string) {
	if e.hasConfigMessage("_message_ai_resolved") {
		e.TempVariables["_command"] = cmdLine
		e.runConfigMessage("_message_ai_resolved")
	}
}

func (e *Engine) executeAIResolvedCommand(cmdLine string, cat *aiTurnCatalog, room room, roomData string) bool {
	cmdLine = strings.TrimSpace(cmdLine)
	if cmdLine == "" || strings.EqualFold(cmdLine, "NONE") || strings.ContainsAny(cmdLine, "\n\r") || len(cmdLine) > maxAICommandLen {
		return false
	}

	// 1. Room / global command: !command [args...]
	if strings.HasPrefix(cmdLine, "!") {
		cmdText := strings.TrimSpace(cmdLine[1:])
		if cmdText == "" {
			return false
		}
		tokens := tokenizePlayerInput(cmdText)
		if len(tokens) == 0 {
			return false
		}
		words := make([]string, len(tokens))
		for i, tok := range tokens {
			words[i] = tok.Value
		}
		words = e.applyPhraseAliases(words)

		var bestCmd *aiCatalogCommand
		var bestVars map[string]string
		bestScore := -1
		for i := range cat.commands {
			c := &cat.commands[i]
			ok, vars, exact, inOrder := e.matchCommandScored(words, c.names)
			if !ok {
				continue
			}
			if nonTextTokenCount(c.names) >= 2 && inOrder == 0 {
				continue
			}
			// Prefer room commands over global commands on ties, matching deterministic parser precedence.
			roomBonus := 0
			if c.isRoom {
				roomBonus = 100000
			}
			score := roomBonus + len(c.names)*64 + exact*2 + inOrder
			if bestCmd == nil || score > bestScore {
				bestCmd = c
				bestVars = vars
				bestScore = score
			}
		}
		if bestCmd == nil {
			return false
		}

		e.announceAIResolved(cmdLine)
		e.SetScriptContext(room.Name, "")
		e.SetCommandVariables(bestVars)
		e.pushParseFile(bestCmd.path, bestCmd.line+1)
		e.executeCallback("_before_known_command")
		e.interpret(bestCmd.section)
		e.flowSignal = flowNone
		e.executeCallback("_after_known_command")
		e.popParseFile()
		e.ClearCommandVariables()
		return true
	}

	// 2. Object command (@obj!cmd [args...]) or bare object inspection (@obj)
	if strings.HasPrefix(cmdLine, "@") {
		rest := cmdLine[1:]
		objRef := rest
		cmdText := ""
		hasBang := false
		if bangIdx := strings.IndexByte(rest, '!'); bangIdx != -1 {
			objRef = rest[:bangIdx]
			cmdText = strings.TrimSpace(rest[bangIdx+1:])
			hasBang = true
		}
		objRef = strings.TrimSpace(objRef)
		if objRef == "" {
			return false
		}

		objEntry, ok := cat.objects[strings.ToLower(objRef)]
		if !ok {
			return false
		}

		// Bare object inspection (@lamp)
		if !hasBang || cmdText == "" {
			if !objEntry.allowBare || objEntry.bareSection == "" {
				return false
			}
			e.announceAIResolved(cmdLine)
			e.rememberFocus(match{objectName: objEntry.canonicalName})
			e.executeCallback("_before_known_command")
			e.SetScriptContext(objEntry.roomCtx, objEntry.canonicalName)
			e.interpret(objEntry.bareSection)
			e.flowSignal = flowNone
			e.executeCallback("_after_known_command")
			return true
		}

		tokens := tokenizePlayerInput(cmdText)
		if len(tokens) == 0 {
			return false
		}
		words := make([]string, len(tokens))
		for i, tok := range tokens {
			words[i] = tok.Value
		}
		words = e.applyPhraseAliases(words)

		var bestMatch *match
		bestScore := -1
		for _, oc := range objEntry.commands {
			matched, vars, exact, inOrder := e.matchCommandScored(words, oc.names)
			if !matched {
				continue
			}
			if nonTextTokenCount(oc.names) >= 2 && inOrder == 0 {
				continue
			}
			score := len(oc.names)*64 + exact*2 + inOrder
			if bestMatch == nil || score > bestScore {
				bestScore = score
				bestMatch = &match{
					section:      oc.section,
					score:        score,
					roomName:     oc.roomCtx,
					objectName:   objEntry.canonicalName,
					filePath:     oc.filePath,
					variables:    vars,
					line:         oc.line,
					commandNames: append([]string(nil), oc.names...),
				}
			}
		}
		if bestMatch == nil {
			return false
		}

		e.announceAIResolved(cmdLine)
		e.rememberFocus(*bestMatch)
		e.executeObjectMatch(*bestMatch)
		return true
	}

	return false
}

func nonTextTokenCount(names []string) int {
	count := 0
	for _, tok := range names {
		if spec, ok := ParsePlaceholderSpec(tok); ok && spec.Type == "text" {
			continue
		}
		count++
	}
	return count
}
