package engine

import (
	"path/filepath"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
)

type room struct {
	Name            string
	Commands        []command
	Words           []wordDef
	Objects         []object
	Variables       map[string]string
	SharedVariables map[string]bool
	TempVariables   map[string]string
	Path            string
}

type nameAlt struct {
	Names         []string
	OptionalNames []string
	Primary       string
	Parent        string
	Shared        bool
	Line          int
}

type object struct {
	Name            string
	Names           []string
	OptionalNames   []string
	Alts            []nameAlt // stacked @ lines: one alternative per header line, canonical (last) included
	Commands        []command
	Words           []wordDef
	Line            int
	Indentation     int
	Parent          string
	Shared          bool
	Variables       map[string]string
	SharedVariables map[string]bool
	TempVariables   map[string]string
	Path            string
}

// finalizeCanonical picks the canonical header of a stacked-@ group:
// always the FIRST header line (mirrors stacked ! commands, whose first
// line is primary). Canonical fields (Name/Names/Path/Line) are set from
// that header; the group parent is harvested from the first header that
// carries one (authors should put < parent on the first line). All
// headers remain available as matching alternatives.
func finalizeCanonical(obj *object, basePath string) {
	if obj == nil || len(obj.Alts) <= 1 {
		return
	}
	chosen := obj.Alts[0]
	obj.Name = chosen.Primary
	obj.Names = chosen.Names
	obj.OptionalNames = chosen.OptionalNames
	obj.Parent = chosen.Parent
	if obj.Parent == "" {
		for _, alt := range obj.Alts {
			if alt.Parent != "" {
				obj.Parent = alt.Parent
				break
			}
		}
	}
	for _, alt := range obj.Alts {
		if alt.Shared {
			obj.Shared = true
			break
		}
	}
	obj.Path = basePath + "@" + chosen.Primary
	obj.Line = chosen.Line
}

// alternatives returns every stacked @ header as a matching alternative.
// Without stacked headers it is the single canonical Names/OptionalNames pair.
func (o object) alternatives() []nameAlt {
	if len(o.Alts) > 0 {
		return o.Alts
	}
	return []nameAlt{{Names: o.Names, OptionalNames: o.OptionalNames}}
}

type command struct {
	Names       []string
	Line        int
	Indentation int
}

func getLineWords(roomData string, lineNumber int) ([]string, bool) {
	lines := strings.Split(roomData, "\n")
	if lineNumber >= len(lines) {
		return []string{}, false
	}
	return strings.Fields(lines[lineNumber]), true
}

/*
loadRoomAbstraction takes a room name as parameter and returns a room object and a boolean indicating success.
*/
func (e *Engine) loadRoomAbstraction(roomName string, enableConditionalParsing bool) (room, bool) {
	if e.StaticGameData {
		e.mu.RLock()
		if cached, ok := e.roomAbstractionCache[roomName]; ok {
			e.mu.RUnlock()
			return cached, true
		}
		e.mu.RUnlock()
	}

	// TODO: Are room names really needed?
	roomData, ok := e.getRoom(roomName)

	if !ok {
		return room{}, false
	}

	roomAbstraction, ok, cacheable := e.loadFileAbstractionInternal(roomData, roomName, "", enableConditionalParsing)
	if !ok {
		return room{}, false
	}
	roomAbstraction.Name = roomName

	if e.StaticGameData && cacheable {
		e.mu.Lock()
		if e.roomAbstractionCache == nil {
			e.roomAbstractionCache = make(map[string]room)
		}
		e.roomAbstractionCache[roomName] = roomAbstraction
		e.mu.Unlock()
	}

	return roomAbstraction, true
}

type templateLine struct {
	indentation int
	words       []Token
	isRaw       bool
	isComment   bool
	isBlank     bool
}

type fileTemplate struct {
	lines                         []templateLine
	conditionalAffectsAbstraction bool
}

