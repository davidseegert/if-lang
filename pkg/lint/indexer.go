package lint

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/lex"
)

// Token represents a parsed token on a line with 0-indexed column bounds.
type Token struct {
	Value    string
	StartCol int // 0-indexed byte/column offset
	EndCol   int // 0-indexed byte/column offset (exclusive)
}

// TokenizeLine splits a line into tokens, stopping at a standalone comment token "'".
func TokenizeLine(line string) []Token {
	spans := lex.Scan(line, lex.Options{StopAtComment: true})
	tokens := make([]Token, 0, len(spans))
	for _, sp := range spans {
		tokens = append(tokens, Token{
			Value:    line[sp.Start:sp.End],
			StartCol: sp.Start,
			EndCol:   sp.End,
		})
	}
	return tokens
}

// TokenizeScriptLine splits a script/condition line in a single pass with '('
// and ')' as standalone delimiters so quoted strings right after '(' remain intact.
func TokenizeScriptLine(line string) []Token {
	spans := lex.Scan(line, lex.Options{StopAtComment: true, SplitParens: true})
	tokens := make([]Token, 0, len(spans))
	for _, sp := range spans {
		tokens = append(tokens, Token{
			Value:    line[sp.Start:sp.End],
			StartCol: sp.Start,
			EndCol:   sp.End,
		})
	}
	return tokens
}

// NormalizeScriptTokens splits '(' and ')' into standalone delimiter tokens for
// script-expression contexts while preserving quoted strings and column spans.
func NormalizeScriptTokens(tokens []Token) []Token {
	out := make([]Token, 0, len(tokens))
	for _, tok := range tokens {
		if !strings.ContainsAny(tok.Value, "()") {
			out = append(out, tok)
			continue
		}
		spans := lex.Scan(tok.Value, lex.Options{SplitParens: true})
		for _, sp := range spans {
			out = append(out, Token{
				Value:    tok.Value[sp.Start:sp.End],
				StartCol: tok.StartCol + sp.Start,
				EndCol:   tok.StartCol + sp.End,
			})
		}
	}
	return out
}

// NormalizeKey normalizes an identifier for case-insensitive and macOS NFD/NFC-safe lookup.
func NormalizeKey(s string) string {
	replacer := strings.NewReplacer(
		"a\u0308", "ä",
		"o\u0308", "ö",
		"u\u0308", "ü",
		"A\u0308", "ä",
		"O\u0308", "ö",
		"U\u0308", "ü",
		"e\u0301", "é",
		"E\u0301", "é",
	)
	return strings.ToLower(replacer.Replace(s))
}

// Location represents a 0-indexed source range in a file.
type Location struct {
	File     string `json:"file"`
	Line     int    `json:"line"`     // 0-indexed line number
	StartCol int    `json:"startCol"` // 0-indexed start character
	EndCol   int    `json:"endCol"`   // 0-indexed end character
}

// SymbolKind classifies a definition in a .if project.
type SymbolKind string

const (
	SymbolRoom     SymbolKind = "room"
	SymbolObject   SymbolKind = "object"
	SymbolWord     SymbolKind = "word"
	SymbolVariable SymbolKind = "variable"
	SymbolCommand  SymbolKind = "command"
	SymbolChoice   SymbolKind = "choice"
)

// SymbolDef holds metadata and source location for a defined symbol.
type SymbolDef struct {
	Name          string         `json:"name"`
	Kind          SymbolKind     `json:"kind"`
	Detail        string         `json:"detail"`
	Documentation string         `json:"documentation"`
	Location      Location       `json:"location"`
	EndLine       int            `json:"endLine"`
	Scope         string         `json:"scope"` // "global" or room name
	Parent        string         `json:"parent,omitempty"`
	Shared        bool           `json:"shared,omitempty"`
	Params        []ir.WordParam `json:"params,omitempty"`
	Variadic      bool           `json:"variadic,omitempty"`
	Children      []SymbolDef    `json:"children,omitempty"`
}

func formatWordParamsSig(wordName string, params []ir.WordParam, variadic bool) string {
	if len(params) == 0 && !variadic {
		return "^ " + wordName
	}
	parts := make([]string, 0, len(params)+3)
	parts = append(parts, "^", wordName)
	for _, p := range params {
		parts = append(parts, p.Raw)
	}
	if variadic {
		parts = append(parts, "...")
	}
	return strings.Join(parts, " ")
}

