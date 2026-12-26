package ir

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/davidseegert/if-lang/pkg/diag"
	"github.com/davidseegert/if-lang/pkg/lex"
	"github.com/davidseegert/if-lang/pkg/tagreg"
)

var (
	backslashOnlyRegex = regexp.MustCompile(`^(?:\\n)+$`)
)

// scanTokenSpans splits a line into tokens while keeping quoted strings and
// <#...#> protocol spans intact even when embedded directly in prose (e.g.
// "Hello<#red#>world<#/red#>"). Offsets are byte positions in s.
func scanTokenSpans(s string) [][2]int {
	spans := lex.Scan(s, lex.Options{})
	out := make([][2]int, len(spans))
	for i, sp := range spans {
		out[i] = [2]int{sp.Start, sp.End}
	}
	return out
}

// normalizeScriptTokens splits '(' and ')' out of script-expression tokens
// into standalone delimiter tokens, leaving quotes/tags/words untouched.
func normalizeScriptTokens(tokens []string) []string {
	if tokens == nil {
		return nil
	}
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if !strings.ContainsAny(tok, "()") {
			out = append(out, tok)
			continue
		}
		spans := lex.Scan(tok, lex.Options{SplitParens: true})
		for _, sp := range spans {
			out = append(out, tok[sp.Start:sp.End])
		}
	}
	return out
}

// NormalizeNFC folds common macOS NFD combining sequences (e.g. a + U+0308)
// into precomposed NFC characters so filenames and identifiers match consistently.
func NormalizeNFC(s string) string {
	if !strings.ContainsRune(s, '\u0308') &&
		!strings.ContainsRune(s, '\u0301') &&
		!strings.ContainsRune(s, '\u0300') &&
		!strings.ContainsRune(s, '\u0302') {
		return s
	}
	replacer := strings.NewReplacer(
		"a\u0308", "ä",
		"o\u0308", "ö",
		"u\u0308", "ü",
		"A\u0308", "Ä",
		"O\u0308", "Ö",
		"U\u0308", "Ü",
		"e\u0301", "é",
		"E\u0301", "É",
		"a\u0301", "á",
		"A\u0301", "Á",
		"e\u0300", "è",
		"E\u0300", "È",
		"a\u0300", "à",
		"A\u0300", "À",
		"u\u0302", "û",
		"o\u0302", "ô",
		"e\u0302", "ê",
		"a\u0302", "â",
	)
	return replacer.Replace(s)
}

func leadingWhitespaceCount(s string) int {
	count := 0
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			count++
		} else {
			break
		}
	}
	return count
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

// SplitQuotedString splits a .if line into tokens while respecting quoted strings,
// <#...#> protocol spans, and trailing ' comments.
func SplitQuotedString(s string) []string {
	matches := scanTokenSpans(s)
	tokens := make([]string, 0, len(matches))
	for _, m := range matches {
		val := s[m[0]:m[1]]
		if val == "'" {
			break
		}
		tokens = append(tokens, val)
	}
	return tokens
}

// splitScriptTokens splits a script/condition line in a single pass with '('
// and ')' as standalone delimiters so quoted strings right after '(' remain intact.
func splitScriptTokens(s string) []string {
	return lex.Split(s, lex.Options{StopAtComment: true, SplitParens: true})
}

// FilterProtocol removes <#...#> protocol tags from a string.
func FilterProtocol(s string) string {
	const pStart = "<#"
	const pEnd = "#>"
	if !strings.Contains(s, pStart) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for {
		idx := strings.Index(s, pStart)
		if idx == -1 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:idx])
		s = s[idx+len(pStart):]
		endIdx := strings.Index(s, pEnd)
		if endIdx == -1 {
			break
		}
		s = s[endIdx+len(pEnd):]
	}
	return strings.TrimSpace(b.String())
}

func isProtocolToken(s string) bool {
	return strings.HasPrefix(s, "<#") && strings.HasSuffix(s, "#>")
}

// IsValidIdentifier reports whether name is a valid author-declared identifier.
// Colons (':') are reserved for internal/future indexed keys and are disallowed.
func IsValidIdentifier(name string) bool {
	return isValidVariableIdentifier(name)
}

func isValidVariableIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			continue
		}
		return false
	}
	return true
}

// IsVariableRefToken reports whether val is a persistent/scoped variable reference ($var, @obj$var, #room$var).
func IsVariableRefToken(val string) bool {
	if strings.HasPrefix(val, "$") {
		return isValidVariableIdentifier(strings.TrimLeft(val, "$"))
	}
	if strings.HasPrefix(val, "@") && strings.Contains(val, "$") {
		idx := strings.LastIndex(val, "$")
		return isValidVariableIdentifier(val[idx+1:])
	}
	if strings.HasPrefix(val, "#") && strings.Contains(val, "$") {
		idx := strings.LastIndex(val, "$")
		return isValidVariableIdentifier(val[idx+1:])
	}
	return false
}

// IsTempVariableRefToken reports whether val is a temporary variable reference (&var).
func IsTempVariableRefToken(val string) bool {
	return strings.HasPrefix(val, "&") && isValidVariableIdentifier(val[1:])
}

// IsValueOrRefLiteral reports whether tok is a pushable literal or reference rather than a script word.
func IsValueOrRefLiteral(tok string) bool {
	if tok == "true" || tok == "false" || tok == "ERROR" {
		return true
	}
	if _, err := strconv.Atoi(tok); err == nil {
		return true
	}
	if _, err := strconv.ParseFloat(tok, 64); err == nil {
		return true
	}
	if _, err := strconv.Unquote(tok); err == nil {
		return true
	}
	if IsVariableRefToken(tok) || IsTempVariableRefToken(tok) || IsWordRefToken(tok) {
		return true
	}
	if strings.HasPrefix(tok, "@") && !strings.Contains(tok, "$") && !strings.Contains(tok, "^") {
		return true
	}
	if strings.HasPrefix(tok, "#") && !strings.Contains(tok, "$") && !strings.Contains(tok, "!") && !strings.Contains(tok, "^") {
		return true
	}
	return false
}

func cleanConfigVal(val string) string {
	if unquoted, err := strconv.Unquote(val); err == nil {
		return unquoted
	}
	return val
}

func readNormalizedFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	return NormalizeNFC(s), nil
}

// LoadOptions configures how LoadProjectWithOptions parses a .if project.
type LoadOptions struct {
	KeepProtocol bool
}

// ResolveStartRoom returns the canonical starting room name (without '#')
// derived from @_player's declared `$ _location`, defaulting to "_login"
// (in MUD mode when rooms/_login.if exists) or "_main".
func (p *GameProject) ResolveStartRoom(mudMode bool) string {
	if p != nil {
		if pl, ok := p.GlobalObjects["_player"]; ok && pl != nil {
			if raw, ok := pl.Variables["_location"]; ok {
				raw = strings.TrimSpace(cleanConfigVal(raw))
				if strings.HasPrefix(raw, "#") && !strings.Contains(raw, "@") {
					name := NormalizeNFC(strings.TrimPrefix(raw, "#"))
					if name != "" && !strings.EqualFold(name, "_hidden") {
						return name
					}
				}
			}
		}
		if mudMode {
			if _, ok := p.Rooms["_login"]; ok {
				return "_login"
			}
		}
	}
	return "_main"
}

// LoadProject loads and parses an entire .if game directory.
func LoadProject(gameDir string) (*GameProject, error) {
	return LoadProjectWithOptions(gameDir, LoadOptions{})
}

