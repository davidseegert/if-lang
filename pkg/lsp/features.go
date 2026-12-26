package lsp

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/lint"
	"github.com/davidseegert/if-lang/pkg/tagreg"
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
	trimmedBefore := strings.TrimSpace(prefixSlice)
	wordPrefix := extractWordPrefix(prefixSlice)
	fileScope := s.index.FileScope(filePath)

	// 0. .iftest file directive completions
	if isIfTestFile(filePath) && !strings.HasPrefix(wordPrefix, "#") && !strings.HasPrefix(wordPrefix, "@") && !strings.HasPrefix(wordPrefix, "$") && !strings.HasPrefix(wordPrefix, "&") {
		if trimmedBefore == "" || !strings.Contains(trimmedBefore, " ") {
			return ifTestDirectiveCompletions()
		}
	}

	// 0.5. <# ... #> presentation & media tag completions
	if lastTag := strings.LastIndex(prefixSlice, "<#"); lastTag != -1 && !strings.Contains(prefixSlice[lastTag:], "#>") {
		return tagCompletions(strings.TrimSpace(prefixSlice[lastTag+2:]))
	}

	// 0.6. Object inheritance parent completions (`@ Chair < ...`)
	if isObjectInheritanceContext(prefixSlice) {
		var items []CompletionItem
		seen := make(map[string]bool)
		for _, defs := range s.index.Objects {
			for _, d := range defs {
				k := lint.NormalizeKey(d.Name)
				if seen[k] {
					continue
				}
				seen[k] = true
				sortRank := "1_" + d.Name
				if d.Scope == "global" {
					sortRank = "0_" + d.Name
				}
				items = append(items, CompletionItem{
					Label:      d.Name,
					Kind:       CompletionKindClass,
					Detail:     d.Detail,
					SortText:   sortRank,
					InsertText: d.Name,
					Documentation: &MarkupContent{
						Kind:  "markdown",
						Value: formatSymbolMarkdown(d),
					},
				})
			}
		}
		sortCompletionItems(items)
		return items
	}

	// 1. Compound room+object+variable completions: #room@obj$..., #room@..., #room$...
	if strings.HasPrefix(wordPrefix, "#") {
		rest := wordPrefix[1:]
		if atIdx := strings.Index(rest, "@"); atIdx != -1 {
			roomName := rest[:atIdx]
			afterAt := rest[atIdx+1:]
			if dolIdx := strings.Index(afterAt, "$"); dolIdx != -1 {
				// #room@obj$... -> variables scoped to #room@obj
				objName := strings.TrimPrefix(afterAt[:dolIdx], "@")
				return s.scopedVarCompletions("#"+lint.NormalizeKey(roomName)+"@"+lint.NormalizeKey(objName), "")
			}
			// #room@... -> objects defined in #room
			return s.roomObjectCompletions("#" + lint.NormalizeKey(roomName))
		}
		if dolIdx := strings.Index(rest, "$"); dolIdx != -1 {
			// #room$... -> variables scoped to #room
			roomName := rest[:dolIdx]
			return s.scopedVarCompletions("#"+lint.NormalizeKey(roomName), "")
		}

		// Plain #room completion
		var items []CompletionItem
		for _, r := range s.index.Rooms {
			items = append(items, CompletionItem{
				Label:      "#" + r.Name,
				Kind:       CompletionKindFile,
				Detail:     r.Detail,
				SortText:   "0_" + r.Name,
				InsertText: r.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(r),
				},
			})
		}
		if isHiddenRoomAllowed(prefixSlice) {
			items = append(items, CompletionItem{
				Label:      "#_hidden",
				Kind:       CompletionKindConstant,
				Detail:     "Hidden room sentinel",
				SortText:   "2__hidden",
				InsertText: "_hidden",
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: "Built-in off-stage sentinel for hidden objects (use with `object_move` or location comparisons; prefer `object_hide` / `object_show`).",
				},
			})
		}
		sortCompletionItems(items)
		return items
	}

	// 2. Object completions (@..., @@..., @obj$...)
	if strings.HasPrefix(wordPrefix, "@") {
		rest := strings.TrimPrefix(strings.TrimPrefix(wordPrefix, "@@"), "@")
		if dolIdx := strings.Index(rest, "$"); dolIdx != -1 {
			objName := lint.NormalizeKey(rest[:dolIdx])
			return s.objectVarCompletions(fileScope, objName)
		}

		var items []CompletionItem
		seen := make(map[string]bool)
		for _, defs := range s.index.Objects {
			if len(defs) == 0 {
				continue
			}
			// Prefer local-room definition for ranking/details
			chosen := defs[0]
			rank := "1_"
			for _, d := range defs {
				if d.Scope == fileScope {
					chosen = d
					rank = "0_"
					break
				}
			}
			key := lint.NormalizeKey(chosen.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, CompletionItem{
				Label:      "@" + chosen.Name,
				Kind:       CompletionKindClass,
				Detail:     chosen.Detail,
				SortText:   rank + chosen.Name,
				InsertText: chosen.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(chosen),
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
		var items []CompletionItem

		if !isAmpersand && !isDoubleDollar {
			for _, sys := range lint.SystemVars {
				insert := strings.TrimPrefix(sys.Name, "$")
				items = append(items, CompletionItem{
					Label:      sys.Name,
					Kind:       CompletionKindConstant,
					Detail:     "System Variable (read-only)",
					SortText:   "2_" + sys.Name,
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
			// Filter globals for $$
			chosen := defs[0]
			rank := "1_"
			foundGlobal := false
			for _, d := range defs {
				if d.Scope == "global" {
					foundGlobal = true
					if isDoubleDollar {
						chosen = d
						rank = "0_"
						break
					}
				}
				if !isDoubleDollar && (d.Scope == fileScope || strings.HasPrefix(d.Scope, fileScope+"@")) {
					chosen = d
					rank = "0_"
					break
				}
			}
			if isDoubleDollar && !foundGlobal {
				continue
			}
			labelPrefix := "$"
			if isDoubleDollar {
				labelPrefix = "$$"
			} else if isAmpersand {
				labelPrefix = "&"
			}
			items = append(items, CompletionItem{
				Label:      labelPrefix + chosen.Name,
				Kind:       CompletionKindVariable,
				Detail:     chosen.Detail,
				SortText:   rank + chosen.Name,
				InsertText: chosen.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(chosen),
				},
			})
		}
		sortCompletionItems(items)
		return items
	}

	// 3.5 Word reference / explicit word completions (~... or ^...)
	if strings.HasPrefix(wordPrefix, "~") || strings.HasPrefix(wordPrefix, "^") {
		sigil := wordPrefix[:1]
		var items []CompletionItem
		seen := make(map[string]bool)
		for _, defs := range s.index.ScopedWords {
			for _, cw := range defs {
				k := lint.NormalizeKey(cw.Name)
				if seen[k] {
					continue
				}
				seen[k] = true
				rank := "1_"
				if cw.Scope == fileScope || strings.HasPrefix(cw.Scope, fileScope+"@") {
					rank = "0_"
				}
				items = append(items, CompletionItem{
					Label:      sigil + cw.Name,
					Kind:       CompletionKindFunction,
					Detail:     cw.Detail,
					SortText:   rank + cw.Name,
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
	var items []CompletionItem
	trimmed := strings.TrimSpace(line)
	if isScriptOrConditionLine(trimmed) {
		for _, w := range lint.BuiltInWords {
			items = append(items, CompletionItem{
				Label:      w.Name,
				Kind:       CompletionKindKeyword,
				Detail:     w.Signature + " (" + w.Category + ")",
				SortText:   "1_" + w.Name,
				InsertText: w.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatWordMarkdown(w, nil),
				},
			})
		}
		seenWords := make(map[string]bool)
		for _, defs := range s.index.ScopedWords {
			for _, cw := range defs {
				k := lint.NormalizeKey(cw.Name)
				if seenWords[k] {
					continue
				}
				seenWords[k] = true
				rank := "0_"
				if cw.Scope != fileScope && !strings.HasPrefix(cw.Scope, fileScope+"@") {
					rank = "0b_"
				}
				items = append(items, CompletionItem{
					Label:      cw.Name,
					Kind:       CompletionKindFunction,
					Detail:     cw.Detail,
					SortText:   rank + cw.Name,
					InsertText: cw.Name,
					Documentation: &MarkupContent{
						Kind:  "markdown",
						Value: formatSymbolMarkdown(cw),
					},
				})
			}
		}
		for _, cw := range s.index.Words {
			k := lint.NormalizeKey(cw.Name)
			if seenWords[k] {
				continue
			}
			items = append(items, CompletionItem{
				Label:      cw.Name,
				Kind:       CompletionKindFunction,
				Detail:     cw.Detail,
				SortText:   "0b_" + cw.Name,
				InsertText: cw.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(cw),
				},
			})
		}
	} else if trimmedBefore == "" {
		// 5. Block snippets at the beginning of a line
		items = append(items, blockSnippetCompletions()...)
	}

	sortCompletionItems(items)
	return items
}

func (s *Server) roomObjectCompletions(roomScope string) []CompletionItem {
	var items []CompletionItem
	seen := make(map[string]bool)
	for _, defs := range s.index.Objects {
		for _, d := range defs {
			if lint.NormalizeKey(d.Scope) != roomScope {
				continue
			}
			k := lint.NormalizeKey(d.Name)
			if seen[k] {
				continue
			}
			seen[k] = true
			items = append(items, CompletionItem{
				Label:      "@" + d.Name,
				Kind:       CompletionKindClass,
				Detail:     d.Detail,
				SortText:   "0_" + d.Name,
				InsertText: d.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(d),
				},
			})
		}
	}
	sortCompletionItems(items)
	return items
}

func (s *Server) scopedVarCompletions(targetScope, labelPrefix string) []CompletionItem {
	var items []CompletionItem
	seen := make(map[string]bool)
	normTarget := lint.NormalizeKey(targetScope)
	for _, defs := range s.index.Variables {
		for _, d := range defs {
			if lint.NormalizeKey(d.Scope) != normTarget {
				continue
			}
			k := lint.NormalizeKey(d.Name)
			if seen[k] {
				continue
			}
			seen[k] = true
			items = append(items, CompletionItem{
				Label:      labelPrefix + "$" + d.Name,
				Kind:       CompletionKindVariable,
				Detail:     d.Detail,
				SortText:   "0_" + d.Name,
				InsertText: d.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(d),
				},
			})
		}
	}
	sortCompletionItems(items)
	return items
}

func (s *Server) objectVarCompletions(fileScope, objNorm string) []CompletionItem {
	var items []CompletionItem
	seen := make(map[string]bool)
	normFileScope := lint.NormalizeKey(fileScope)
	for _, defs := range s.index.Variables {
		for _, d := range defs {
			ds := lint.NormalizeKey(d.Scope)
			if ds != "@"+objNorm && ds != normFileScope+"@"+objNorm && !strings.HasSuffix(ds, "@"+objNorm) {
				continue
			}
			k := lint.NormalizeKey(d.Name)
			if seen[k] {
				continue
			}
			seen[k] = true
			items = append(items, CompletionItem{
				Label:      "$" + d.Name,
				Kind:       CompletionKindVariable,
				Detail:     d.Detail,
				SortText:   "0_" + d.Name,
				InsertText: d.Name,
				Documentation: &MarkupContent{
					Kind:  "markdown",
					Value: formatSymbolMarkdown(d),
				},
			})
		}
	}
	sortCompletionItems(items)
	return items
}

func isHiddenRoomAllowed(prefixSlice string) bool {
	fields := strings.Fields(prefixSlice)
	// Strip the current `#...` token being completed so we inspect the preceding token.
	if len(fields) > 0 && strings.HasPrefix(fields[len(fields)-1], "#") {
		fields = fields[:len(fields)-1]
	}
	if len(fields) == 0 {
		return false
	}
	prev := strings.ToLower(fields[len(fields)-1])
	if prev == "goto" {
		return false
	}
	return true
}

func isObjectInheritanceContext(prefixSlice string) bool {
	trimmed := strings.TrimSpace(prefixSlice)
	if !strings.HasPrefix(trimmed, "@") {
		return false
	}
	lt := strings.LastIndex(trimmed, "<")
	if lt == -1 {
		return false
	}
	// Ensure we are right after `<` (possibly typing parent name)
	after := strings.TrimSpace(trimmed[lt+1:])
	return !strings.Contains(after, " ")
}

func tagCompletions(prefix string) []CompletionItem {
	var items []CompletionItem
	// Presentation / style tags from tagreg
	for _, color := range tagreg.Palette {
		fg := color
		if color == "default" {
			fg = "color_default"
		}
		items = append(items,
			CompletionItem{
				Label:            "<# " + fg + " #>",
				Kind:             CompletionKindProperty,
				Detail:           "Foreground color style tag",
				SortText:         "0_" + fg,
				FilterText:       fg,
				InsertText:       fg + " #>",
				InsertTextFormat: InsertTextFormatPlainText,
			},
			CompletionItem{
				Label:            "<# bg_" + color + " #>",
				Kind:             CompletionKindProperty,
				Detail:           "Background color style tag",
				SortText:         "1_bg_" + color,
				FilterText:       "bg_" + color,
				InsertText:       "bg_" + color + " #>",
				InsertTextFormat: InsertTextFormatPlainText,
			},
		)
	}
	for _, attr := range []string{"bold", "italic", "reverse", "fixed", "style_reset"} {
		items = append(items, CompletionItem{
			Label:            "<# " + attr + " #>",
			Kind:             CompletionKindProperty,
			Detail:           "Text style tag",
			SortText:         "0_" + attr,
			FilterText:       attr,
			InsertText:       attr + " #>",
			InsertTextFormat: InsertTextFormatPlainText,
		})
	}
	// Web/media host tags
	mediaTags := []struct {
		label, detail, snippet string
	}{
		{"<# show_canvas #>", "Show web canvas (width height)", "show_canvas ${1:640} ${2:360} #>"},
		{"<# hide_canvas #>", "Hide web canvas", "hide_canvas #>"},
		{"<# clear_canvas #>", "Clear web canvas with color", "clear_canvas ${1:#000000} #>"},
		{"<# image #>", "Draw image on canvas (path x y)", "image ${1:images/scene.png} ${2:0} ${3:0} #>"},
		{"<# play_music #>", "Play looping background music", "play_music ${1:audio/theme.mp3} #>"},
		{"<# stop_music #>", "Stop background music", "stop_music #>"},
		{"<# play_sound #>", "Play one-shot sound effect", "play_sound ${1:audio/sfx.mp3} #>"},
	}
	for _, mt := range mediaTags {
		items = append(items, CompletionItem{
			Label:            mt.label,
			Kind:             CompletionKindSnippet,
			Detail:           mt.detail,
			SortText:         "2_" + mt.label,
			FilterText:       mt.label,
			InsertText:       mt.snippet,
			InsertTextFormat: InsertTextFormatSnippet,
		})
	}
	_ = prefix
	sortCompletionItems(items)
	return items
}

func ifTestDirectiveCompletions() []CompletionItem {
	directives := []struct {
		label, detail, snippet string
	}{
		{"TEST", "Start a story test case", "TEST ${1:test_name}\n    INPUT ${2:look}\n    EXPECT ${3:expected text}"},
		{"INPUT", "Send player command input", "INPUT ${1:command}"},
		{"EXPECT", "Assert substring appears in output", "EXPECT ${1:expected text}"},
		{"EXPECT_NOT", "Assert substring does not appear in output", "EXPECT_NOT ${1:forbidden text}"},
		{"OUTPUT", "Assert exact output block", "OUTPUT ${1:text}"},
		{"ROOM", "Assert current room", "ROOM #${1:_main}"},
	}
	items := make([]CompletionItem, 0, len(directives))
	for _, d := range directives {
		items = append(items, CompletionItem{
			Label:            d.label,
			Kind:             CompletionKindKeyword,
			Detail:           d.detail,
			SortText:         "0_" + d.label,
			InsertText:       d.snippet,
			InsertTextFormat: InsertTextFormatSnippet,
		})
	}
	return items
}

func blockSnippetCompletions() []CompletionItem {
	return []CompletionItem{
		{
			Label:            "@ object",
			Kind:             CompletionKindSnippet,
			Detail:           "Define an object block",
			SortText:         "3_obj",
			InsertText:       "@ ${1:name}\n    ${2:Description.}\n    ! ${3:examine}\n        ${4:You inspect it.}",
			InsertTextFormat: InsertTextFormatSnippet,
		},
		{
			Label:            "! command",
			Kind:             CompletionKindSnippet,
			Detail:           "Define a player command",
			SortText:         "3_cmd",
			InsertText:       "! ${1:verb}\n    ${2:You do the thing.}",
			InsertTextFormat: InsertTextFormatSnippet,
		},
		{
			Label:            "? if / else",
			Kind:             CompletionKindSnippet,
			Detail:           "Conditional block",
			SortText:         "3_if",
			InsertText:       "? ${1:= 1 $flag}\n    ${2:True branch.}\n~\n    ${3:Else branch.}",
			InsertTextFormat: InsertTextFormatSnippet,
		},
		{
			Label:            "> choice menu",
			Kind:             CompletionKindSnippet,
			Detail:           "Multiple-choice prompt",
			SortText:         "3_choice",
			InsertText:       "> ${1:What do you do?}\n    0 ${2:Option A}\n        ${3:Result A.}\n    0 ${4:Option B}\n        ${5:Result B.}",
			InsertTextFormat: InsertTextFormatSnippet,
		},
		{
			Label:            "^ custom word",
			Kind:             CompletionKindSnippet,
			Detail:           "Define a reusable custom word",
			SortText:         "3_word",
			InsertText:       "^ ${1:word_name} ${2:&arg}\n    ; ${3:print &arg}",
			InsertTextFormat: InsertTextFormatSnippet,
		},
		{
			Label:            ": goto #room",
			Kind:             CompletionKindSnippet,
			Detail:           "Move player to another room",
			SortText:         "3_goto",
			InsertText:       ": goto #${1:room}",
			InsertTextFormat: InsertTextFormatSnippet,
		},
	}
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

	// 0. Command alias hover on `! verb ...`
	if tokens[0].Value == "!" && target.StartCol > tokens[0].StartCol {
		if group, ok := s.index.Aliases[lint.NormalizeKey(word)]; ok && len(group) > 1 {
			return &Hover{
				Contents: MarkupContent{
					Kind:  "markdown",
					Value: fmt.Sprintf("### Command Alias `%s`\n\nSynonyms from `aliases.if`: `%s`", word, strings.Join(group, "`, `")),
				},
				Range: rng,
			}
		}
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
			md := formatSymbolMarkdown(r)
			graph := s.index.BuildRoomGraph()
			for _, node := range graph.Nodes {
				if lint.NormalizeKey(node.Name) == lint.NormalizeKey(roomName) {
					md += fmt.Sprintf("\n\n*Connections:* %d incoming, %d outgoing · %d object(s) · %d command(s)",
						len(node.Incoming), len(node.Outgoing), node.ObjectCount, node.CommandCount)
					break
				}
			}
			return &Hover{
				Contents: MarkupContent{
					Kind:  "markdown",
					Value: md,
				},
				Range: rng,
			}
		}
	}

	// 5. Object reference (@object, @@object, or object name on `@ Name < Parent`)
	objCandidate := strings.TrimPrefix(strings.TrimPrefix(cleanWord, "@@"), "@")
	if strings.HasPrefix(cleanWord, "@") || (tokens[0].Value == "@" && len(tokens) >= 2) {
		if idx := strings.Index(objCandidate, "$"); idx != -1 {
			objCandidate = objCandidate[:idx]
		}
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

	if isIfTestFile(filePath) {
		return parseIfTestSymbols(content)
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
	if isScriptOrConditionLine(strings.TrimSpace(line)) {
		return lint.TokenizeScriptLine(line)
	}
	return lint.TokenizeLine(line)
}

func sortCompletionItems(items []CompletionItem) {
	sort.Slice(items, func(i, j int) bool {
		si := items[i].SortText
		if si == "" {
			si = items[i].Label
		}
		sj := items[j].SortText
		if sj == "" {
			sj = items[j].Label
		}
		if si != sj {
			return si < sj
		}
		return items[i].Label < items[j].Label
	})
}