// Index holds the workspace symbol index for a .if game directory.
type Index struct {
	GameDir              string
	StartRoom            string // Starting room from objects/_player.if $_location (defaults to "_login" if rooms/_login.if exists, else "_main")
	hasExplicitStartRoom bool
	Rooms                map[string]SymbolDef   // Normalized room name -> SymbolDef
	Objects              map[string][]SymbolDef // Normalized object name -> []SymbolDef (global & room-scoped)
	Words                map[string]SymbolDef   // Normalized global custom word name -> SymbolDef
	ScopedWords          map[string][]SymbolDef // Normalized custom word name -> all definitions (global, room, object)
	Callbacks            map[string]SymbolDef   // Normalized callback name -> SymbolDef
	Variables            map[string][]SymbolDef // Normalized variable name (without $ or &) -> []SymbolDef
	Commands             []SymbolDef            // Global and room commands
	Aliases              map[string][]string    // Normalized word -> synonym group
	Overlays             map[string]string      // Absolute file path -> unsaved buffer content
}

// NewIndex creates a new empty Index for gameDir.
func NewIndex(gameDir string) *Index {
	return &Index{
		GameDir:     gameDir,
		StartRoom:   "_main",
		Rooms:       make(map[string]SymbolDef),
		Objects:     make(map[string][]SymbolDef),
		Words:       make(map[string]SymbolDef),
		ScopedWords: make(map[string][]SymbolDef),
		Callbacks:   make(map[string]SymbolDef),
		Variables:   make(map[string][]SymbolDef),
		Aliases:     make(map[string][]string),
		Overlays:    make(map[string]string),
	}
}