// LoadProjectWithOptions loads and parses an entire .if game directory with options.
func LoadProjectWithOptions(gameDir string, opts LoadOptions) (*GameProject, error) {
	info, err := os.Stat(gameDir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("game directory %q does not exist or is not a directory", gameDir)
	}

	proj := &GameProject{
		GameDir:            gameDir,
		Config:             make(map[string]string),
		GlobalVars:         make(map[string]string),
		SharedGlobalVars:   make(map[string]bool),
		Aliases:            make(map[string]string),
		IgnoreSet:          make(map[string]bool),
		Rooms:              make(map[string]*RoomDef),
		GlobalObjects:      make(map[string]*ObjectDef),
		MessageHandlers:    make(map[string][]Node),
		CustomWords:        make(map[string][]Node),
		CustomWordParams:   make(map[string][]WordParam),
		CustomWordVariadic: make(map[string]bool),
		Callbacks:          make(map[string][]Node),
		Language:           "EN",
	}

	// 1. Config: config.if and config/*.if
	loadConfigFile := func(path string) {
		content, err := readNormalizedFile(path)
		if err != nil {
			return
		}
		for _, line := range strings.Split(content, "\n") {
			tokens := SplitQuotedString(line)
			if len(tokens) < 3 || tokens[0] != "$" {
				continue
			}
			key := strings.TrimPrefix(tokens[1], "$")
			val := cleanConfigVal(strings.Join(tokens[2:], " "))
			proj.Config[key] = val
		}
	}
	loadConfigFile(filepath.Join(gameDir, "config.if"))
	if entries, err := os.ReadDir(filepath.Join(gameDir, "config")); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".if") {
				loadConfigFile(filepath.Join(gameDir, "config", e.Name()))
			}
		}
	}
	if lang, ok := proj.Config["_language"]; ok && lang != "" {
		proj.Language = strings.ToUpper(strings.TrimSpace(lang))
	}
	// Resolve the project identity once so every target (Go engine, C, JS,
	// Z-code, Glulx) sees the same effective $ _id: configured value or a
	// stable short-hash fallback.
	proj.Config["_id"] = EffectiveGameID(proj)

	// 2. Global variables: variables.if
	if content, err := readNormalizedFile(filepath.Join(gameDir, "variables.if")); err == nil {
		for _, line := range strings.Split(content, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "'") {
				continue
			}
			tokens := SplitQuotedString(line)
			if len(tokens) >= 3 && (tokens[0] == "$" || tokens[0] == "$*") {
				key := strings.TrimPrefix(tokens[1], "$")
				proj.GlobalVars[key] = tokens[2]
				if tokens[0] == "$*" {
					proj.SharedGlobalVars[key] = true
				}
			}
		}
	}

	// 3. Aliases: aliases.if and aliases/*.if
	processAliases := func(content string) {
		groups := strings.Split(content, "\n\n")
		for _, group := range groups {
			var lines [][]string
			for _, line := range strings.Split(group, "\n") {
				t := strings.ToLower(strings.TrimSpace(line))
				if t != "" && !strings.HasPrefix(t, "'") {
					fields := strings.Fields(t)
					if len(fields) > 0 {
						lines = append(lines, fields)
					}
				}
			}
			if len(lines) == 0 {
				continue
			}
			canonicalFields := lines[0]
			var singleList []string
			if len(canonicalFields) == 1 {
				singleList = append(singleList, canonicalFields[0])
			}
			for _, fields := range lines[1:] {
				if len(fields) == 3 && fields[1] == "_" {
					proj.SplitAliases = append(proj.SplitAliases, SplitAlias{
						First:     fields[0],
						Last:      fields[2],
						Canonical: append([]string(nil), canonicalFields...),
					})
					continue
				}
				hasSeparator := false
				for _, f := range fields {
					if f == "_" {
						hasSeparator = true
						break
					}
				}
				if len(fields) >= 2 && !hasSeparator || len(canonicalFields) >= 2 && !hasSeparator {
					proj.PhraseAliases = append(proj.PhraseAliases, PhraseAlias{
						Pattern:   append([]string(nil), fields...),
						Canonical: append([]string(nil), canonicalFields...),
					})
					continue
				}
				if len(fields) == 1 && len(canonicalFields) == 1 {
					singleList = append(singleList, fields[0])
				}
			}
			if len(singleList) > 0 {
				canonical := singleList[0]
				proj.AliasGroups = append(proj.AliasGroups, singleList)
				for _, a := range singleList {
					proj.Aliases[a] = canonical
				}
			}
		}
	}
	if content, err := readNormalizedFile(filepath.Join(gameDir, "aliases.if")); err == nil {
		processAliases(content)
	}
	if entries, err := os.ReadDir(filepath.Join(gameDir, "aliases")); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".if") {
				if content, err := readNormalizedFile(filepath.Join(gameDir, "aliases", e.Name())); err == nil {
					processAliases(content)
				}
			}
		}
	}
	sort.SliceStable(proj.PhraseAliases, func(i, j int) bool {
		return len(proj.PhraseAliases[i].Pattern) > len(proj.PhraseAliases[j].Pattern)
	})

	// 3.5 Ignore words: ignore.if and ignore/*.if
	processIgnore := func(content string) {
		proj.HasIgnore = true
		for _, line := range strings.Split(content, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "'") {
				continue
			}
			for _, w := range strings.Fields(strings.ToLower(trimmed)) {
				proj.IgnoreSet[w] = true
			}
		}
	}
	if content, err := readNormalizedFile(filepath.Join(gameDir, "ignore.if")); err == nil {
		processIgnore(content)
	}
	if entries, err := os.ReadDir(filepath.Join(gameDir, "ignore")); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".if") {
				if content, err := readNormalizedFile(filepath.Join(gameDir, "ignore", e.Name())); err == nil {
					processIgnore(content)
				}
			}
		}
	}
	if len(proj.IgnoreSet) > 0 {
		proj.IgnoreWords = make([]string, 0, len(proj.IgnoreSet))
		for w := range proj.IgnoreSet {
			proj.IgnoreWords = append(proj.IgnoreWords, w)
		}
		sort.Strings(proj.IgnoreWords)
	}

	// 4. Rooms: rooms/**/*.if
	roomsDir := filepath.Join(gameDir, "rooms")
	if st, err := os.Stat(roomsDir); err == nil && st.IsDir() {
		var roomFiles []string
		err := filepath.WalkDir(roomsDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".if") {
				roomFiles = append(roomFiles, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		sort.Strings(roomFiles)
		for _, path := range roomFiles {
			rel, err := filepath.Rel(roomsDir, path)
			if err != nil {
				continue
			}
			roomName := NormalizeNFC(filepath.ToSlash(strings.TrimSuffix(rel, ".if")))
			content, err := readNormalizedFile(path)
			if err != nil {
				return nil, err
			}
			rdef, err := parseRoomContent(roomName, content, opts.KeepProtocol)
			if err != nil {
				return nil, err
			}
			proj.Rooms[roomName] = rdef
			proj.RoomOrder = append(proj.RoomOrder, roomName)
		}
	}
	if _, ok := proj.Rooms["_main"]; !ok {
		rdef, err := parseRoomContent("_main", "", opts.KeepProtocol)
		if err != nil {
			return nil, err
		}
		proj.Rooms["_main"] = rdef
		proj.RoomOrder = append([]string{"_main"}, proj.RoomOrder...)
	}

	// 5. Global Objects: objects.if and objects/*.if
	loadObjectsFile := func(path string, fallbackName string) error {
		content, err := readNormalizedFile(path)
		if err != nil {
			return nil
		}
		relSource := path
		if r, err := filepath.Rel(gameDir, path); err == nil && !strings.HasPrefix(r, "..") {
			relSource = filepath.ToSlash(r)
		}
		p := newFileParser(content, relSource, opts.KeepProtocol)
		body, vars, sharedVars, tempVars, cmds, objs, words := p.parseSection(0, true, true, true, nil)
		if p.err != nil {
			return p.err
		}
		for i := range objs {
			obj := objs[i]
			obj.IsGlobal = true
			if err := validateObjectWords(&obj, "object @"+obj.Name); err != nil {
				return err
			}
			key := strings.ToLower(obj.Name)
			if _, exists := proj.GlobalObjects[key]; !exists {
				proj.GlobalObjOrder = append(proj.GlobalObjOrder, key)
			}
			proj.GlobalObjects[key] = &obj
		}
		if len(objs) == 0 && fallbackName != "" {
			wMap, wParams, wVariadic, wOrder, err := collectWordMap(words, "object @"+fallbackName)
			if err != nil {
				return err
			}
			obj := ObjectDef{
				Name:            fallbackName,
				Names:           parseObjectWords(fallbackName),
				Body:            body,
				Variables:       vars,
				SharedVariables: sharedVars,
				TempVariables:   tempVars,
				Commands:        cmds,
				Words:           wMap,
				WordParams:      wParams,
				WordVariadic:    wVariadic,
				WordOrder:       wOrder,
				IsGlobal:        true,
			}
			key := strings.ToLower(fallbackName)
			if _, exists := proj.GlobalObjects[key]; !exists {
				proj.GlobalObjOrder = append(proj.GlobalObjOrder, key)
			}
			proj.GlobalObjects[key] = &obj
		}
		return nil
	}
	if err := loadObjectsFile(filepath.Join(gameDir, "objects.if"), ""); err != nil {
		return nil, err
	}
	if entries, err := os.ReadDir(filepath.Join(gameDir, "objects")); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".if") {
				fallback := NormalizeNFC(strings.TrimSuffix(e.Name(), ".if"))
				if err := loadObjectsFile(filepath.Join(gameDir, "objects", e.Name()), fallback); err != nil {
					return nil, err
				}
			}
		}
	}
	if _, ok := proj.GlobalObjects["_player"]; !ok {
		proj.GlobalObjects["_player"] = &ObjectDef{
			Name:      "_player",
			Names:     parseObjectWords("_player"),
			Variables: map[string]string{},
			IsGlobal:  true,
		}
		proj.GlobalObjOrder = append([]string{"_player"}, proj.GlobalObjOrder...)
	}
	applyImplicitObjectParent(proj)

	// 6. Global Commands: commands.if first, then commands/*.if sorted by descending specificity
	collectGlobalCmds := func(cmds []CommandDef) {
		for _, c := range cmds {
			if len(c.Names) > 0 && strings.HasPrefix(c.Names[0], "_") {
				continue
			}
			proj.GlobalCommands = append(proj.GlobalCommands, c)
		}
	}
	if content, err := readNormalizedFile(filepath.Join(gameDir, "commands.if")); err == nil {
		p := newFileParser(content, "commands.if", opts.KeepProtocol)
		_, _, _, _, cmds, _, _ := p.parseSection(0, false, true, false, nil)
		if p.err != nil {
			return nil, p.err
		}
		collectGlobalCmds(cmds)
	}
	if entries, err := os.ReadDir(filepath.Join(gameDir, "commands")); err == nil {
		var cmdFiles []string
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".if") {
				cmdFiles = append(cmdFiles, e.Name())
			}
		}
		sort.Slice(cmdFiles, func(i, j int) bool {
			si := strings.TrimSuffix(cmdFiles[i], ".if")
			sj := strings.TrimSuffix(cmdFiles[j], ".if")
			wi := len(strings.Fields(strings.ReplaceAll(si, "_", " ")))
			wj := len(strings.Fields(strings.ReplaceAll(sj, "_", " ")))
			if wi != wj {
				return wi > wj
			}
			if len(si) != len(sj) {
				return len(si) > len(sj)
			}
			return si < sj
		})
		for _, name := range cmdFiles {
			if content, err := readNormalizedFile(filepath.Join(gameDir, "commands", name)); err == nil {
				p := newFileParser(content, "commands/"+name, opts.KeepProtocol)
				_, _, _, _, cmds, _, _ := p.parseSection(0, false, true, false, nil)
				if p.err != nil {
					return nil, p.err
				}
				collectGlobalCmds(cmds)
			}
		}
	}

	// 7. Custom Words & Lifecycle Callbacks: words.if and words/*.if (requiring ^ name headers).
	// Recognized lifecycle hooks (^ _load, ^ _before_input, etc.) are routed to proj.Callbacks
	// and excluded from CustomWords so they cannot be called directly from scripts.
	seenGlobalWords := make(map[string]bool)
	loadWordsFile := func(fullPath, relSource string) error {
		content, err := readNormalizedFile(fullPath)
		if err != nil {
			return nil
		}
		p := newFileParser(content, relSource, opts.KeepProtocol)
		_, _, _, _, _, _, words := p.parseSection(0, false, false, true, nil)
		if p.err != nil {
			return p.err
		}
		for _, wd := range words {
			low := strings.ToLower(wd.Name)
			if ValidCallbackNames[low] {
				if _, exists := proj.Callbacks[low]; exists {
					return fmt.Errorf("duplicate callback '^ %s' in %s", wd.Name, relSource)
				}
				proj.Callbacks[low] = wd.Body
				continue
			}
			if err := validateWordName(wd.Name, relSource, seenGlobalWords); err != nil {
				return err
			}
			proj.CustomWords[low] = wd.Body
			if len(wd.Params) > 0 {
				proj.CustomWordParams[low] = wd.Params
			}
			if wd.Variadic {
				proj.CustomWordVariadic[low] = true
			}
			proj.CustomWordOrder = append(proj.CustomWordOrder, low)
		}
		return nil
	}
	if err := loadWordsFile(filepath.Join(gameDir, "words.if"), "words.if"); err != nil {
		return nil, err
	}
	if entries, err := os.ReadDir(filepath.Join(gameDir, "words")); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".if") {
				if err := loadWordsFile(filepath.Join(gameDir, "words", e.Name()), "words/"+e.Name()); err != nil {
					return nil, err
				}
			}
		}
	}

	// 8. Object alias registry: stacked-@ alternative primaries -> canonical primary.
	proj.ObjectAliases = make(map[string]string)
	registerAliases := func(obj *ObjectDef) {
		if obj == nil {
			return
		}
		canon := strings.ToLower(obj.Name)
		for i, ap := range obj.AltPrimaries {
			if i == obj.CanonAlt || ap == "" {
				continue
			}
			key := strings.ToLower(ap)
			if _, exists := proj.ObjectAliases[key]; !exists {
				proj.ObjectAliases[key] = canon
			}
		}
	}
	for _, obj := range proj.GlobalObjects {
		registerAliases(obj)
	}
	for _, r := range proj.Rooms {
		for i := range r.Objects {
			registerAliases(&r.Objects[i])
		}
	}

	// 10. Command object references: expand @obj / #room@obj pattern tokens
	// into the referenced object's stacked-@ names.
	expandCommandRefs(proj)

	// 11. Object command words (for near-miss parser diagnostics).
	objCmdSet := make(map[string]bool)
	collectObjCmdWords := func(cmds []CommandDef) {
		for _, c := range cmds {
			for _, hdr := range c.Aliases {
				if len(hdr) == 0 {
					continue
				}
				w := strings.ToLower(hdr[0])
				if w == "" || strings.HasPrefix(w, "_") || strings.HasPrefix(w, "<") || strings.HasPrefix(w, "@") || strings.HasPrefix(w, "#") {
					continue
				}
				if canon, ok := proj.Aliases[w]; ok {
					w = canon
				}
				objCmdSet[w] = true
			}
		}
	}
	for _, obj := range proj.GlobalObjects {
		collectObjCmdWords(obj.Commands)
	}
	for _, r := range proj.Rooms {
		for i := range r.Objects {
			collectObjCmdWords(r.Objects[i].Commands)
		}
	}
	if len(objCmdSet) > 0 {
		proj.ObjectCommandWords = make([]string, 0, len(objCmdSet))
		for w := range objCmdSet {
			proj.ObjectCommandWords = append(proj.ObjectCommandWords, w)
		}
		sort.Strings(proj.ObjectCommandWords)
	}

	// 12. Executable _message_* config handlers (inline .if text or ~word reference).
	wordReg := BuildWordRegistry(proj)
	for k, v := range proj.Config {
		if !strings.HasPrefix(k, "_message_") {
			continue
		}
		if strings.TrimSpace(v) == "" {
			continue
		}
		if pt, isHook := ParseWordRefTarget(strings.TrimSpace(v)); isHook {
			if did := wordReg.ResolveTarget("", "", pt); did > 0 {
				bodyID := wordReg.Dispatches[did-1].BodyID
				if body := wordReg.Bodies[bodyID-1].Body; len(body) > 0 {
					proj.MessageHandlers[k] = body
				}
			}
			continue
		}
		if k == "_message_mud_disabled" {
			// Legacy Go-engine configs used a %s placeholder for the command
			// name; compiled targets substitute &_command instead.
			v = strings.ReplaceAll(v, "%s", "&_command")
		}
		if tn, ok := parseMessageTextNode(v, opts.KeepProtocol); ok {
			proj.MessageHandlers[k] = []Node{tn}
		}
	}

	return proj, nil
}