// compileFileTemplate tokenizes a source file once. The abstraction parser can
// then reuse the prepared lines instead of splitting/tokenizing the file on
// every turn. Conditionals are still evaluated dynamically unless the template
// proves that no structural directive depends on them.
func compileFileTemplate(fileContent string) *fileTemplate {
	rawLines := strings.Split(fileContent, "\n")
	tpl := &fileTemplate{lines: make([]templateLine, len(rawLines))}
	for i, line := range rawLines {
		_, isRaw := rawLineContent(line)
		trimmed := strings.TrimSpace(line)
		var words []Token
		if len(trimmed) > 0 && (trimmed[0] == '?' || trimmed[0] == '~') {
			words = splitScriptString(line)
		} else {
			words = splitQuotedString(line)
		}
		tpl.lines[i] = templateLine{
			indentation: leadingWhitespaceCount(line),
			words:       words,
			isRaw:       isRaw,
			isComment:   strings.HasPrefix(trimmed, "'"),
			isBlank:     trimmed == "",
		}
	}
	tpl.conditionalAffectsAbstraction = analyzeConditionalAffects(tpl.lines)
	return tpl
}

// analyzeConditionalAffects conservatively reports whether a structural
// directive (@, !, ^, $, &) appears inside a conditional block that the
// abstraction parser can see. If false, the parsed room structure is
// independent of the current game state and may be cached across turns.
func analyzeConditionalAffects(lines []templateLine) bool {
	inCommandIndent := -1
	var condIndents []int
	for _, l := range lines {
		if l.isRaw {
			continue
		}
		if l.isBlank {
			// A blank line may terminate parser skipping depending on its
			// indentation; keep enclosing conditionals active conservatively.
			continue
		}
		if inCommandIndent != -1 {
			if l.indentation > inCommandIndent {
				continue
			}
			inCommandIndent = -1
		}
		for len(condIndents) > 0 && l.indentation <= condIndents[len(condIndents)-1] {
			condIndents = condIndents[:len(condIndents)-1]
		}
		if len(l.words) == 0 || l.isComment || l.words[0].Value == "'" {
			continue
		}
		first := l.words[0].Value
		if first == "?" {
			condIndents = append(condIndents, l.indentation)
			continue
		}
		structural := first == "@" || first == "@*" || strings.HasPrefix(first, "@") || first == "!" || first == "^" || first == "$" || first == "$*" || first == "&"
		if len(condIndents) > 0 && structural {
			return true
		}
		if first == "!" || first == "^" {
			inCommandIndent = l.indentation
		}
	}
	return false
}

func (e *Engine) getFileTemplate(fileContent string) *fileTemplate {
	if e.StaticGameData {
		e.mu.RLock()
		if tpl, ok := e.fileTemplateCache[fileContent]; ok {
			e.mu.RUnlock()
			return tpl
		}
		e.mu.RUnlock()
	}

	tpl := compileFileTemplate(fileContent)

	if e.StaticGameData {
		e.mu.Lock()
		if e.fileTemplateCache == nil {
			e.fileTemplateCache = make(map[string]*fileTemplate)
		}
		if existing, ok := e.fileTemplateCache[fileContent]; ok {
			e.mu.Unlock()
			return existing
		}
		e.fileTemplateCache[fileContent] = tpl
		e.mu.Unlock()
	}
	return tpl
}

// Todo: 	Description
/*
	loadFileAbstraction takes a raw file and a roomName and returns a room object and a boolean indicating success.
*/
func (e *Engine) loadFileAbstraction(fileContent string, roomName string, enableConditionalParsing bool) (room, bool) {
	return e.loadFileAbstractionWithObjContext(fileContent, roomName, "", enableConditionalParsing)
}

func (e *Engine) loadFileAbstractionWithObjContext(fileContent string, roomName string, overrideObjName string, enableConditionalParsing bool) (room, bool) {
	r, ok, _ := e.loadFileAbstractionInternal(fileContent, roomName, overrideObjName, enableConditionalParsing)
	return r, ok
}