// ResolveGameDir locates the root game data directory starting from a workspace or file path.
func ResolveGameDir(startPath string) string {
	if startPath == "" {
		startPath = "."
	}
	abs, err := filepath.Abs(startPath)
	if err == nil {
		startPath = abs
	}

	info, err := os.Stat(startPath)
	if err == nil && !info.IsDir() {
		startPath = filepath.Dir(startPath)
	}

	isGameRoot := func(dir string) bool {
		if dir == "" {
			return false
		}
		if st, err := os.Stat(filepath.Join(dir, "rooms")); err == nil && st.IsDir() {
			return true
		}
		if st, err := os.Stat(filepath.Join(dir, "commands.if")); err == nil && !st.IsDir() {
			return true
		}
		if st, err := os.Stat(filepath.Join(dir, "variables.if")); err == nil && !st.IsDir() {
			return true
		}
		return false
	}

	// 1. Check startPath or its ancestors (e.g., if startPath is data/rooms/kitchen.if)
	curr := startPath
	for i := 0; i < 5; i++ {
		if isGameRoot(curr) {
			return curr
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		curr = parent
	}

	// 2. Check common subdirectories (data, if/data)
	candidates := []string{
		filepath.Join(startPath, "data"),
		filepath.Join(startPath, "if", "data"),
	}
	for _, c := range candidates {
		if isGameRoot(c) {
			return c
		}
	}

	return startPath
}

// SetOverlay sets or updates an in-memory buffer override for an open editor file.
func (idx *Index) SetOverlay(filePath, content string) {
	if abs, err := filepath.Abs(filePath); err == nil {
		filePath = abs
	}
	idx.Overlays[filePath] = content
}

// RemoveOverlay removes an in-memory buffer override.
func (idx *Index) RemoveOverlay(filePath string) {
	if abs, err := filepath.Abs(filePath); err == nil {
		filePath = abs
	}
	delete(idx.Overlays, filePath)
}

// ReadFile reads a file from the overlay map if present, or from disk.
func (idx *Index) ReadFile(filePath string) (string, error) {
	if abs, err := filepath.Abs(filePath); err == nil {
		filePath = abs
	}
	if content, ok := idx.Overlays[filePath]; ok {
		return strings.ReplaceAll(content, "\r\n", "\n"), nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n"), nil
}

// Rebuild scans the game directory and populates all workspace symbol tables.
func (idx *Index) Rebuild() error {
	idx.StartRoom = "_main"
	idx.hasExplicitStartRoom = false
	idx.Rooms = make(map[string]SymbolDef)
	idx.Objects = make(map[string][]SymbolDef)
	idx.Words = make(map[string]SymbolDef)
	idx.ScopedWords = make(map[string][]SymbolDef)
	idx.Callbacks = make(map[string]SymbolDef)
	idx.Variables = make(map[string][]SymbolDef)
	idx.Commands = nil
	idx.Aliases = make(map[string][]string)

	if idx.GameDir == "" {
		return nil
	}

	// 1. Index Rooms (rooms/**/*.if)
	roomsDir := filepath.Join(idx.GameDir, "rooms")
	if st, err := os.Stat(roomsDir); err == nil && st.IsDir() {
		_ = filepath.WalkDir(roomsDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") || !strings.HasSuffix(d.Name(), ".if") {
				return nil
			}
			rel, err := filepath.Rel(roomsDir, path)
			if err != nil {
				return nil
			}
			roomName := filepath.ToSlash(strings.TrimSuffix(rel, ".if"))
			content, err := idx.ReadFile(path)
			if err != nil {
				return nil
			}

			preview := extractPreviewText(content)
			idx.Rooms[NormalizeKey(roomName)] = SymbolDef{
				Name:          roomName,
				Kind:          SymbolRoom,
				Detail:        "Room (#" + roomName + ")",
				Documentation: preview,
				Location: Location{
					File:     path,
					Line:     0,
					StartCol: 0,
					EndCol:   0,
				},
				Scope: "global",
			}

			idx.indexFileSymbols(path, content, "#"+roomName)
			return nil
		})
	}

	// 2. Index Global Objects (objects/*.if and objects.if)
	objectsDir := filepath.Join(idx.GameDir, "objects")
	if entries, err := os.ReadDir(objectsDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || !strings.HasSuffix(entry.Name(), ".if") {
				continue
			}
			fullPath := filepath.Join(objectsDir, entry.Name())
			content, err := idx.ReadFile(fullPath)
			if err != nil {
				continue
			}
			beforeCount := len(idx.Objects)
			idx.indexFileSymbols(fullPath, content, "global")
			// Fallback if object file didn't explicitly have `@ Name`
			objName := strings.TrimSuffix(entry.Name(), ".if")
			norm := NormalizeKey(objName)
			if _, ok := idx.Objects[norm]; !ok && len(idx.Objects) == beforeCount {
				idx.Objects[norm] = append(idx.Objects[norm], SymbolDef{
					Name:          objName,
					Kind:          SymbolObject,
					Detail:        "Global Object (@" + objName + ")",
					Documentation: extractPreviewText(content),
					Location:      Location{File: fullPath, Line: 0, StartCol: 0, EndCol: 0},
					Scope:         "global",
				})
			}
		}
	}
	if objectsFile := filepath.Join(idx.GameDir, "objects.if"); fileExists(objectsFile) {
		if content, err := idx.ReadFile(objectsFile); err == nil {
			idx.indexFileSymbols(objectsFile, content, "global")
		}
	}

	// 3. Index Custom Words & Lifecycle Callbacks (words.if and words/*.if — ^ name headers required)
	if wordsFile := filepath.Join(idx.GameDir, "words.if"); fileExists(wordsFile) {
		if content, err := idx.ReadFile(wordsFile); err == nil {
			idx.indexFileSymbols(wordsFile, content, "global")
		}
	}
	wordsDir := filepath.Join(idx.GameDir, "words")
	if entries, err := os.ReadDir(wordsDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || !strings.HasSuffix(entry.Name(), ".if") {
				continue
			}
			fullPath := filepath.Join(wordsDir, entry.Name())
			if content, err := idx.ReadFile(fullPath); err == nil {
				idx.indexFileSymbols(fullPath, content, "global")
			}
		}
	}

	// 4. Index Global Variables & Config (variables.if, config.if, commands.if, commands/*.if)
	for _, rootFile := range []string{"variables.if", "config.if", "commands.if"} {
		fullPath := filepath.Join(idx.GameDir, rootFile)
		if fileExists(fullPath) {
			if content, err := idx.ReadFile(fullPath); err == nil {
				idx.indexFileSymbols(fullPath, content, "global")
			}
		}
	}
	commandsDir := filepath.Join(idx.GameDir, "commands")
	if entries, err := os.ReadDir(commandsDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && strings.HasSuffix(entry.Name(), ".if") {
				fullPath := filepath.Join(commandsDir, entry.Name())
				if content, err := idx.ReadFile(fullPath); err == nil {
					idx.indexFileSymbols(fullPath, content, "global")
				}
			}
		}
	}

	// 5. Index Aliases (aliases.if and aliases/*.if)
	if aliasesFile := filepath.Join(idx.GameDir, "aliases.if"); fileExists(aliasesFile) {
		if content, err := idx.ReadFile(aliasesFile); err == nil {
			idx.indexAliases(content)
		}
	}
	aliasesDir := filepath.Join(idx.GameDir, "aliases")
	if entries, err := os.ReadDir(aliasesDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && strings.HasSuffix(entry.Name(), ".if") {
				fullPath := filepath.Join(aliasesDir, entry.Name())
				if content, err := idx.ReadFile(fullPath); err == nil {
					idx.indexAliases(content)
				}
			}
		}
	}

	// Ensure built-in @_player object is always known
	if _, ok := idx.Objects["_player"]; !ok {
		idx.Objects["_player"] = []SymbolDef{{
			Name:          "_player",
			Kind:          SymbolObject,
			Detail:        "Built-in Player Object (@_player)",
			Documentation: "Default active player object. Customize in `objects/_player.if`.",
			Scope:         "global",
		}}
	}
	if !idx.hasExplicitStartRoom {
		if _, hasLogin := idx.Rooms["_login"]; hasLogin {
			idx.StartRoom = "_login"
		}
	}

	return nil
}