func filterSystemCommands(cmds []CommandDef) []CommandDef {
	out := make([]CommandDef, 0, len(cmds))
	for _, c := range cmds {
		if len(c.Names) > 0 && strings.HasPrefix(c.Names[0], "_") {
			continue
		}
		out = append(out, c)
	}
	return out
}

func collectWordMap(words []WordDef, scopeDesc string) (map[string][]Node, map[string][]WordParam, map[string]bool, []string, error) {
	if len(words) == 0 {
		return nil, nil, nil, nil, nil
	}
	wMap := make(map[string][]Node, len(words))
	wParams := make(map[string][]WordParam, len(words))
	wVariadic := make(map[string]bool)
	var order []string
	seen := make(map[string]bool)
	for _, wd := range words {
		low := strings.ToLower(wd.Name)
		if err := validateWordName(wd.Name, scopeDesc, seen); err != nil {
			return nil, nil, nil, nil, err
		}
		wMap[low] = wd.Body
		if len(wd.Params) > 0 {
			wParams[low] = wd.Params
		}
		if wd.Variadic {
			wVariadic[low] = true
		}
		order = append(order, low)
	}
	return wMap, wParams, wVariadic, order, nil
}

func validateObjectWords(obj *ObjectDef, scopeDesc string) error {
	seen := make(map[string]bool)
	for _, wn := range obj.WordOrder {
		if err := validateWordName(wn, scopeDesc, seen); err != nil {
			return err
		}
	}
	return nil
}

