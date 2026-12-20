package lsp

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/lint"
)

func (s *Server) onCompletion(params TextDocumentPositionParams) []CompletionItem {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}

	lines := strings.Split(content, "\n")
	if params.Position.Line < 0 || params.Position.Line >= len(lines) {
		return nil
	}
	line := lines[params.Position.Line]
	col := params.Position.Character
	if col > len(line) {
		col = len(line)
	}
	prefixSlice := line[:col]
	wordPrefix := extractWordPrefix(prefixSlice)

	var items []CompletionItem

	// 1. Room completions (#...)
	if strings.HasPrefix(wordPrefix, "#") {
		for _, r := range s.index.Rooms {
			items = append(items, CompletionItem{
				Label:      "#" + r.Name,
				Kind:       CompletionKindFile,
				Detail:     r.Detail,
				InsertText: r.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(r),
				},
			})
		}
		sortCompletionItems(items)
		return items
	}

	// 2. Object completions (@... or @@...)
	if strings.HasPrefix(wordPrefix, "@") {
		seen := make(map[string]bool)
		for _, defs := range s.index.Objects {
			if len(defs) == 0 {
				continue
			}
			d := defs[0]
			key := lint.NormalizeKey(d.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, CompletionItem{
				Label:      "@" + d.Name,
				Kind:       CompletionKindClass,
				Detail:     d.Detail,
				InsertText: d.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(d),
				},
			})
		}
		sortCompletionItems(items)
		return items
	}

	// 3. Variable completions ($..., $$..., &...)
	if strings.HasPrefix(wordPrefix, "$") || strings.HasPrefix(wordPrefix, "&") {
		isDoubleDollar := strings.HasPrefix(wordPrefix, "$$")
		isAmpersand := strings.HasPrefix(wordPrefix, "&")

		if !isAmpersand && !isDoubleDollar {
			for _, sys := range lint.SystemVars {
				insert := strings.TrimPrefix(sys.Name, "$")
				items = append(items, CompletionItem{
					Label:      sys.Name,
					Kind:       CompletionKindConstant,
					Detail:     "System Variable (read-only)",
					InsertText: insert,
					Documentation: &MarkupContent{
						Kind:  "markdown",
						Value: fmt.Sprintf("**%s** *(System Variable)*\n\n%s\n\nDefault: `%s`", sys.Name, sys.Description, sys.DefaultVal),
					},
				})
			}
		}

		for _, defs := range s.index.Variables {
			if len(defs) == 0 {
				continue
			}
			d := defs[0]
			labelPrefix := "$"
			if isDoubleDollar {
				labelPrefix = "$$"
			} else if isAmpersand {
				labelPrefix = "&"
			}
			items = append(items, CompletionItem{
				Label:      labelPrefix + d.Name,
				Kind:       CompletionKindVariable,
				Detail:     d.Detail,
				InsertText: d.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(d),
				},
			})
		}
		sortCompletionItems(items)
		return items
	}

	// 3.5 Word reference / explicit word completions (~... or ^...)
	if strings.HasPrefix(wordPrefix, "~") || strings.HasPrefix(wordPrefix, "^") {
		sigil := wordPrefix[:1]
		seen := make(map[string]bool)
		for _, defs := range s.index.ScopedWords {
			for _, cw := range defs {
				k := lint.NormalizeKey(cw.Name)
				if seen[k] {
					continue
				}
				seen[k] = true
				items = append(items, CompletionItem{
					Label:      sigil + cw.Name,
					Kind:       CompletionKindFunction,
					Detail:     cw.Detail,
					InsertText: cw.Name,
					Documentation: &MarkupContent{
						Kind:  "markdown",
						Value: formatSymbolMarkdown(cw),
					},
				})
			}
		}
		sortCompletionItems(items)
		return items
	}

	// 4. Script line completions (:, ;, ?, ~, %)
	trimmed := strings.TrimSpace(line)
	if isScriptOrConditionLine(trimmed) {
		for _, w := range lint.BuiltInWords {
			items = append(items, CompletionItem{
				Label:      w.Name,
				Kind:       CompletionKindKeyword,
				Detail:     w.Signature + " (" + w.Category + ")",
				InsertText: w.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatWordMarkdown(w, nil),
				},
			})
		}
		for _, cw := range s.index.Words {
			items = append(items, CompletionItem{
				Label:      cw.Name,
				Kind:       CompletionKindFunction,
				Detail:     cw.Detail,
				InsertText: cw.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(cw),
				},
			})
		}
	}

	sortCompletionItems(items)
	return items
}