func (idx *Index) indexAliases(content string) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var group []string
	flush := func() {
		if len(group) == 0 {
			return
		}
		copied := append([]string(nil), group...)
		for _, w := range copied {
			idx.Aliases[NormalizeKey(w)] = copied
		}
		group = nil
	}
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			flush()
			continue
		}
		if strings.HasPrefix(t, "'") {
			continue
		}
		group = append(group, t)
	}
	flush()
}

// ParseDocumentSymbols extracts hierarchical DocumentSymbol definitions for a single file.
func ParseDocumentSymbols(filePath, content string, scope string) []SymbolDef {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var symbols []SymbolDef
	var currentObj *SymbolDef
	currentObjIndent := -1
	skipLines := make(map[int]bool) // stacked alias-@ lines consumed by a group header

	for lineIdx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}
		if skipLines[lineIdx] {
			continue
		}
		indent := countLeadingWhitespace(line)
		tokens := TokenizeLine(line)
		if len(tokens) == 0 {
			continue
		}

		if currentObj != nil && indent <= currentObjIndent && tokens[0].Value != "@" && tokens[0].Value != "@*" {
			currentObj.EndLine = lineIdx - 1
			symbols = append(symbols, *currentObj)
			currentObj = nil
			currentObjIndent = -1
		}

		prefix := tokens[0].Value
		switch prefix {
		case "@", "@*":
			if len(tokens) >= 2 {
				if currentObj != nil && indent <= currentObjIndent {
					currentObj.EndLine = lineIdx
					symbols = append(symbols, *currentObj)
				}
				// Collect a stacked-@ group: consecutive @ / @* lines at the same
				// indent (blank lines and comments may intervene) are ONE
				// object with alternative names. Canonical = always the
				// first header line; the symbol anchors there too.
				type objHeaderInfo struct {
					name, parent string
					shared       bool
					tok          Token
					line         int
				}
				firstName, firstParent := parseObjectHeader(tokens)
				headers := []objHeaderInfo{{name: firstName, parent: firstParent, shared: prefix == "@*", tok: tokens[1], line: lineIdx}}
				for j := lineIdx + 1; j < len(lines); j++ {
					t := strings.TrimSpace(lines[j])
					if t == "" || strings.HasPrefix(t, "'") {
						continue
					}
					if countLeadingWhitespace(lines[j]) != indent {
						break
					}
					toks := TokenizeLine(lines[j])
					if len(toks) < 2 || (toks[0].Value != "@" && toks[0].Value != "@*") {
						break
					}
					hn, hp := parseObjectHeader(toks)
					headers = append(headers, objHeaderInfo{name: hn, parent: hp, shared: toks[0].Value == "@*", tok: toks[1], line: j})
					skipLines[j] = true
				}
				canon := headers[0]
				objName := canon.name
				parent := canon.parent
				isShared := canon.shared
				for _, h := range headers {
					if parent == "" && h.parent != "" {
						parent = h.parent
					}
					if h.shared {
						isShared = true
					}
				}
				detail := "Object (@" + objName + ")"
				if isShared {
					detail = "Shared Object (@*" + objName + ")"
				}
				var aliasNames []string
				for _, h := range headers {
					if !strings.EqualFold(h.name, objName) {
						aliasNames = append(aliasNames, h.name)
					}
				}
				if len(aliasNames) > 0 {
					detail += " aliases: " + strings.Join(aliasNames, ", ")
				}
				if parent != "" {
					detail += " < " + parent
				}
				currentObj = &SymbolDef{
					Name:     objName,
					Kind:     SymbolObject,
					Detail:   detail,
					Location: Location{File: filePath, Line: headers[0].line, StartCol: headers[0].tok.StartCol, EndCol: headers[0].tok.EndCol},
					EndLine:  lineIdx,
					Scope:    scope,
					Parent:   parent,
					Shared:   isShared,
				}
				currentObjIndent = indent
			}

		case "!":
			if len(tokens) >= 2 {
				cmdParts := make([]string, 0, len(tokens)-1)
				for _, t := range tokens[1:] {
					cmdParts = append(cmdParts, t.Value)
				}
				cmdName := strings.Join(cmdParts, " ")
				sym := SymbolDef{
					Name:     "! " + cmdName,
					Kind:     SymbolCommand,
					Detail:   "Command",
					Location: Location{File: filePath, Line: lineIdx, StartCol: tokens[0].StartCol, EndCol: tokens[len(tokens)-1].EndCol},
					EndLine:  lineIdx,
					Scope:    scope,
				}
				if currentObj != nil && indent > currentObjIndent {
					currentObj.Children = append(currentObj.Children, sym)
					currentObj.EndLine = lineIdx
				} else {
					symbols = append(symbols, sym)
				}
			}

		case "^":
			if len(tokens) >= 2 {
				tokVals := make([]string, len(tokens))
				for ti, tok := range tokens {
					tokVals[ti] = tok.Value
				}
				wName, params, variadic, _, _ := ir.ParseWordHeader(tokVals)
				if wName == "" {
					wName = tokens[1].Value
				}
				detail := "Custom Word"
				if len(params) > 0 || variadic {
					detail = "Custom Word (" + formatWordParamsSig(wName, params, variadic) + ")"
				}
				sym := SymbolDef{
					Name:     "^ " + wName,
					Kind:     SymbolWord,
					Detail:   detail,
					Location: Location{File: filePath, Line: lineIdx, StartCol: tokens[0].StartCol, EndCol: tokens[len(tokens)-1].EndCol},
					EndLine:  lineIdx,
					Scope:    scope,
					Params:   params,
					Variadic: variadic,
				}
				if currentObj != nil && indent > currentObjIndent {
					currentObj.Children = append(currentObj.Children, sym)
					currentObj.EndLine = lineIdx
				} else {
					symbols = append(symbols, sym)
				}
			}

		case ">":
			promptText := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			if promptText == "" {
				promptText = "Choice"
			}
			sym := SymbolDef{
				Name:     "> " + promptText,
				Kind:     SymbolChoice,
				Detail:   "Choice Prompt",
				Location: Location{File: filePath, Line: lineIdx, StartCol: tokens[0].StartCol, EndCol: len(line)},
				EndLine:  lineIdx,
				Scope:    scope,
			}
			if currentObj != nil && indent > currentObjIndent {
				currentObj.Children = append(currentObj.Children, sym)
				currentObj.EndLine = lineIdx
			} else {
				symbols = append(symbols, sym)
			}

		case "$", "$*":
			if len(tokens) >= 2 {
				varName := tokens[1].Value
				valPreview := ""
				if len(tokens) >= 3 {
					valPreview = tokens[2].Value
				}
				isShared := prefix == "$*" || (currentObj != nil && indent > currentObjIndent && currentObj.Shared)
				detail := valPreview
				if isShared {
					if detail != "" {
						detail += " (shared)"
					} else {
						detail = "(shared)"
					}
				}
				sym := SymbolDef{
					Name:     "$" + varName,
					Kind:     SymbolVariable,
					Detail:   detail,
					Location: Location{File: filePath, Line: lineIdx, StartCol: tokens[1].StartCol, EndCol: tokens[1].EndCol},
					EndLine:  lineIdx,
					Scope:    scope,
					Shared:   isShared,
				}
				if currentObj != nil && indent > currentObjIndent {
					currentObj.Children = append(currentObj.Children, sym)
					currentObj.EndLine = lineIdx
				} else {
					symbols = append(symbols, sym)
				}
			}
		}
	}

	if currentObj != nil {
		currentObj.EndLine = len(lines) - 1
		symbols = append(symbols, *currentObj)
	}

	return symbols
}