func parseRoomContent(roomName, content string, keepProtocol bool) (*RoomDef, error) {
	p := newFileParser(content, "rooms/"+roomName+".if", keepProtocol)
	body, vars, sharedVars, tempVars, cmds, objs, words := p.parseSection(0, true, true, true, nil)
	if p.err != nil {
		return nil, p.err
	}
	var onEnter, onExit []Node
	wMap := make(map[string][]Node)
	wParams := make(map[string][]WordParam)
	wVariadic := make(map[string]bool)
	var wOrder []string
	seen := make(map[string]bool)
	for _, wd := range words {
		low := strings.ToLower(wd.Name)
		if err := validateWordName(wd.Name, "rooms/"+roomName+".if", seen); err != nil {
			return nil, err
		}
		if low == "_enter" {
			onEnter = wd.Body
			continue
		}
		if low == "_exit" {
			onExit = wd.Body
			continue
		}
		wMap[low] = wd.Body
		if len(wd.Params) > 0 {
			wParams[low] = wd.Params
		}
		if wd.Variadic {
			wVariadic[low] = true
		}
		wOrder = append(wOrder, low)
	}
	playerCmds := filterSystemCommands(cmds)
	for i := range objs {
		objs[i].RoomName = roomName
		objs[i].Commands = filterSystemCommands(objs[i].Commands)
		if err := validateObjectWords(&objs[i], "rooms/"+roomName+".if@"+objs[i].Name); err != nil {
			return nil, err
		}
	}
	return &RoomDef{
		Name:            roomName,
		Body:            body,
		OnEnter:         onEnter,
		OnExit:          onExit,
		Variables:       vars,
		SharedVariables: sharedVars,
		TempVariables:   tempVars,
		Commands:        playerCmds,
		Words:           wMap,
		WordParams:      wParams,
		WordVariadic:    wVariadic,
		WordOrder:       wOrder,
		Objects:         objs,
	}, nil
}

func parseObjectWords(input string) []string {
	if input == "" {
		return nil
	}
	return strings.Fields(strings.ReplaceAll(input, "_", " "))
}

type fileParser struct {
	lines        []string
	source       string
	keepProtocol bool
	err          error
}

// prepareScriptTokens normalizes parenthesis delimiters for a script
// expression token list and validates that they are balanced. The first
// validation error on a parser is retained and returned when parsing finishes.
func (p *fileParser) prepareScriptTokens(lineIdx int, tokens []string) []string {
	norm := normalizeScriptTokens(tokens)
	if bad := lex.ValidateParens(norm); bad != nil && p.err == nil {
		span := p.lineSpan(lineIdx)
		p.err = fmt.Errorf("%s:%d: unmatched '%s' in script expression", span.File, span.Line, bad.Token)
	}
	return norm
}

func newFileParser(content, source string, keepProtocol bool) *fileParser {
	return &fileParser{
		lines:        strings.Split(content, "\n"),
		source:       source,
		keepProtocol: keepProtocol,
	}
}

func (p *fileParser) lineSpan(lineIdx int) diag.Span {
	if lineIdx < 0 || lineIdx >= len(p.lines) {
		return diag.Span{File: p.source}
	}
	line := p.lines[lineIdx]
	indent := leadingWhitespaceCount(line)
	trimmed := strings.TrimSpace(line)
	endCol := indent + 1 + len([]rune(trimmed))
	if endCol <= indent+1 {
		endCol = indent + 2
	}
	return diag.Span{
		File:     p.source,
		Line:     lineIdx + 1,
		StartCol: indent + 1,
		EndCol:   endCol,
	}
}