func (s *Server) onHover(params TextDocumentPositionParams) *Hover {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}

	lines := strings.Split(content, "\n")
	if params.Position.Line < 0 || params.Position.Line >= len(lines) {
		return nil
	}
	line := lines[params.Position.Line]
	tokens := lineTokensForEditor(line)
	if len(tokens) == 0 {
		return nil
	}

	var target *lint.Token
	for i := range tokens {
		t := &tokens[i]
		if params.Position.Character >= t.StartCol && params.Position.Character <= t.EndCol {
			target = t
			break
		}
	}
	if target == nil {
		return nil
	}

	word := target.Value
	rng := &Range{
		Start: Position{Line: params.Position.Line, Character: target.StartCol},
		End:   Position{Line: params.Position.Line, Character: target.EndCol},
	}

	var scriptTokens []lint.Token
	if isScriptOrConditionLine(strings.TrimSpace(line)) && len(tokens) > 1 {
		scriptTokens = tokens[1:]
	}

	// 1. Built-in Forth word (avoid matching line-start `>` choice or `?` prefix unless inside script tokens)
	if info, ok := lint.BuiltInWords[word]; ok && (target.StartCol > tokens[0].StartCol || len(tokens) == 1) {
		return &Hover{
			Contents: MarkupContent{
				Kind:  "markdown",
				Value: formatWordMarkdown(info, scriptTokens),
			},
			Range: rng,
		}
	}

	// 2. Custom ^ word (bare, ^word, ~word, @obj^word, #room^word)
	if pt, ok := ir.ParseWordRefTarget(word); ok {
		if defs := s.index.ScopedWords[lint.NormalizeKey(pt.WordName)]; len(defs) > 0 {
			return &Hover{
				Contents: MarkupContent{Kind: "markdown", Value: formatSymbolMarkdown(defs[0])},
				Range:    rng,
			}
		}
	}
	if pt, ok := ir.ParseWordCallTarget(word); ok {
		if defs := s.index.ScopedWords[lint.NormalizeKey(pt.WordName)]; len(defs) > 0 {
			return &Hover{
				Contents: MarkupContent{Kind: "markdown", Value: formatSymbolMarkdown(defs[0])},
				Range:    rng,
			}
		}
	}
	if cw, ok := s.index.Words[lint.NormalizeKey(word)]; ok {
		return &Hover{
			Contents: MarkupContent{
				Kind:  "markdown",
				Value: formatSymbolMarkdown(cw),
			},
			Range: rng,
		}
	}
	if defs := s.index.ScopedWords[lint.NormalizeKey(word)]; len(defs) > 0 {
		return &Hover{
			Contents: MarkupContent{
				Kind:  "markdown",
				Value: formatSymbolMarkdown(defs[0]),
			},
			Range: rng,
		}
	}

	// 3. System variable ($_*)
	cleanWord := strings.TrimPrefix(word, "..")
	if sys, ok := lint.SystemVars[cleanWord]; ok {
		ro := ""
		if sys.ReadOnly {
			ro = " *(read-only)*"
		}
		return &Hover{
			Contents: MarkupContent{
				Kind:  "markdown",
				Value: fmt.Sprintf("### `%s`%s\n\n%s\n\n* **Default:** `%s`", sys.Name, ro, sys.Description, sys.DefaultVal),
			},
			Range: rng,
		}
	}

	// 4. Room reference (#room)
	if strings.HasPrefix(cleanWord, "#") && !strings.Contains(cleanWord, "$") && !strings.Contains(cleanWord, "@") {
		roomName := strings.TrimPrefix(cleanWord, "#")
		if r, ok := s.index.Rooms[lint.NormalizeKey(roomName)]; ok {
			return &Hover{
				Contents: MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(r),
				},
				Range: rng,
			}
		}
	}

	// 5. Object reference (@object, @@object, or object name on `@ Name < Parent`)
	objCandidate := strings.TrimPrefix(strings.TrimPrefix(cleanWord, "@@"), "@")
	if strings.HasPrefix(cleanWord, "@") || (tokens[0].Value == "@" && len(tokens) >= 2) {
		if defs, ok := s.index.Objects[lint.NormalizeKey(objCandidate)]; ok && len(defs) > 0 {
			return &Hover{
				Contents: MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(defs[0]),
				},
				Range: rng,
			}
		}
	}

	// 6. User variable ($var, $$var, &temp)
	if strings.HasPrefix(cleanWord, "$") || strings.HasPrefix(cleanWord, "&") {
		varName := strings.TrimLeft(cleanWord, "$&")
		if defs, ok := s.index.Variables[lint.NormalizeKey(varName)]; ok && len(defs) > 0 {
			return &Hover{
				Contents: MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(defs[0]),
				},
				Range: rng,
			}
		}
	}

	return nil
}