func (idx *Index) indexFileSymbols(filePath, content, scope string) {
	lines := strings.Split(content, "\n")
	currentObjName := ""
	currentObjIndent := -1
	currentObjShared := false
	for lineIdx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}
		indent := countLeadingWhitespace(line)
		tokens := TokenizeLine(line)
		if len(tokens) == 0 {
			continue
		}
		if currentObjName != "" && indent <= currentObjIndent && tokens[0].Value != "@" && tokens[0].Value != "@*" {
			currentObjName = ""
			currentObjIndent = -1
			currentObjShared = false
		}

		prefix := tokens[0].Value
		if strings.HasPrefix(prefix, "^") {
			tokVals := make([]string, len(tokens))
			for ti, tok := range tokens {
				tokVals[ti] = tok.Value
			}
			wordName, params, variadic, _, _ := ir.ParseWordHeader(tokVals)
			tokStart := tokens[0].StartCol
			tokEnd := tokens[0].EndCol
			if prefix == "^" && len(tokens) >= 2 {
				tokStart = tokens[1].StartCol
				tokEnd = tokens[1].EndCol
			}
			if wordName != "" {
				norm := NormalizeKey(wordName)
				wordScope := scope
				isGlobalCallback := scope == "global" && currentObjName == "" && ir.ValidCallbackNames[norm]
				isRoomLifecycle := scope != "global" && currentObjName == "" && (norm == "_enter" || norm == "_exit")
				sig := formatWordParamsSig(wordName, params, variadic)
				detail := "Custom Word (" + sig + " — " + filepath.Base(filePath) + ")"
				if isGlobalCallback {
					detail = "Callback (" + filepath.Base(filePath) + ")"
				} else if currentObjName != "" && indent > currentObjIndent {
					if scope != "global" {
						wordScope = scope + "@" + NormalizeKey(currentObjName)
					} else {
						wordScope = "@" + NormalizeKey(currentObjName)
					}
					detail = "Object Word (" + wordScope + "^" + wordName + ")"
					if len(params) > 0 || variadic {
						detail += " `" + sig + "`"
					}
				} else if scope != "global" {
					detail = "Room Word (#" + scope + "^" + wordName + ")"
					if len(params) > 0 || variadic {
						detail += " `" + sig + "`"
					}
				}
				sym := SymbolDef{
					Name:          wordName,
					Kind:          SymbolWord,
					Detail:        detail,
					Documentation: extractSectionPreview(lines, lineIdx),
					Location:      Location{File: filePath, Line: lineIdx, StartCol: tokStart, EndCol: tokEnd},
					Scope:         wordScope,
					Params:        params,
					Variadic:      variadic,
				}
				if isGlobalCallback {
					idx.Callbacks[norm] = sym
				} else if !isRoomLifecycle {
					if wordScope == "global" {
						idx.Words[norm] = sym
					}
					idx.ScopedWords[norm] = append(idx.ScopedWords[norm], sym)
				}
			}
			continue
		}
		switch prefix {
		case "@", "@*":
			if len(tokens) >= 2 {
				isShared := prefix == "@*"
				objName, joinedName, parent := parseObjectHeaderNames(tokens)
				if currentObjName == "" || indent != currentObjIndent {
					currentObjName = objName
					currentObjIndent = indent
					currentObjShared = isShared
				} else if isShared {
					currentObjShared = true
				}
				norm := NormalizeKey(objName)
				detail := "Object (@" + objName + ")"
				if isShared {
					detail = "Shared Object (@*" + objName + ")"
				}
				if scope != "global" {
					if isShared {
						detail = "Shared Room Object (" + scope + "@*" + objName + ")"
					} else {
						detail = "Room Object (" + scope + "@" + objName + ")"
					}
				}
				if parent != "" {
					detail += " < " + parent
				}
				sym := SymbolDef{
					Name:          objName,
					Kind:          SymbolObject,
					Detail:        detail,
					Documentation: extractSectionPreview(lines, lineIdx),
					Location:      Location{File: filePath, Line: lineIdx, StartCol: tokens[1].StartCol, EndCol: tokens[1].EndCol},
					Scope:         scope,
					Parent:        parent,
					Shared:        isShared,
				}
				idx.Objects[norm] = append(idx.Objects[norm], sym)
				if joinedNorm := NormalizeKey(joinedName); joinedNorm != "" && joinedNorm != norm {
					idx.Objects[joinedNorm] = append(idx.Objects[joinedNorm], sym)
				}
			}

		case "!":
			if len(tokens) >= 2 {
				cmdParts := make([]string, 0, len(tokens)-1)
				for _, t := range tokens[1:] {
					cmdParts = append(cmdParts, t.Value)
				}
				cmdScope := scope
				if currentObjName != "" && indent > currentObjIndent {
					if scope != "global" {
						cmdScope = scope + "@" + NormalizeKey(currentObjName)
					} else {
						cmdScope = "@" + NormalizeKey(currentObjName)
					}
				}
				idx.Commands = append(idx.Commands, SymbolDef{
					Name:          strings.Join(cmdParts, " "),
					Kind:          SymbolCommand,
					Detail:        "Command (" + cmdScope + ")",
					Documentation: extractSectionPreview(lines, lineIdx),
					Location:      Location{File: filePath, Line: lineIdx, StartCol: tokens[0].StartCol, EndCol: tokens[len(tokens)-1].EndCol},
					Scope:         cmdScope,
				})
			}
			// Index command parameter placeholder variables like ! buy <number$amount:1..10> or <word&item>
			for _, tok := range tokens[1:] {
				for _, part := range commandTokenParts(tok) {
					if spec, ok := ir.ParsePlaceholderSpec(part.Value); ok {
						norm := NormalizeKey(spec.VarName)
						prefix := "$"
						if spec.IsTemp {
							prefix = "&"
						}
						idx.Variables[norm] = append(idx.Variables[norm], SymbolDef{
							Name:          spec.VarName,
							Kind:          SymbolVariable,
							Detail:        "Command Parameter (" + prefix + spec.VarName + ")",
							Documentation: "Bound by command parameter `" + part.Value + "` in `" + filepath.Base(filePath) + "`",
							Location:      Location{File: filePath, Line: lineIdx, StartCol: part.StartCol, EndCol: part.EndCol},
							Scope:         scope,
						})
					}
				}
			}

		case ">":
			// Index variables bound by typed input prompts like > <text$name> or > <number&n:10..20>
			if len(tokens) >= 2 {
				if spec, ok := ir.ParsePlaceholderSpec(tokens[1].Value); ok {
					norm := NormalizeKey(spec.VarName)
					idx.Variables[norm] = append(idx.Variables[norm], SymbolDef{
						Name:          spec.VarName,
						Kind:          SymbolVariable,
						Detail:        "Input Variable (" + spec.VarRef + ")",
						Documentation: "Bound by input prompt `" + tokens[1].Value + "` in `" + filepath.Base(filePath) + "`",
						Location:      Location{File: filePath, Line: lineIdx, StartCol: tokens[1].StartCol, EndCol: tokens[1].EndCol},
						Scope:         scope,
					})
				}
			}

		case "$", "$*":
			if len(tokens) >= 2 {
				varName := strings.TrimPrefix(tokens[1].Value, "$")
				valStr := ""
				if len(tokens) >= 3 {
					valStr = tokens[2].Value
				}
				isShared := prefix == "$*" || (currentObjName != "" && indent > currentObjIndent && currentObjShared)
				detail := "Variable ($" + varName + ")"
				if isShared {
					detail = "Shared Variable ($*" + varName + ")"
				}
				varScope := scope
				if currentObjName != "" && indent > currentObjIndent {
					if scope != "global" {
						varScope = scope + "@" + NormalizeKey(currentObjName)
					} else {
						varScope = "@" + NormalizeKey(currentObjName)
					}
				}
				norm := NormalizeKey(varName)
				if norm == "_location" && varScope == "@_player" && valStr != "" {
					cleanStart := strings.Trim(valStr, "\"")
					if strings.HasPrefix(cleanStart, "#") && !strings.EqualFold(cleanStart, "#_hidden") {
						cleanStart = strings.TrimPrefix(cleanStart, "#")
						if cleanStart != "" {
							idx.StartRoom = cleanStart
							idx.hasExplicitStartRoom = true
						}
					}
				}
				idx.Variables[norm] = append(idx.Variables[norm], SymbolDef{
					Name:          varName,
					Kind:          SymbolVariable,
					Detail:        detail,
					Documentation: "Initial value: `" + valStr + "` (" + varScope + ")",
					Location:      Location{File: filePath, Line: lineIdx, StartCol: tokens[1].StartCol, EndCol: tokens[1].EndCol},
					Scope:         varScope,
					Shared:        isShared,
				})
			}

		case ":", ";":
			// Scan for `: set &temp val` (temp vars may be created via `set`; persistent `$` vars must be declared with `$`)
			for i := 1; i < len(tokens); i++ {
				if tokens[i].Value == "set" && i+1 < len(tokens) {
					target := tokens[i+1]
					if !isTempVarRef(target.Value) {
						continue
					}
					clean := cleanVarToken(target.Value)
					if clean != "" {
						norm := NormalizeKey(clean)
						idx.Variables[norm] = append(idx.Variables[norm], SymbolDef{
							Name:          clean,
							Kind:          SymbolVariable,
							Detail:        "Temp Variable (" + target.Value + ")",
							Documentation: "Assigned via `set` in `" + filepath.Base(filePath) + "`",
							Location:      Location{File: filePath, Line: lineIdx, StartCol: target.StartCol, EndCol: target.EndCol},
							Scope:         scope,
						})
					}
				}
			}

		default:
			if strings.HasPrefix(prefix, "%") && len(prefix) > 1 {
				loopVar := prefix[1:]
				norm := NormalizeKey(loopVar)
				idx.Variables[norm] = append(idx.Variables[norm], SymbolDef{
					Name:          loopVar,
					Kind:          SymbolVariable,
					Detail:        "Iterator Variable ($" + loopVar + ")",
					Documentation: "Iterator loop variable in `" + filepath.Base(filePath) + "`",
					Location:      Location{File: filePath, Line: lineIdx, StartCol: tokens[0].StartCol, EndCol: tokens[0].EndCol},
					Scope:         scope,
				})
			}
		}
	}
}