func (p *fileParser) parseSection(startIdx int, parseObjects bool, parseCommands bool, parseWords bool, guards []GuardBranch) (
	nodes []Node,
	vars map[string]string,
	sharedVars map[string]bool,
	tempVars map[string]string,
	cmds []CommandDef,
	objs []ObjectDef,
	words []WordDef,
) {
	parsedNodes, _, extractedCmds, extractedObjs, extractedVars, extractedShared, extractedTemp, extractedWords := p.parseBlock(
		startIdx, 0, false, parseObjects, parseCommands, parseWords, guards,
	)
	return parsedNodes, extractedVars, extractedShared, extractedTemp, extractedCmds, extractedObjs, extractedWords
}

func (p *fileParser) collectIndentedRange(start int, parentIndent int) (int, int) {
	end := start
	for end < len(p.lines) {
		trimmed := strings.TrimSpace(p.lines[end])
		if trimmed == "" {
			end++
			continue
		}
		if leadingWhitespaceCount(p.lines[end]) <= parentIndent {
			break
		}
		end++
	}
	for end > start && strings.TrimSpace(p.lines[end-1]) == "" {
		end--
	}
	return start, end
}

func (p *fileParser) parseBlock(
	start int,
	end int,
	hasEnd bool,
	parseObjects bool,
	parseCommands bool,
	parseWords bool,
	guards []GuardBranch,
) (
	nodes []Node,
	nextIdx int,
	cmds []CommandDef,
	objs []ObjectDef,
	vars map[string]string,
	sharedVars map[string]bool,
	tempVars map[string]string,
	words []WordDef,
) {
	if !hasEnd {
		end = len(p.lines)
	}
	vars = make(map[string]string)
	sharedVars = make(map[string]bool)
	tempVars = make(map[string]string)

	i := start
	for i < end {
		line := p.lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}

		lineIndent := leadingWhitespaceCount(line)

		// Preformatted (|) line: the content after the '|' marker is
		// verbatim (leading whitespace is content, not structure).
		// Expanded to a plain text node so every backend prints it
		// identically; $variables still interpolate per token,
		// markup/glue do not apply.
		if content, isRaw := rawLineContent(line); isRaw {
			tn := parseRawTextNode(content)
			tn.Span = p.lineSpan(i)
			nodes = append(nodes, tn)
			i++
			continue
		}

		if strings.HasPrefix(trimmed, ">") {
			if spec, promptText, isTyped := ParseTypedInputLine(line); isTyped {
				var promptNode *TextNode
				if promptText != "" {
					if tn, ok := parseTextNode(promptText, p.keepProtocol); ok {
						tn.Span = p.lineSpan(i)
						promptNode = &tn
					}
				}
				nodes = append(nodes, InputNode{
					Spec:      spec,
					Prompt:    promptNode,
					RawPrompt: promptText,
					Span:      p.lineSpan(i),
				})
				i++
				continue
			}
			choiceNode, afterIdx := p.parseChoiceBlock(i, end, lineIndent, parseObjects, parseCommands, guards)
			if cn, ok := choiceNode.(ChoiceNode); ok {
				cn.Span = p.lineSpan(i)
				choiceNode = cn
			} else if tn, ok := choiceNode.(TextNode); ok {
				tn.Span = p.lineSpan(i)
				choiceNode = tn
			}
			nodes = append(nodes, choiceNode)
			i = afterIdx
			continue
		}

		mergedLine := line
		linesToSkip := 0
		if i+1 < end {
			trimmedNext := strings.TrimSpace(p.lines[i+1])
			if strings.HasPrefix(trimmedNext, "..") {
				nextWithoutDots := strings.TrimPrefix(trimmedNext, "..")
				merged := strings.TrimRight(trimmed, " ") + " " + strings.TrimLeft(nextWithoutDots, " ")
				mergedLine = line[:lineIndent] + merged
				linesToSkip = 1
			}
		}

		tokens := SplitQuotedString(mergedLine)
		if len(tokens) == 0 || len(tokens[0]) == 0 {
			i += 1 + linesToSkip
			continue
		}
		tok0 := tokens[0]

		switch tok0[0] {
		case '@':
			if !parseObjects {
				_, bodyEnd := p.collectIndentedRange(i+1+linesToSkip, lineIndent)
				i = bodyEnd
				continue
			}
			obj, afterIdx := p.parseObjectBlock(i+linesToSkip, end, mergedLine, lineIndent, guards)
			objs = append(objs, obj)
			i = afterIdx
			continue

		case '!':
			if !parseCommands {
				_, bodyEnd := p.collectIndentedRange(i+1+linesToSkip, lineIndent)
				i = bodyEnd
				continue
			}
			cmd, afterIdx := p.parseCommandBlock(i, end, lineIndent, guards)
			cmds = append(cmds, cmd)
			i = afterIdx
			continue

		case '^':
			if !parseWords {
				_, bodyEnd := p.collectIndentedRange(i+1+linesToSkip, lineIndent)
				i = bodyEnd
				continue
			}
			wd, afterIdx := p.parseWordBlock(i, end, lineIndent, tokens)
			if wd.Name != "" {
				words = append(words, wd)
			}
			i = afterIdx
			continue

		case '#':
			_, bodyEnd := p.collectIndentedRange(i+1+linesToSkip, lineIndent)
			i = bodyEnd
			continue

		case ':':
			stoks := splitScriptTokens(mergedLine)
			scriptTokens := p.prepareScriptTokens(i, stoks[1:])
			nodes = append(nodes, ScriptNode{ClearStack: true, Tokens: scriptTokens, Span: p.lineSpan(i)})
			i += 1 + linesToSkip

		case ';':
			stoks := splitScriptTokens(mergedLine)
			scriptTokens := p.prepareScriptTokens(i, stoks[1:])
			nodes = append(nodes, ScriptNode{ClearStack: false, Tokens: scriptTokens, Span: p.lineSpan(i)})
			i += 1 + linesToSkip

		case '?':
			stoks := splitScriptTokens(mergedLine)
			chain, afterIdx, subCmds, subObjs, subWords := p.parseIfChain(i, end, lineIndent, stoks, linesToSkip, parseObjects, parseCommands, parseWords, guards)
			nodes = append(nodes, chain)
			cmds = append(cmds, subCmds...)
			objs = append(objs, subObjs...)
			words = append(words, subWords...)
			i = afterIdx

		case '~':
			_, bodyEnd := p.collectIndentedRange(i+1+linesToSkip, lineIndent)
			i = bodyEnd

		case '%':
			bodyStart := i + 1 + linesToSkip
			_, bodyEnd := p.collectIndentedRange(bodyStart, lineIndent)
			if bodyEnd > end {
				bodyEnd = end
			}
			bodyNodes, _, subCmds, subObjs, _, _, _, subWords := p.parseBlock(bodyStart, bodyEnd, true, parseObjects, parseCommands, parseWords, guards)
			cmds = append(cmds, subCmds...)
			objs = append(objs, subObjs...)
			words = append(words, subWords...)
			stoks := splitScriptTokens(mergedLine)
			exprTokens := p.prepareScriptTokens(i, stoks[1:])
			if tok0 == "%" {
				nodes = append(nodes, WhileNode{
					CondTokens: exprTokens,
					Body:       bodyNodes,
					Span:       p.lineSpan(i),
				})
			} else {
				nodes = append(nodes, IterLoopNode{
					VarName:    tok0[1:],
					ExprTokens: exprTokens,
					Body:       bodyNodes,
					Span:       p.lineSpan(i),
				})
			}
			i = bodyEnd

		case '&':
			if tok0 == "&" && len(tokens) >= 3 {
				name := tokens[1]
				val := tokens[2]
				tempVars[name] = val
				nodes = append(nodes, TempVarDefNode{Name: name, Value: val, Span: p.lineSpan(i)})
			} else {
				if tn, ok := parseTextNode(mergedLine, p.keepProtocol); ok {
					tn.Span = p.lineSpan(i)
					nodes = append(nodes, tn)
				}
			}
			i += 1 + linesToSkip

		case '$':
			if (tok0 == "$" || tok0 == "$*") && len(tokens) >= 3 {
				name := tokens[1]
				val := tokens[2]
				vars[name] = val
				if tok0 == "$*" {
					sharedVars[name] = true
				} else if !strings.EqualFold(name, "_location") && !strings.EqualFold(name, "_name") {
					nodes = append(nodes, VarDefNode{Name: name, Value: val, Span: p.lineSpan(i)})
				}
			} else {
				if tn, ok := parseTextNode(mergedLine, p.keepProtocol); ok {
					tn.Span = p.lineSpan(i)
					nodes = append(nodes, tn)
				}
			}
			i += 1 + linesToSkip

		default:
			if tn, ok := parseTextNode(mergedLine, p.keepProtocol); ok {
				tn.Span = p.lineSpan(i)
				nodes = append(nodes, tn)
			}
			i += 1 + linesToSkip
		}
	}

	return nodes, i, cmds, objs, vars, sharedVars, tempVars, words
}