func (s *Server) onDefinition(params TextDocumentPositionParams) []Location {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}

	lines := strings.Split(content, "\n")
	if params.Position.Line < 0 || params.Position.Line >= len(lines) {
		return nil
	}
	line := lines[params.Position.Line]
	tokens := lineTokensForEditor(line)
	if len(tokens) == 0 {
		return nil
	}

	var target *lint.Token
	for i := range tokens {
		t := &tokens[i]
		if params.Position.Character >= t.StartCol && params.Position.Character <= t.EndCol {
			target = t
			break
		}
	}
	if target == nil {
		return nil
	}

	word := strings.TrimPrefix(target.Value, "..")

	// 0. Custom word reference (~word, ~@obj^word) or explicit call (^word, @obj^word, #room^word)
	if pt, ok := ir.ParseWordRefTarget(word); ok {
		if defs := s.index.ScopedWords[lint.NormalizeKey(pt.WordName)]; len(defs) > 0 {
			var locs []Location
			for _, d := range defs {
				locs = append(locs, symbolToLSPLocation(d.Location))
			}
			return locs
		}
	}
	if pt, ok := ir.ParseWordCallTarget(word); ok {
		if defs := s.index.ScopedWords[lint.NormalizeKey(pt.WordName)]; len(defs) > 0 {
			var locs []Location
			for _, d := range defs {
				locs = append(locs, symbolToLSPLocation(d.Location))
			}
			return locs
		}
	}

	// 1. Room reference (#room, #room$var, #room@obj)
	if strings.HasPrefix(word, "#") {
		roomPart := word[1:]
		if idx := strings.IndexAny(roomPart, "$@"); idx != -1 {
			roomPart = roomPart[:idx]
		}
		if r, ok := s.index.Rooms[lint.NormalizeKey(roomPart)]; ok {
			return []Location{symbolToLSPLocation(r.Location)}
		}
	}

	// 2. Object reference (@obj, @@obj, or `< Parent` on `@` line)
	if strings.HasPrefix(word, "@") || (tokens[0].Value == "@" && target.StartCol > tokens[0].StartCol) {
		objName := strings.TrimPrefix(strings.TrimPrefix(word, "@@"), "@")
		if idx := strings.Index(objName, "$"); idx != -1 {
			objName = objName[:idx]
		}
		if defs, ok := s.index.Objects[lint.NormalizeKey(objName)]; ok && len(defs) > 0 {
			var locs []Location
			// Prefer definitions in the current file first, then global objects/
			for _, d := range defs {
				if d.Location.File == filePath {
					locs = append(locs, symbolToLSPLocation(d.Location))
				}
			}
			for _, d := range defs {
				if d.Location.File != filePath {
					locs = append(locs, symbolToLSPLocation(d.Location))
				}
			}
			return locs
		}
	}

	// 3. Custom ^ word (global or scoped)
	if defs := s.index.ScopedWords[lint.NormalizeKey(word)]; len(defs) > 0 {
		var locs []Location
		for _, d := range defs {
			locs = append(locs, symbolToLSPLocation(d.Location))
		}
		return locs
	}
	if cw, ok := s.index.Words[lint.NormalizeKey(word)]; ok {
		return []Location{symbolToLSPLocation(cw.Location)}
	}

	// 4. Variable ($var, $$var, &temp)
	if strings.HasPrefix(word, "$") || strings.HasPrefix(word, "&") {
		varName := strings.TrimLeft(word, "$&")
		if defs, ok := s.index.Variables[lint.NormalizeKey(varName)]; ok && len(defs) > 0 {
			var locs []Location
			for _, d := range defs {
				locs = append(locs, symbolToLSPLocation(d.Location))
			}
			return locs
		}
	}

	return nil
}

func (s *Server) onDocumentSymbol(params DocumentSymbolParams) []DocumentSymbol {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	content, err := s.index.ReadFile(filePath)
	s.mu.Unlock()
	if err != nil {
		return nil
	}

	defs := lint.ParseDocumentSymbols(filePath, content, "document")
	return convertDocumentSymbols(defs)
}