func parseObjectHeader(tokens []Token) (name string, parent string) {
	name, _, parent = parseObjectHeaderNames(tokens)
	return name, parent
}

func parseObjectHeaderNames(tokens []Token) (name string, joined string, parent string) {
	if len(tokens) < 2 {
		return "", "", ""
	}
	var mand []string
	inMand := true
	for i := 1; i < len(tokens); i++ {
		val := tokens[i].Value
		if val == "<" {
			inMand = false
			if i+1 < len(tokens) {
				parent = tokens[i+1].Value
			}
			break
		}
		if inMand {
			if val == "," {
				inMand = false
				continue
			}
			if strings.HasSuffix(val, ",") {
				w := strings.TrimSuffix(val, ",")
				if w != "" {
					mand = append(mand, w)
				}
				inMand = false
				continue
			}
			mand = append(mand, val)
		}
	}
	if len(mand) > 0 {
		name = mand[0]
		joined = strings.Join(mand, "_")
	}
	return name, joined, parent
}

func cleanVarToken(raw string) string {
	raw = strings.TrimPrefix(raw, "..")
	if strings.HasPrefix(raw, "$$") {
		return raw[2:]
	}
	if strings.HasPrefix(raw, "$") || strings.HasPrefix(raw, "&") {
		return raw[1:]
	}
	if idx := strings.LastIndex(raw, "$"); idx != -1 && idx+1 < len(raw) {
		return raw[idx+1:]
	}
	return ""
}