func (p *fileParser) parseIfChain(
	start int,
	end int,
	ifIndent int,
	firstTokens []string,
	firstSkip int,
	parseObjects bool,
	parseCommands bool,
	parseWords bool,
	outerGuards []GuardBranch,
) (IfChainNode, int, []CommandDef, []ObjectDef, []WordDef) {
	var chain IfChainNode
	var allCmds []CommandDef
	var allObjs []ObjectDef
	var allWords []WordDef
	var priorFalse [][]string

	curCond := p.prepareScriptTokens(start, append([]string(nil), firstTokens[1:]...))
	bodyStart := start + 1 + firstSkip
	_, bodyEnd := p.collectIndentedRange(bodyStart, ifIndent)
	if bodyEnd > end {
		bodyEnd = end
	}

	curGuard := make([]GuardBranch, len(outerGuards), len(outerGuards)+1)
	copy(curGuard, outerGuards)
	curGuard = append(curGuard, GuardBranch{Cond: curCond})

	bodyNodes, _, subCmds, subObjs, _, _, _, subWords := p.parseBlock(bodyStart, bodyEnd, true, parseObjects, parseCommands, parseWords, curGuard)
	allCmds = append(allCmds, subCmds...)
	allObjs = append(allObjs, subObjs...)
	allWords = append(allWords, subWords...)
	chain.Branches = append(chain.Branches, IfBranch{CondTokens: curCond, Body: bodyNodes, Span: p.lineSpan(start)})
	priorFalse = append(priorFalse, curCond)

	i := bodyEnd
	for i < end {
		peek := i
		for peek < end && strings.TrimSpace(p.lines[peek]) == "" {
			peek++
		}
		if peek >= end {
			break
		}
		nextLine := p.lines[peek]
		nextIndent := leadingWhitespaceCount(nextLine)
		if nextIndent != ifIndent {
			break
		}
		nextSkip := 0
		mergedNext := nextLine
		if peek+1 < end {
			trimmedNext := strings.TrimSpace(p.lines[peek+1])
			if strings.HasPrefix(trimmedNext, "..") {
				nextWithoutDots := strings.TrimPrefix(trimmedNext, "..")
				mergedNext = nextLine[:nextIndent] + strings.TrimRight(strings.TrimSpace(nextLine), " ") + " " + strings.TrimLeft(nextWithoutDots, " ")
				nextSkip = 1
			}
		}
		ntoks := SplitQuotedString(mergedNext)
		if len(ntoks) == 0 || !strings.HasPrefix(ntoks[0], "~") {
			break
		}

		var elseCond []string
		if len(ntoks) > 1 {
			stoks := splitScriptTokens(mergedNext)
			elseCond = p.prepareScriptTokens(peek, stoks[1:])
		}

		bStart := peek + 1 + nextSkip
		_, bEnd := p.collectIndentedRange(bStart, ifIndent)
		if bEnd > end {
			bEnd = end
		}

		pfCopy := make([][]string, len(priorFalse))
		copy(pfCopy, priorFalse)
		branchGuard := make([]GuardBranch, len(outerGuards), len(outerGuards)+1)
		copy(branchGuard, outerGuards)
		branchGuard = append(branchGuard, GuardBranch{PriorFalse: pfCopy, Cond: elseCond})

		bNodes, _, sCmds, sObjs, _, _, _, sWords := p.parseBlock(bStart, bEnd, true, parseObjects, parseCommands, parseWords, branchGuard)
		allCmds = append(allCmds, sCmds...)
		allObjs = append(allObjs, sObjs...)
		allWords = append(allWords, sWords...)
		chain.Branches = append(chain.Branches, IfBranch{CondTokens: elseCond, Body: bNodes, Span: p.lineSpan(peek)})
		if elseCond != nil {
			priorFalse = append(priorFalse, elseCond)
		}
		i = bEnd
		if elseCond == nil {
			break
		}
	}

	return chain, i, allCmds, allObjs, allWords
}

type objectHeader struct {
	primary string
	names   []string
	opts    []string
	parent  string
	shared  bool
}

func parseObjectHeader(headerLine string) objectHeader {
	rawTokens := SplitQuotedString(headerLine)
	var tokens []string
	if len(rawTokens) == 0 {
		return objectHeader{}
	}
	shared := false
	if rawTokens[0] == "@*" {
		shared = true
		tokens = append([]string{"@"}, rawTokens[1:]...)
	} else if strings.HasPrefix(rawTokens[0], "@*") {
		shared = true
		tokens = append([]string{"@", rawTokens[0][2:]}, rawTokens[1:]...)
	} else if rawTokens[0] == "@" {
		tokens = rawTokens
	} else {
		tokens = append(tokens, "@", rawTokens[0][1:])
		tokens = append(tokens, rawTokens[1:]...)
	}

	parent := ""
	colonIdx := -1
	for idx, val := range tokens {
		if val == "<" {
			colonIdx = idx
			break
		}
	}
	if colonIdx != -1 && colonIdx+1 < len(tokens) {
		parent = tokens[colonIdx+1]
	}

	endTokenIdx := len(tokens)
	if colonIdx != -1 {
		endTokenIdx = colonIdx
	}
	fullDef := strings.TrimSpace(strings.Join(tokens[1:endTokenIdx], " "))
	var mandatoryPart, optionalPart string
	if strings.Contains(fullDef, ",") {
		parts := strings.SplitN(fullDef, ",", 2)
		mandatoryPart = strings.TrimSpace(parts[0])
		optionalPart = strings.TrimSpace(parts[1])
	} else {
		mandatoryPart = fullDef
	}
	names := parseObjectWords(mandatoryPart)
	optNames := parseObjectWords(optionalPart)

	primaryName := ""
	if len(tokens) > 1 {
		primaryName = strings.TrimSuffix(tokens[1], ",")
	}
	if primaryName == "" && len(names) > 0 {
		primaryName = names[0]
	}
	return objectHeader{primary: primaryName, names: names, opts: optNames, parent: parent, shared: shared}
}