func (e *Engine) loadFileAbstractionInternal(fileContent string, roomName string, overrideObjName string, enableConditionalParsing bool) (room, bool, bool) {

	basePath := ""
	if roomName != "" {
		basePath = "#" + roomName
	}

	var selectedObject *object = nil
	var prevAtLine bool // previous processed line was an @ header (stacked-alias merging)

	room := room{
		Name:            roomName,
		Commands:        []command{},
		Words:           []wordDef{},
		Objects:         []object{},
		Variables:       map[string]string{},
		SharedVariables: map[string]bool{},
		TempVariables:   map[string]string{},
		Path:            basePath,
	}

	tpl := e.getFileTemplate(fileContent)
	lines := tpl.lines
	i := 0

	var skipping bool = false
	var skipIndentation int = -1
	var inCommandIndent int = -1

	// Store original command variables to restore later
	originalCommandVariables := e.CurrentCommandVariables
	defer e.SetCommandVariables(originalCommandVariables)

	for i < len(lines) {
		line := lines[i]
		indentation := line.indentation

		// Preformatted (|) lines are opaque: their content is never
		// a definition or directive.
		if line.isRaw {
			i++
			continue
		}

		// Check if we are skipping
		if skipping {
			if indentation > skipIndentation {
				i++
				continue
			}
			// Stop skipping
			skipping = false
			skipIndentation = -1
		}

		// Skip inside command bodies (lines indented under !)
		if inCommandIndent != -1 {
			if line.isBlank || indentation > inCommandIndent {
				i++
				continue
			}
			inCommandIndent = -1
		}

		words := line.words

		if len(words) < 1 {
			i++
			continue
		}

		// Handle Conditional Parsing
		if words[0].Value == "?" {
			if enableConditionalParsing {
				// Set context for variable resolution
				contextObj := overrideObjName
				if contextObj == "" && selectedObject != nil {
					contextObj = selectedObject.Name
				}

				// Save current context and set new context for evaluation
				oldRoomName := e.CurrentRoomName()
				oldObjectName := e.CurrentObjectName

				// Ensure we have a valid reference format for SetScriptContext (#Name)
				// This handles cases where roomName might be a path or simple name
				targetRef := roomName
				if roomName != "" {
					simpleName := extractRoomName(roomName)
					targetRef = "#" + simpleName
				}

				e.SetScriptContext(targetRef, contextObj)

				// Push parse context for error reporting
				filePath := ""
				if roomName != "" {
					// Check if roomName contains path separator (like "rooms/name.if")
					if strings.Contains(roomName, "/") || strings.HasSuffix(roomName, ".if") {
						// It's already a path, use it directly
						filePath = filepath.Join(e.getGameFolderPath(), roomName)
					} else {
						// It's a simple room name or reference, ensure it has #
						ref := roomName
						if !strings.HasPrefix(ref, "#") {
							ref = "#" + ref
						}
						// Use parser helper to get full path
						filePath = e.roomNameToRoomPath(ref)
					}
				}
				if filePath != "" {
					e.pushParseFile(filePath, i+1)
				}

				// Clear stack and evaluate the condition
				e.clearStack()
				result := false
				if e.interpretScriptLine(words[1:]) {
					result = e.stackPopBoolean()
				}

				// Pop parse context
				if filePath != "" {
					e.popParseFile()
				}

				// Restore original context
				e.SetScriptContext(oldRoomName, oldObjectName)

				if !result {
					skipping = true
					skipIndentation = indentation
				}
			}
			// If conditional parsing is disabled, we ignore the ? line and process the block (by NOT skipping).
			// This effectively treats the condition as TRUE / passes through.

			i++
			continue
		}

		// Comment lines never break a stacked-@ header group (and do not
		// deselect the current object; the next dedented content line does).
		if line.isComment {
			i++
			continue
		}

		if selectedObject != nil && indentation <= selectedObject.Indentation {
			// A same-indent @ line following stacked headers continues the
			// group; anything else finalizes the group before deselecting.
			isStackedAt := prevAtLine && strings.HasPrefix(words[0].Value, "@") && indentation == selectedObject.Indentation
			if !isStackedAt {
				if prevAtLine {
					finalizeCanonical(selectedObject, basePath)
				}
				selectedObject = nil
				prevAtLine = false
			}
		}

		if !strings.HasPrefix(words[0].Value, "@") {
			if prevAtLine && selectedObject != nil {
				finalizeCanonical(selectedObject, basePath)
			}
			prevAtLine = false
		}
		if strings.HasPrefix(words[0].Value, "@") {

			// Normalize tokens to separate @ (or @*) if it's attached
			// We work with a slice of string values for easier manipulation
			var tokens []string
			isSharedObj := false
			if words[0].Value == "@*" {
				isSharedObj = true
				tokens = append(tokens, "@")
				for i := 1; i < len(words); i++ {
					tokens = append(tokens, words[i].Value)
				}
			} else if strings.HasPrefix(words[0].Value, "@*") {
				isSharedObj = true
				tokens = append(tokens, "@", words[0].Value[2:])
				for i := 1; i < len(words); i++ {
					tokens = append(tokens, words[i].Value)
				}
			} else if words[0].Value == "@" {
				// Format: @ name ...
				for _, w := range words {
					tokens = append(tokens, w.Value)
				}
			} else {
				// Format: @name ...
				// Split the first token
				tokens = append(tokens, "@")
				tokens = append(tokens, words[0].Value[1:])
				for i := 1; i < len(words); i++ {
					tokens = append(tokens, words[i].Value)
				}
			}

			if len(tokens) > 1 {
				// Find colon for parent
				colonIndex := -1
				for idx, val := range tokens {
					if val == "<" {
						colonIndex = idx
						break
					}
				}
				parent := ""
				if colonIndex != -1 && len(tokens) > colonIndex {
					parent = tokens[colonIndex+1]
				}

				// Parse Object Name
				// Syntax: @name, optional parts
				// Example: @red_key or @key, red

				// Reconstruct the full definition string before inheritance symbol
				fullDef := ""
				endIndex := len(tokens)
				if colonIndex != -1 {
					endIndex = colonIndex
				}

				for k := 1; k < endIndex; k++ {
					fullDef += tokens[k] + " "
				}
				fullDef = strings.TrimSpace(fullDef)

				var mandatoryPart string
				var optionalPart string

				if strings.Contains(fullDef, ",") {
					parts := strings.SplitN(fullDef, ",", 2)
					mandatoryPart = strings.TrimSpace(parts[0])
					optionalPart = strings.TrimSpace(parts[1])
				} else {
					mandatoryPart = fullDef
				}

				// Split by underscore to get words
				// We also need to handle spaces if they were present in input (though splitQuotedString splits them)
				// Since we joined them back, we rely on _ and space as separators now

				parseWords := func(input string) []string {
					if input == "" {
						return []string{}
					}
					// Replace underscores with spaces
					withSpaces := strings.ReplaceAll(input, "_", " ")
					return strings.Fields(withSpaces)
				}

				names := parseWords(mandatoryPart)
				optionalNames := parseWords(optionalPart)

				// Let's use the first word of mandatory part as the primary identifier (Name).
				// This is important for variable scoping (#room@Name$var).

				primaryName := ""
				if len(names) > 0 {
					// Use original token for primary name if possible to preserve cases?
					// Actually we want the identifier to be consistent.
					// If input is `@red_key`, names=['red', 'key']. Name="red_key".
					// If input is `@key, red`, names=['key']. Name="key".

					// Let's stick to using the first token as the "Name" for backward compatibility,
					// BUT we must strip commas if they attached to it.
					firstToken := tokens[1]
					primaryName = strings.TrimSuffix(firstToken, ",")
				}

				if prevAtLine && selectedObject != nil && indentation == selectedObject.Indentation {
					// Stacked @ line: another name for the SAME object. Record it
					// as an alternative match set; canonical fields are chosen at
					// group finalize time (always the first header).
					selectedObject.Alts = append(selectedObject.Alts, nameAlt{Names: names, OptionalNames: optionalNames, Primary: primaryName, Parent: parent, Shared: isSharedObj, Line: i})
					if isSharedObj {
						selectedObject.Shared = true
					}
				} else {
					if prevAtLine && selectedObject != nil {
						finalizeCanonical(selectedObject, basePath)
					}
					object := object{
						Name:            primaryName,
						Names:           names,
						OptionalNames:   optionalNames,
						Alts:            []nameAlt{{Names: names, OptionalNames: optionalNames, Primary: primaryName, Parent: parent, Shared: isSharedObj, Line: i}},
						Commands:        []command{},
						Words:           []wordDef{},
						Line:            i,
						Indentation:     indentation,
						Parent:          parent,
						Shared:          isSharedObj,
						Variables:       map[string]string{},
						SharedVariables: map[string]bool{},
						TempVariables:   map[string]string{},
						Path:            basePath + "@" + primaryName,
					}
					room.Objects = append(room.Objects, object)
					selectedObject = &room.Objects[len(room.Objects)-1]
				}
				prevAtLine = true
			}
		}
		i++

		if words[0].Value == "!" {
			rawTokens := make([]string, 0, len(words)-1)
			for _, word := range words[1:] {
				rawTokens = append(rawTokens, word.Value)
			}
			for _, pattern := range ir.ExpandCommandPatternTokens(rawTokens) {
				command := command{
					Names:       pattern,
					Line:        i,
					Indentation: indentation,
				}
				if selectedObject != nil {
					selectedObject.Commands = append(selectedObject.Commands, command)
				} else {
					room.Commands = append(room.Commands, command)
				}
			}
			inCommandIndent = indentation
		}

		if strings.HasPrefix(words[0].Value, "^") {
			tokValues := make([]string, len(words))
			for ti, tok := range words {
				tokValues[ti] = tok.Value
			}
			wordName, params, variadic, _, _ := ir.ParseWordHeader(tokValues)
			if wordName != "" {
				low := strings.ToLower(wordName)
				wd := wordDef{
					Name:        low,
					Params:      params,
					Variadic:    variadic,
					Line:        i,
					Indentation: indentation,
				}
				if selectedObject != nil {
					if e.isBuiltinWord(low) {
						e.reportWordErrorOnce("builtin:"+basePath+"@"+selectedObject.Name+":"+low, ErrorBuiltinWordOverride, wordName)
					} else {
						dup := false
						for _, existing := range selectedObject.Words {
							if strings.EqualFold(existing.Name, low) {
								dup = true
								break
							}
						}
						if dup {
							e.reportWordErrorOnce("dup:"+basePath+"@"+selectedObject.Name+":"+low, ErrorDuplicateWord, wordName)
						} else {
							selectedObject.Words = append(selectedObject.Words, wd)
						}
					}
				} else {
					// Top-level ^ in a room file (roomName != "") checks builtin & same-room duplicates;
					// standalone words.if / words/*.if (roomName == "") is validated by loadGlobalWords.
					if roomName != "" {
						if e.isBuiltinWord(low) {
							e.reportWordErrorOnce("builtin:"+basePath+":"+low, ErrorBuiltinWordOverride, wordName)
						} else {
							dup := false
							for _, existing := range room.Words {
								if strings.EqualFold(existing.Name, low) {
									dup = true
									break
								}
							}
							if dup {
								e.reportWordErrorOnce("dup:"+basePath+":"+low, ErrorDuplicateWord, wordName)
							} else {
								room.Words = append(room.Words, wd)
							}
						}
					} else {
						room.Words = append(room.Words, wd)
					}
				}
			}
			inCommandIndent = indentation
		}

		if words[0].Value == "$" || words[0].Value == "$*" {
			isSharedVar := words[0].Value == "$*"
			// TODO: Check for variables in states file and use these if set instead of file value?
			// right now this is handled by the variable lookup itself
			// IDEA: There could be two stages of room abstraction:
			// 1. Loading the 'raw' room as it is
			// 2. Resolving variables and other dependencies (inheritance, moved objects, etc.)
			if len(words) < 3 {
				e.i18nError(ErrorVariableNoValue, "$"+words[1].Value)
			} else {
				if selectedObject != nil {
					selectedObject.Variables[words[1].Value] = words[2].Value
					if isSharedVar {
						selectedObject.SharedVariables[words[1].Value] = true
					}
				} else {
					room.Variables[words[1].Value] = words[2].Value
					if isSharedVar {
						room.SharedVariables[words[1].Value] = true
					}
				}
			}
		}

		if words[0].Value == "&" {
			if len(words) < 3 {
				e.i18nError(ErrorVariableNoValue, "&"+words[1].Value)
			} else {
				if selectedObject != nil {
					selectedObject.TempVariables[words[1].Value] = words[2].Value
				} else {
					room.TempVariables[words[1].Value] = words[2].Value
				}
			}
		}

	}
	if selectedObject != nil {
		finalizeCanonical(selectedObject, basePath)
	}
	selectedObject = nil

	e.expandParsedCommandRefs(&room, roomName)

	cacheable := tpl != nil && !tpl.conditionalAffectsAbstraction
	return room, true, cacheable
}