func extractPreviewText(content string) string {
	lines := strings.Split(content, "\n")
	var out []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "'") || strings.HasPrefix(t, "\\") {
			continue
		}
		first := t[0]
		if first == '@' || first == '!' || first == ':' || first == ';' || first == '?' || first == '~' || first == '%' || first == '$' {
			continue
		}
		out = append(out, t)
		if len(out) >= 3 {
			break
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n")
}

func extractSectionPreview(lines []string, startIdx int) string {
	if startIdx < 0 || startIdx >= len(lines) {
		return ""
	}
	baseIndent := countLeadingWhitespace(lines[startIdx])
	var out []string
	for i := startIdx + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		indent := countLeadingWhitespace(lines[i])
		if indent <= baseIndent && !strings.HasPrefix(t, "@") {
			break
		}
		if indent == baseIndent && strings.HasPrefix(t, "@") {
			continue
		}
		first := t[0]
		if first == '!' || first == ':' || first == ';' || first == '?' || first == '~' || first == '%' || first == '$' {
			continue
		}
		out = append(out, t)
		if len(out) >= 3 {
			break
		}
	}
	return strings.Join(out, "\n")
}

func countLeadingWhitespace(s string) int {
	count := 0
	for _, r := range s {
		if r == ' ' || r == '\t' {
			count++
		} else {
			break
		}
	}
	return count
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