func (p *fileParser) parseObjectBlock(headerIdx int, end int, headerLine string, objIndent int, guards []GuardBranch) (ObjectDef, int) {
	// Collect stacked @ headers at the same indent (mirrors parseCommandBlock
	// for '!'): consecutive @ lines form ONE object with alternative names.
	headers := []objectHeader{parseObjectHeader(headerLine)}
	bodyStart := headerIdx + 1
	for bodyStart < end {
		line := p.lines[bodyStart]
		trimmed := strings.TrimSpace(line)
		// Blank lines and comments between stacked headers do not break
		// the group (mirrors the Go engine abstraction parser).
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			bodyStart++
			continue
		}
		if leadingWhitespaceCount(line) != objIndent {
			break
		}
		toks := SplitQuotedString(line)
		if len(toks) == 0 || len(toks[0]) == 0 || toks[0][0] != '@' {
			break
		}
		headers = append(headers, parseObjectHeader(line))
		bodyStart++
	}

	// Canonical header: always the first line (mirrors stacked '!'
	// commands, whose first line is primary). The group parent is
	// harvested from the first header that carries one (authors should
	// put < parent on the first line).
	canonIdx := 0
	canon := headers[0]
	shared := canon.shared
	if canon.parent == "" {
		for idx := range headers {
			if headers[idx].parent != "" {
				canon.parent = headers[idx].parent
				break
			}
		}
	}
	for idx := range headers {
		if headers[idx].shared {
			shared = true
			break
		}
	}

	_, bodyEnd := p.collectIndentedRange(bodyStart, objIndent)
	if bodyEnd > end {
		bodyEnd = end
	}

	bodyNodes, _, cmds, _, vars, sharedVars, tempVars, words := p.parseBlock(bodyStart, bodyEnd, true, false, true, true, nil)
	if shared {
		// On a @* shared object, top-level $ defaults are initialized from
		// Variables at startup and must not overwrite world state on examine.
		filtered := bodyNodes[:0]
		for _, n := range bodyNodes {
			if _, isVarDef := n.(VarDefNode); isVarDef {
				continue
			}
			filtered = append(filtered, n)
		}
		bodyNodes = filtered
	}

	alts := make([][]string, len(headers))
	altOpts := make([][]string, len(headers))
	altPrimaries := make([]string, len(headers))
	for i, h := range headers {
		alts[i] = h.names
		altOpts[i] = h.opts
		altPrimaries[i] = h.primary
	}

	var wMap map[string][]Node
	var wParams map[string][]WordParam
	var wVariadic map[string]bool
	var wOrder []string
	if len(words) > 0 {
		wMap = make(map[string][]Node, len(words))
		wParams = make(map[string][]WordParam, len(words))
		wVariadic = make(map[string]bool)
		for _, wd := range words {
			low := strings.ToLower(wd.Name)
			wMap[low] = wd.Body
			if len(wd.Params) > 0 {
				wParams[low] = wd.Params
			}
			if wd.Variadic {
				wVariadic[low] = true
			}
			wOrder = append(wOrder, low)
		}
	}

	return ObjectDef{
		Name:            canon.primary,
		Names:           canon.names,
		OptionalNames:   canon.opts,
		Alts:            alts,
		AltOptionals:    altOpts,
		AltPrimaries:    altPrimaries,
		CanonAlt:        canonIdx,
		Parent:          canon.parent,
		Guards:          guards,
		Body:            bodyNodes,
		Variables:       vars,
		SharedVariables: sharedVars,
		TempVariables:   tempVars,
		Commands:        cmds,
		Words:           wMap,
		WordParams:      wParams,
		WordVariadic:    wVariadic,
		WordOrder:       wOrder,
		Shared:          shared,
	}, bodyEnd
}

func (p *fileParser) parseWordBlock(headerIdx int, end int, wordIndent int, tokens []string) (WordDef, int) {
	wordName, params, variadic, _, _ := ParseWordHeader(tokens)
	span := p.lineSpan(headerIdx)
	for i := range params {
		params[i].Span = span
	}
	bodyStart := headerIdx + 1
	_, bodyEnd := p.collectIndentedRange(bodyStart, wordIndent)
	if bodyEnd > end {
		bodyEnd = end
	}
	bodyNodes, _, _, _, _, _, _, _ := p.parseBlock(bodyStart, bodyEnd, true, false, false, false, nil)
	return WordDef{
		Name:     strings.ToLower(wordName),
		Params:   params,
		Variadic: variadic,
		Body:     bodyNodes,
		Source:   p.source,
	}, bodyEnd
}

func (p *fileParser) parseCommandBlock(start int, end int, cmdIndent int, guards []GuardBranch) (CommandDef, int) {
	var aliases [][]string
	i := start
	for i < end {
		line := p.lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		if leadingWhitespaceCount(line) != cmdIndent {
			break
		}
		toks := SplitQuotedString(line)
		if len(toks) == 0 || !strings.HasPrefix(toks[0], "!") {
			break
		}
		var rawTokens []string
		if toks[0] == "!" {
			rawTokens = append(rawTokens, toks[1:]...)
		} else {
			if len(toks[0]) > 1 {
				rawTokens = append(rawTokens, toks[0][1:])
			}
			rawTokens = append(rawTokens, toks[1:]...)
		}
		// "! hang <object$item>, up" declares "up" as optional, mirroring
		// object optional adjectives. Expand optional subsets into pattern
		// variants sharing this body so every backend matches ordinary
		// literal patterns unchanged.
		aliases = append(aliases, ExpandCommandPatternTokens(rawTokens)...)
		i++
	}

	bodyStart := i
	_, bodyEnd := p.collectIndentedRange(bodyStart, cmdIndent)
	if bodyEnd > end {
		bodyEnd = end
	}

	bodyNodes, _, _, _, _, _, _, _ := p.parseBlock(bodyStart, bodyEnd, true, false, false, false, nil)

	var primary []string
	if len(aliases) > 0 {
		primary = aliases[0]
	}
	return CommandDef{
		Names:   primary,
		Aliases: aliases,
		Guards:  guards,
		Body:    bodyNodes,
		Source:  p.source,
	}, bodyEnd
}