func convertDocumentSymbols(defs []lint.SymbolDef) []DocumentSymbol {
	out := make([]DocumentSymbol, 0, len(defs))
	for _, d := range defs {
		kind := LSPSymbolObject
		switch d.Kind {
		case lint.SymbolObject:
			kind = LSPSymbolClass
		case lint.SymbolCommand, lint.SymbolWord:
			kind = LSPSymbolFunction
		case lint.SymbolVariable:
			kind = LSPSymbolVariable
		case lint.SymbolChoice:
			kind = LSPSymbolEvent
		}
		endLine := d.EndLine
		if endLine < d.Location.Line {
			endLine = d.Location.Line
		}
		sym := DocumentSymbol{
			Name:   d.Name,
			Detail: d.Detail,
			Kind:   kind,
			Range: Range{
				Start: Position{Line: d.Location.Line, Character: 0},
				End:   Position{Line: endLine, Character: d.Location.EndCol},
			},
			SelectionRange: Range{
				Start: Position{Line: d.Location.Line, Character: d.Location.StartCol},
				End:   Position{Line: d.Location.Line, Character: d.Location.EndCol},
			},
		}
		if len(d.Children) > 0 {
			sym.Children = convertDocumentSymbols(d.Children)
		}
		out = append(out, sym)
	}
	return out
}

func symbolToLSPLocation(loc lint.Location) Location {
	return Location{
		URI: PathToURI(loc.File),
		Range: Range{
			Start: Position{Line: loc.Line, Character: loc.StartCol},
			End:   Position{Line: loc.Line, Character: loc.EndCol},
		},
	}
}

func formatWordMarkdown(w lint.WordInfo, scriptTokens []lint.Token) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("### `%s` — *%s*\n\n", w.Name, w.Category))
	sb.WriteString(fmt.Sprintf("**Stack Effect:** `%s`\n\n", w.Signature))
	sb.WriteString(w.Description + "\n\n")
	if w.Example != "" {
		sb.WriteString(fmt.Sprintf("**Example:**\n```if\n%s\n```\n", w.Example))
	}
	if len(scriptTokens) > 1 {
		var order []string
		for i := len(scriptTokens) - 1; i >= 0; i-- {
			order = append(order, fmt.Sprintf("%d. `%s`", len(scriptTokens)-i, scriptTokens[i].Value))
		}
		sb.WriteString("\n**Right-to-Left Evaluation Order (this line):**\n" + strings.Join(order, " → "))
	}
	return sb.String()
}

func formatSymbolMarkdown(sym lint.SymbolDef) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("### %s\n\n", sym.Detail))
	if len(sym.Params) > 0 || sym.Variadic {
		parts := make([]string, 0, len(sym.Params)+3)
		parts = append(parts, "^", sym.Name)
		for _, p := range sym.Params {
			parts = append(parts, p.Raw)
		}
		if sym.Variadic {
			parts = append(parts, "...")
		}
		sb.WriteString(fmt.Sprintf("**Inputs:** `%s`\n\n", strings.Join(parts, " ")))
	}
	if sym.Documentation != "" {
		sb.WriteString(sym.Documentation + "\n\n")
	}
	if sym.Location.File != "" {
		sb.WriteString(fmt.Sprintf("*Defined in `%s` (line %d)*", filepath.Base(sym.Location.File), sym.Location.Line+1))
	}
	return sb.String()
}

func extractWordPrefix(lineUpToCursor string) string {
	idx := strings.LastIndexAny(lineUpToCursor, " \t")
	if idx == -1 {
		return lineUpToCursor
	}
	return lineUpToCursor[idx+1:]
}

func isScriptOrConditionLine(trimmed string) bool {
	if trimmed == "" {
		return false
	}
	c := trimmed[0]
	return c == ':' || c == ';' || c == '?' || c == '~' || c == '%'
}

// lineTokensForEditor tokenizes a line and splits parentheses inside script
// expression tokens so hover/completion gap-checking sees individual words.
func lineTokensForEditor(line string) []lint.Token {
	tokens := lint.TokenizeLine(line)
	if len(tokens) > 1 && isScriptOrConditionLine(strings.TrimSpace(line)) {
		norm := lint.NormalizeScriptTokens(tokens[1:])
		out := make([]lint.Token, 0, len(norm)+1)
		out = append(out, tokens[0])
		out = append(out, norm...)
		return out
	}
	return tokens
}

func sortCompletionItems(items []CompletionItem) {
	sort.Slice(items, func(i, j int) bool {
		return items[i].Label < items[j].Label
	})
}