func (p *fileParser) parseChoiceBlock(
	start int,
	end int,
	choiceIndent int,
	parseObjects bool,
	parseCommands bool,
	guards []GuardBranch,
) (Node, int) {
	trimmedHeader := strings.TrimSpace(p.lines[start])
	promptText := strings.TrimSpace(strings.TrimPrefix(trimmedHeader, ">"))

	_, blockEnd := p.collectIndentedRange(start+1, choiceIndent)
	if blockEnd > end {
		blockEnd = end
	}

	if blockEnd <= start+1 {
		if promptText != "" {
			if tn, ok := parseTextNode(promptText, p.keepProtocol); ok {
				return tn, start + 1
			}
		}
		return TextNode{}, start + 1
	}

	optionIndent := -1
	for j := start + 1; j < blockEnd; j++ {
		if strings.TrimSpace(p.lines[j]) != "" {
			optionIndent = leadingWhitespaceCount(p.lines[j])
			break
		}
	}
	if optionIndent <= choiceIndent {
		if promptText != "" {
			if tn, ok := parseTextNode(promptText, p.keepProtocol); ok {
				return tn, start + 1
			}
		}
		return TextNode{}, start + 1
	}

	type rawOption struct {
		header     string
		key        string
		desc       string
		condTokens []string
		bodyStart  int
		bodyEnd    int
	}
	var rawOpts []rawOption
	j := start + 1
	for j < blockEnd {
		trimmed := strings.TrimSpace(p.lines[j])
		if trimmed == "" {
			j++
			continue
		}
		ind := leadingWhitespaceCount(p.lines[j])
		if ind == optionIndent {
			spans := lex.Scan(trimmed, lex.Options{StopAtComment: true})
			var toks []string
			var starts []int
			for _, sp := range spans {
				toks = append(toks, trimmed[sp.Start:sp.End])
				starts = append(starts, sp.Start)
			}
			condIdx := -1
			for idx, val := range toks {
				if idx >= 1 && val == "?" {
					condIdx = idx
					break
				}
			}
			labelHeader := trimmed
			labelToks := toks
			var condToks []string
			if condIdx != -1 {
				labelHeader = strings.TrimSpace(trimmed[:starts[condIdx]])
				labelToks = toks[:condIdx]
				condToks = p.prepareScriptTokens(j, splitScriptTokens(trimmed[starts[condIdx]+1:]))
			}
			key := ""
			desc := ""
			if len(labelToks) > 0 {
				key = labelToks[0]
			}
			if len(labelToks) > 1 {
				desc = strings.Join(labelToks[1:], " ")
			}
			bStart := j + 1
			_, bEnd := p.collectIndentedRange(bStart, optionIndent)
			if bEnd > blockEnd {
				bEnd = blockEnd
			}
			rawOpts = append(rawOpts, rawOption{
				header:     labelHeader,
				key:        key,
				desc:       desc,
				condTokens: condToks,
				bodyStart:  bStart,
				bodyEnd:    bEnd,
			})
			j = bEnd
		} else {
			j++
		}
	}

	if len(rawOpts) == 0 {
		if promptText != "" {
			if tn, ok := parseTextNode(promptText, p.keepProtocol); ok {
				return tn, blockEnd
			}
		}
		return TextNode{}, blockEnd
	}

	var opts []ChoiceOption
	for _, ro := range rawOpts {
		var bodyNodes []Node
		if ro.bodyEnd > ro.bodyStart {
			bodyNodes, _, _, _, _, _, _, _ = p.parseBlock(ro.bodyStart, ro.bodyEnd, true, parseObjects, parseCommands, false, guards)
		}
		autoNum, val := ParseChoiceKey(ro.key)
		opts = append(opts, ChoiceOption{
			Header:      ro.header,
			Key:         ro.key,
			Value:       val,
			AutoNum:     autoNum,
			FullText:    ro.header,
			Description: ro.desc,
			CondTokens:  ro.condTokens,
			Body:        bodyNodes,
		})
	}

	return ChoiceNode{
		Prompt:  promptText,
		Options: opts,
	}, blockEnd
}

// parseRawTextNode builds a TextNode from a preformatted (|) line's content:
// whitespace runs (including leading indentation) are preserved
// verbatim as literal parts; variable tokens still interpolate.
// No trimming, no protocol filtering, no ".." glue handling.
func parseRawTextNode(line string) TextNode {
	var parts []TextPart
	appendLit := func(s string) {
		if s == "" {
			return
		}
		if len(parts) > 0 && parts[len(parts)-1].Kind == TextLit {
			parts[len(parts)-1].Value += s
			return
		}
		parts = append(parts, TextPart{Kind: TextLit, Value: s})
	}
	i := 0
	for i < len(line) {
		j := i
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		appendLit(line[i:j])
		i = j
		if i >= len(line) {
			break
		}
		j = i
		for j < len(line) && line[j] != ' ' && line[j] != '\t' {
			j++
		}
		tok := line[i:j]
		if IsVariableRefToken(tok) || IsTempVariableRefToken(tok) {
			parts = append(parts, TextPart{Kind: TextVar, Value: tok})
		} else {
			appendLit(tok)
		}
		i = j
	}
	return TextNode{Parts: parts}
}

func parseTextNode(line string, keepProtocol bool) (TextNode, bool) {
	return parseTextNodeCore(line, keepProtocol, true)
}

func parseMessageTextNode(line string, keepProtocol bool) (TextNode, bool) {
	return parseTextNodeCore(line, keepProtocol, false)
}

func parseTextNodeCore(line string, keepProtocol bool, allowApostropheComment bool) (TextNode, bool) {
	trimmed := strings.Trim(line, "\t\n\r ")

	type textTok struct {
		val   string
		start int
		end   int
	}
	var toks []textTok
	matches := scanTokenSpans(trimmed)
	toks = make([]textTok, 0, len(matches))
	for _, m := range matches {
		val := trimmed[m[0]:m[1]]
		if allowApostropheComment && val == "'" {
			break
		}
		toks = append(toks, textTok{val: val, start: m[0], end: m[1]})
	}

	suppressNewline := false
	if len(toks) > 0 && toks[len(toks)-1].val == ".." {
		suppressNewline = true
		toks = toks[:len(toks)-1]
	}

	var parts []TextPart
	appendLit := func(s string) {
		if s == "" {
			return
		}
		if len(parts) > 0 && parts[len(parts)-1].Kind == TextLit {
			parts[len(parts)-1].Value += s
			return
		}
		parts = append(parts, TextPart{Kind: TextLit, Value: s})
	}

	styleCount := 0
	for i, t := range toks {
		tok := t.val
		if tok == ".." {
			continue
		}
		isProto := isProtocolToken(tok)
		wasNewline := false
		if isProto {
			if st, ok := tagreg.ParseStyleTag(tok); ok {
				parts = append(parts, TextPart{Kind: TextStylePart, Value: tok, Style: st})
				styleCount++
			} else if keepProtocol {
				// Interpolate $var/&temp references embedded in protocol tags
				// (e.g. <# state $px $py #>) by splitting the tag into literal
				// and variable parts. This matches the Go interpreter's
				// runtime expansion across all IR-based compilers.
				cursor := 0
				inner := tok[2 : len(tok)-2]
				for _, m := range lex.Scan(inner, lex.Options{}) {
					sub := inner[m.Start:m.End]
					if IsVariableRefToken(sub) || IsTempVariableRefToken(sub) {
						appendLit(tok[cursor : 2+m.Start])
						parts = append(parts, TextPart{Kind: TextVar, Value: sub})
						cursor = 2 + m.End
					}
				}
				appendLit(tok[cursor:])
			}
		} else if backslashOnlyRegex.MatchString(tok) {
			parts = append(parts, TextPart{Kind: TextNewline, Count: len(tok) / 2})
			wasNewline = true
		} else if IsVariableRefToken(tok) || IsTempVariableRefToken(tok) {
			parts = append(parts, TextPart{Kind: TextVar, Value: tok})
		} else if keepProtocol {
			appendLit(tok)
		} else {
			appendLit(FilterProtocol(tok))
		}
		if wasNewline {
			continue
		}

		if i < len(toks)-1 && toks[i+1].val != ".." {
			next := toks[i+1]
			if keepProtocol {
				adjacentProto := (isProtocolToken(tok) || isProtocolToken(next.val)) && t.end == next.start
				if !adjacentProto {
					appendLit(" ")
				}
			} else if isProto || isProtocolToken(next.val) {
				// Preserve source whitespace around style/stripped protocol
				// tags so compiled plain text matches the Go engine output.
				if next.start > t.end {
					appendLit(" ")
				}
			} else {
				appendLit(" ")
			}
		}
	}

	if suppressNewline {
		appendLit(" ")
	}

	visible := false
	for _, p := range parts {
		switch p.Kind {
		case TextLit:
			if p.Value != "" {
				visible = true
			}
		case TextVar, TextNewline:
			visible = true
		}
	}
	if !visible {
		if styleCount == 0 {
			return TextNode{}, false
		}
		// Style-only lines emit presentation commands but no visible newline.
		suppressNewline = true
	}

	return TextNode{
		Parts:           parts,
		SuppressNewline: suppressNewline,
	}, true
}
