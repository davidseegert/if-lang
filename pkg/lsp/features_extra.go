package lsp

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/lint"
)

// Semantic token legend indices.
var semanticTokenTypes = []string{
	"namespace", // 0: #room
	"class",     // 1: @object
	"function",  // 2: custom ^ word
	"keyword",   // 3: built-in word / control keyword
	"variable",  // 4: local / temp variable ($var, &var)
	"property",  // 5: global / shared variable ($$var, $*)
	"macro",     // 6: <# ... #> tags
	"string",    // 7: string literal
	"number",    // 8: numeric literal
	"comment",   // 9: ' comment
	"operator",  // 10: prefix operators (?, ~, %, !, >, :, ;)
}

var semanticTokenModifiers = []string{
	"declaration",    // bit 0 (1)
	"readonly",       // bit 1 (2)
	"defaultLibrary", // bit 2 (4)
}

const (
	semTypeNamespace = 0
	semTypeClass     = 1
	semTypeFunction  = 2
	semTypeKeyword   = 3
	semTypeVariable  = 4
	semTypeProperty  = 5
	semTypeMacro     = 6
	semTypeString    = 7
	semTypeNumber    = 8
	semTypeComment   = 9
	semTypeOperator  = 10

	semModDeclaration    = 1 << 0
	semModReadonly       = 1 << 1
	semModDefaultLibrary = 1 << 2
)

// symbolAtPosition resolves the symbol (kind, name, span) under the cursor using lint.CollectFileReferences.
func (s *Server) symbolAtPosition(filePath, content string, pos Position) *lint.Reference {
	refs := s.index.CollectFileReferences(filePath, content)
	for i := range refs {
		r := &refs[i]
		if r.Location.Line == pos.Line && pos.Character >= r.Location.StartCol && pos.Character <= r.Location.EndCol {
			return r
		}
	}
	return nil
}

// onReferences handles `textDocument/references`.
func (s *Server) onReferences(params ReferenceParams) []Location {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}

	target := s.symbolAtPosition(filePath, content, params.Position)
	if target == nil {
		return nil
	}

	refs := s.index.FindReferences(target.Kind, target.Name, params.Context.IncludeDeclaration)
	locs := make([]Location, 0, len(refs))
	for _, r := range refs {
		locs = append(locs, symbolToLSPLocation(r.Location))
	}
	return locs
}

// onPrepareRename handles `textDocument/prepareRename`.
func (s *Server) onPrepareRename(params TextDocumentPositionParams) *PrepareRenameResult {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}

	target := s.symbolAtPosition(filePath, content, params.Position)
	if target == nil {
		return nil
	}
	// Disallow renaming read-only system variables or lifecycle callbacks
	if target.Kind == lint.SymbolVariable && strings.HasPrefix(target.NormName, "_") {
		if _, isSys := lint.SystemVars["$"+target.NormName]; isSys {
			return nil
		}
	}
	if target.Kind == lint.SymbolWord && (ir.ValidCallbackNames[target.NormName] || target.NormName == "_enter" || target.NormName == "_exit") {
		return nil
	}

	return &PrepareRenameResult{
		Range: Range{
			Start: Position{Line: target.Location.Line, Character: target.Location.StartCol},
			End:   Position{Line: target.Location.Line, Character: target.Location.EndCol},
		},
		Placeholder: target.Name,
	}
}

// onRename handles `textDocument/rename`.
func (s *Server) onRename(params RenameParams) *WorkspaceEdit {
	filePath := URIToPath(params.TextDocument.URI)
	newName := strings.TrimSpace(params.NewName)
	newName = strings.TrimLeft(newName, "#@$&^~")
	if newName == "" || strings.ContainsAny(newName, " \t\r\n") {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}

	target := s.symbolAtPosition(filePath, content, params.Position)
	if target == nil {
		return nil
	}
	if target.Kind == lint.SymbolVariable && strings.HasPrefix(target.NormName, "_") {
		if _, isSys := lint.SystemVars["$"+target.NormName]; isSys {
			return nil
		}
	}

	refs := s.index.FindReferences(target.Kind, target.Name, true)
	if len(refs) == 0 {
		return nil
	}

	// Group edits per URI
	byURI := make(map[string][]TextEdit)
	var uris []string
	for _, r := range refs {
		uri := PathToURI(r.Location.File)
		if _, exists := byURI[uri]; !exists {
			uris = append(uris, uri)
		}
		byURI[uri] = append(byURI[uri], TextEdit{
			Range: Range{
				Start: Position{Line: r.Location.Line, Character: r.Location.StartCol},
				End:   Position{Line: r.Location.Line, Character: r.Location.EndCol},
			},
			NewText: newName,
		})
	}
	sort.Strings(uris)

	// If renaming a #room, also include a RenameFile operation in documentChanges
	if target.Kind == lint.SymbolRoom {
		var docChanges []any
		for _, uri := range uris {
			docChanges = append(docChanges, TextDocumentEdit{
				TextDocument: OptionalVersionedTextDocumentIdentifier{URI: uri, Version: nil},
				Edits:        byURI[uri],
			})
		}
		if roomSym, ok := s.index.Rooms[target.NormName]; ok && roomSym.Location.File != "" {
			oldURI := PathToURI(roomSym.Location.File)
			newPath := filepath.Join(s.index.GameDir, "rooms", filepath.FromSlash(newName)+".if")
			newURI := PathToURI(newPath)
			if oldURI != newURI {
				docChanges = append(docChanges, RenameFile{
					Kind:   "rename",
					OldURI: oldURI,
					NewURI: newURI,
				})
			}
		}
		return &WorkspaceEdit{DocumentChanges: docChanges}
	}

	return &WorkspaceEdit{Changes: byURI}
}

// onCodeAction handles `textDocument/codeAction` (quick fixes).
func (s *Server) onCodeAction(params CodeActionParams) []CodeAction {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}
	lines := strings.Split(content, "\n")

	var actions []CodeAction
	for _, diag := range params.Context.Diagnostics {
		tokenText := extractRangeText(lines, diag.Range)
		switch diag.Code {
		case "undefined-variable":
			varName := strings.TrimLeft(strings.TrimPrefix(tokenText, ".."), "$&")
			if idx := strings.LastIndex(varName, "$"); idx != -1 {
				varName = varName[idx+1:]
			}
			if varName != "" {
				// Quick fix 1: Declare in current file (top of file)
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Declare '$ %s 0' in this file", varName),
					Kind:        "quickfix",
					Diagnostics: []Diagnostic{diag},
					IsPreferred: true,
					Edit: &WorkspaceEdit{
						Changes: map[string][]TextEdit{
							params.TextDocument.URI: {{
								Range:   Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: 0, Character: 0}},
								NewText: fmt.Sprintf("$ %s 0\n", varName),
							}},
						},
					},
				})
				// Quick fix 2: Declare in variables.if
				if s.index.GameDir != "" {
					varsPath := filepath.Join(s.index.GameDir, "variables.if")
					varsURI := PathToURI(varsPath)
					if lint.FileExists(varsPath) {
						vContent, _ := s.index.ReadFile(varsPath)
						vLines := strings.Split(vContent, "\n")
						insertLine := len(vLines)
						prefix := ""
						if len(vContent) > 0 && !strings.HasSuffix(vContent, "\n") {
							prefix = "\n"
						}
						actions = append(actions, CodeAction{
							Title:       fmt.Sprintf("Declare '$ %s 0' in variables.if", varName),
							Kind:        "quickfix",
							Diagnostics: []Diagnostic{diag},
							Edit: &WorkspaceEdit{
								Changes: map[string][]TextEdit{
									varsURI: {{
										Range:   Range{Start: Position{Line: insertLine, Character: 0}, End: Position{Line: insertLine, Character: 0}},
										NewText: fmt.Sprintf("%s$ %s 0\n", prefix, varName),
									}},
								},
							},
						})
					} else {
						actions = append(actions, CodeAction{
							Title:       fmt.Sprintf("Create variables.if and declare '$ %s 0'", varName),
							Kind:        "quickfix",
							Diagnostics: []Diagnostic{diag},
							Edit: &WorkspaceEdit{
								DocumentChanges: []any{
									CreateFile{Kind: "create", URI: varsURI, Options: &CreateFileOptions{IgnoreIfExists: true}},
									TextDocumentEdit{
										TextDocument: OptionalVersionedTextDocumentIdentifier{URI: varsURI},
										Edits: []TextEdit{{
											Range:   Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: 0, Character: 0}},
											NewText: fmt.Sprintf("$ %s 0\n", varName),
										}},
									},
								},
							},
						})
					}
				}
				// Quick fix 3: Fuzzy typo suggestions
				var candidates []string
				for _, defs := range s.index.Variables {
					if len(defs) > 0 {
						candidates = append(candidates, defs[0].Name)
					}
				}
				sigil := "$"
				if strings.HasPrefix(tokenText, "$$") {
					sigil = "$$"
				} else if strings.HasPrefix(tokenText, "&") {
					sigil = "&"
				}
				for _, sug := range lint.SuggestSimilar(varName, candidates, 2) {
					actions = append(actions, CodeAction{
						Title:       fmt.Sprintf("Replace with '%s%s'", sigil, sug),
						Kind:        "quickfix",
						Diagnostics: []Diagnostic{diag},
						Edit: &WorkspaceEdit{
							Changes: map[string][]TextEdit{
								params.TextDocument.URI: {{
									Range:   diag.Range,
									NewText: sigil + sug,
								}},
							},
						},
					})
				}
			}

		case "missing-room":
			roomName := strings.TrimPrefix(tokenText, "#")
			if roomName != "" && s.index.GameDir != "" {
				roomPath := filepath.Join(s.index.GameDir, "rooms", filepath.FromSlash(roomName)+".if")
				roomURI := PathToURI(roomPath)
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Create room 'rooms/%s.if'", roomName),
					Kind:        "quickfix",
					Diagnostics: []Diagnostic{diag},
					IsPreferred: true,
					Edit: &WorkspaceEdit{
						DocumentChanges: []any{
							CreateFile{Kind: "create", URI: roomURI, Options: &CreateFileOptions{IgnoreIfExists: true}},
							TextDocumentEdit{
								TextDocument: OptionalVersionedTextDocumentIdentifier{URI: roomURI},
								Edits: []TextEdit{{
									Range:   Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: 0, Character: 0}},
									NewText: fmt.Sprintf("' Room: %s\nYou enter %s.\n", roomName, roomName),
								}},
							},
						},
					},
				})
				var candidates []string
				for _, r := range s.index.Rooms {
					candidates = append(candidates, r.Name)
				}
				for _, sug := range lint.SuggestSimilar(roomName, candidates, 2) {
					actions = append(actions, CodeAction{
						Title:       fmt.Sprintf("Replace with '#%s'", sug),
						Kind:        "quickfix",
						Diagnostics: []Diagnostic{diag},
						Edit: &WorkspaceEdit{
							Changes: map[string][]TextEdit{
								params.TextDocument.URI: {{
									Range:   diag.Range,
									NewText: "#" + sug,
								}},
							},
						},
					})
				}
			}

		case "missing-object", "unknown-parent-object":
			sigil := ""
			objName := tokenText
			if strings.HasPrefix(tokenText, "@@") {
				sigil = "@@"
				objName = tokenText[2:]
			} else if strings.HasPrefix(tokenText, "@") {
				sigil = "@"
				objName = tokenText[1:]
			}
			var candidates []string
			for _, defs := range s.index.Objects {
				if len(defs) > 0 {
					candidates = append(candidates, defs[0].Name)
				}
			}
			for _, sug := range lint.SuggestSimilar(objName, candidates, 2) {
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Replace with '%s%s'", sigil, sug),
					Kind:        "quickfix",
					Diagnostics: []Diagnostic{diag},
					IsPreferred: true,
					Edit: &WorkspaceEdit{
						Changes: map[string][]TextEdit{
							params.TextDocument.URI: {{
								Range:   diag.Range,
								NewText: sigil + sug,
							}},
						},
					},
				})
			}

		case "unknown-word":
			wordName := strings.TrimLeft(tokenText, "^~")
			norm := lint.NormalizeKey(wordName)
			// If it matches a known room/object/variable, offer adding the missing sigil
			if _, ok := s.index.Rooms[norm]; ok {
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Add room sigil '#%s'", wordName),
					Kind:        "quickfix",
					Diagnostics: []Diagnostic{diag},
					IsPreferred: true,
					Edit: &WorkspaceEdit{Changes: map[string][]TextEdit{
						params.TextDocument.URI: {{Range: diag.Range, NewText: "#" + wordName}},
					}},
				})
			} else if defs := s.index.Objects[norm]; len(defs) > 0 {
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Add object sigil '@%s'", wordName),
					Kind:        "quickfix",
					Diagnostics: []Diagnostic{diag},
					IsPreferred: true,
					Edit: &WorkspaceEdit{Changes: map[string][]TextEdit{
						params.TextDocument.URI: {{Range: diag.Range, NewText: "@" + wordName}},
					}},
				})
			} else if defs := s.index.Variables[norm]; len(defs) > 0 {
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Add variable sigil '$%s'", wordName),
					Kind:        "quickfix",
					Diagnostics: []Diagnostic{diag},
					IsPreferred: true,
					Edit: &WorkspaceEdit{Changes: map[string][]TextEdit{
						params.TextDocument.URI: {{Range: diag.Range, NewText: "$" + wordName}},
					}},
				})
			}
			var candidates []string
			for name := range lint.BuiltInWords {
				candidates = append(candidates, name)
			}
			for _, cw := range s.index.Words {
				candidates = append(candidates, cw.Name)
			}
			for _, sug := range lint.SuggestSimilar(wordName, candidates, 2) {
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Replace with '%s'", sug),
					Kind:        "quickfix",
					Diagnostics: []Diagnostic{diag},
					Edit: &WorkspaceEdit{Changes: map[string][]TextEdit{
						params.TextDocument.URI: {{Range: diag.Range, NewText: sug}},
					}},
				})
			}
		}
	}

	return actions
}

func extractRangeText(lines []string, r Range) string {
	if r.Start.Line < 0 || r.Start.Line >= len(lines) {
		return ""
	}
	line := lines[r.Start.Line]
	start := r.Start.Character
	end := r.End.Character
	if start < 0 {
		start = 0
	}
	if end > len(line) {
		end = len(line)
	}
	if start >= end {
		return ""
	}
	return line[start:end]
}

// onSignatureHelp handles `textDocument/signatureHelp` for built-in and custom words.
func (s *Server) onSignatureHelp(params SignatureHelpParams) *SignatureHelp {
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
	trimmed := strings.TrimSpace(line)
	if !isScriptOrConditionLine(trimmed) {
		return nil
	}
	col := params.Position.Character
	if col > len(line) {
		col = len(line)
	}
	beforeCursor := line[:col]
	tokens := lint.TokenizeScriptLine(beforeCursor)
	if len(tokens) < 2 {
		return nil
	}

	// Scan backwards from cursor to find the nearest callable built-in or custom word.
	trailingSpace := len(beforeCursor) > 0 && (beforeCursor[len(beforeCursor)-1] == ' ' || beforeCursor[len(beforeCursor)-1] == '\t')
	for i := len(tokens) - 1; i >= 1; i-- {
		w := tokens[i].Value
		argsAfter := len(tokens) - 1 - i
		if trailingSpace {
			argsAfter++
		}
		// 1. Built-in word
		if info, ok := lint.BuiltInWords[w]; ok {
			paramsList := parseSignatureParams(info.Signature)
			if len(paramsList) == 0 {
				continue
			}
			active := argsAfter - 1
			if active < 0 {
				active = 0
			}
			if active >= len(paramsList) {
				active = len(paramsList) - 1
			}
			paramInfos := make([]ParameterInformation, 0, len(paramsList))
			for _, p := range paramsList {
				paramInfos = append(paramInfos, ParameterInformation{Label: p})
			}
			label := fmt.Sprintf("%s %s", info.Name, info.Signature)
			return &SignatureHelp{
				Signatures: []SignatureInformation{{
					Label: label,
					Documentation: &MarkupContent{
						Kind:  "markdown",
						Value: info.Description,
					},
					Parameters: paramInfos,
				}},
				ActiveSignature: 0,
				ActiveParameter: active,
			}
		}
		// 2. Custom ^ word
		cwName := strings.TrimLeft(w, "^~")
		if pt, ok := ir.ParseWordCallTarget(w); ok {
			cwName = pt.WordName
		}
		if defs := s.index.ScopedWords[lint.NormalizeKey(cwName)]; len(defs) > 0 {
			cw := defs[0]
			if len(cw.Params) == 0 && !cw.Variadic {
				continue
			}
			paramInfos := make([]ParameterInformation, 0, len(cw.Params)+1)
			labelParts := []string{cw.Name}
			for _, p := range cw.Params {
				paramInfos = append(paramInfos, ParameterInformation{Label: p.Raw})
				labelParts = append(labelParts, p.Raw)
			}
			if cw.Variadic {
				paramInfos = append(paramInfos, ParameterInformation{Label: "..."})
				labelParts = append(labelParts, "...")
			}
			active := argsAfter - 1
			if active < 0 {
				active = 0
			}
			if active >= len(paramInfos) {
				active = len(paramInfos) - 1
			}
			return &SignatureHelp{
				Signatures: []SignatureInformation{{
					Label: strings.Join(labelParts, " "),
					Documentation: &MarkupContent{
						Kind:  "markdown",
						Value: cw.Documentation,
					},
					Parameters: paramInfos,
				}},
				ActiveSignature: 0,
				ActiveParameter: active,
			}
		}
	}
	return nil
}

func parseSignatureParams(sig string) []string {
	lhs := sig
	if idx := strings.Index(sig, "→"); idx != -1 {
		lhs = strings.TrimSpace(sig[:idx])
	}
	if lhs == "" || lhs == "(void)" {
		return nil
	}
	return strings.Fields(lhs)
}

// onInlayHint handles `textDocument/inlayHint`.
// Shows subtle inline parameter labels for custom word arguments and non-commutative RPN ops (`set`, `-`, `/`, `mod`, `object_move`).
func (s *Server) onInlayHint(params InlayHintParams) []InlayHint {
	filePath := URIToPath(params.TextDocument.URI)
	if isIfTestFile(filePath) {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}
	lines := strings.Split(content, "\n")
	startLine := params.Range.Start.Line
	endLine := params.Range.End.Line
	if startLine < 0 {
		startLine = 0
	}
	if endLine >= len(lines) {
		endLine = len(lines) - 1
	}

	var hints []InlayHint
	for lineIdx := startLine; lineIdx <= endLine; lineIdx++ {
		line := lines[lineIdx]
		trimmed := strings.TrimSpace(line)
		if !isScriptOrConditionLine(trimmed) {
			continue
		}
		tokens := lint.TokenizeScriptLine(line)
		for i := 1; i < len(tokens); i++ {
			w := tokens[i].Value
			switch w {
			case "-":
				if i+2 < len(tokens) {
					hints = append(hints,
						InlayHint{Position: Position{Line: lineIdx, Character: tokens[i+1].StartCol}, Label: "sub:", Kind: InlayHintKindParameter, PaddingRight: true, Tooltip: "Subtrahend (computes right - left)"},
						InlayHint{Position: Position{Line: lineIdx, Character: tokens[i+2].StartCol}, Label: "from:", Kind: InlayHintKindParameter, PaddingRight: true, Tooltip: "Minuend (computes right - left)"},
					)
				}
			case "object_move":
				if i+2 < len(tokens) {
					hints = append(hints,
						InlayHint{Position: Position{Line: lineIdx, Character: tokens[i+1].StartCol}, Label: "obj:", Kind: InlayHintKindParameter, PaddingRight: true},
						InlayHint{Position: Position{Line: lineIdx, Character: tokens[i+2].StartCol}, Label: "to:", Kind: InlayHintKindParameter, PaddingRight: true},
					)
				}
			default:
				cwName := strings.TrimLeft(w, "^")
				if pt, ok := ir.ParseWordCallTarget(w); ok {
					cwName = pt.WordName
				}
				if defs := s.index.ScopedWords[lint.NormalizeKey(cwName)]; len(defs) > 0 && len(defs[0].Params) > 0 {
					for pi, p := range defs[0].Params {
						argIdx := i + 1 + pi
						if argIdx >= len(tokens) {
							break
						}
						if tokens[argIdx].Value == "(" || tokens[argIdx].Value == ")" {
							break
						}
						hints = append(hints, InlayHint{
							Position:     Position{Line: lineIdx, Character: tokens[argIdx].StartCol},
							Label:        p.VarName + ":",
							Kind:         InlayHintKindParameter,
							PaddingRight: true,
							Tooltip:      fmt.Sprintf("Parameter %s of ^ %s", p.Raw, defs[0].Name),
						})
					}
				}
			}
		}
	}
	return hints
}

// onSemanticTokensFull handles `textDocument/semanticTokens/full`.
func (s *Server) onSemanticTokensFull(params SemanticTokensParams) SemanticTokens {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return SemanticTokens{Data: []uint32{}}
	}

	type semTok struct {
		line, col, length int
		tokType, mods     uint32
	}
	var toks []semTok
	add := func(line, col, length int, tokType, mods uint32) {
		if length <= 0 || col < 0 {
			return
		}
		toks = append(toks, semTok{line: line, col: col, length: length, tokType: tokType, mods: mods})
	}

	lines := strings.Split(content, "\n")
	for lineIdx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "'") {
			cCol := strings.Index(line, "'")
			add(lineIdx, cCol, len(line)-cCol, semTypeComment, 0)
			continue
		}

		// Highlight inline <# ... #> tags anywhere on the line
		searchFrom := 0
		for {
			start := strings.Index(line[searchFrom:], "<#")
			if start == -1 {
				break
			}
			absStart := searchFrom + start
			end := strings.Index(line[absStart+2:], "#>")
			if end == -1 {
				break
			}
			absEnd := absStart + 2 + end + 2
			add(lineIdx, absStart, absEnd-absStart, semTypeMacro, 0)
			searchFrom = absEnd
		}

		if isIfTestFile(filePath) {
			ltoks := lint.TokenizeLine(line)
			if len(ltoks) > 0 {
				switch strings.ToUpper(ltoks[0].Value) {
				case "TEST", "INPUT", "OUTPUT", "EXPECT", "EXPECT_NOT", "ROOM":
					add(lineIdx, ltoks[0].StartCol, ltoks[0].EndCol-ltoks[0].StartCol, semTypeKeyword, semModDefaultLibrary)
				}
			}
			continue
		}

		inScript := isScriptOrConditionLine(trimmed)
		tokens := lineTokensForEditor(line)
		if len(tokens) == 0 {
			continue
		}
		prefix := tokens[0].Value

		switch {
		case strings.HasPrefix(prefix, "^"):
			add(lineIdx, tokens[0].StartCol, 1, semTypeOperator, 0)
			if prefix == "^" && len(tokens) >= 2 {
				add(lineIdx, tokens[1].StartCol, tokens[1].EndCol-tokens[1].StartCol, semTypeFunction, semModDeclaration)
			} else if len(prefix) > 1 {
				add(lineIdx, tokens[0].StartCol+1, len(prefix)-1, semTypeFunction, semModDeclaration)
			}
			continue
		case prefix == "@" || prefix == "@*":
			add(lineIdx, tokens[0].StartCol, len(prefix), semTypeOperator, 0)
			if len(tokens) >= 2 {
				add(lineIdx, tokens[1].StartCol, tokens[1].EndCol-tokens[1].StartCol, semTypeClass, semModDeclaration)
			}
			for i := 2; i < len(tokens)-1; i++ {
				if tokens[i].Value == "<" {
					add(lineIdx, tokens[i+1].StartCol, tokens[i+1].EndCol-tokens[i+1].StartCol, semTypeClass, 0)
				}
			}
			continue
		case prefix == "$" || prefix == "$*" || prefix == "&":
			add(lineIdx, tokens[0].StartCol, len(prefix), semTypeOperator, 0)
			if len(tokens) >= 2 {
				tt := uint32(semTypeVariable)
				if prefix == "$*" {
					tt = semTypeProperty
				}
				add(lineIdx, tokens[1].StartCol, tokens[1].EndCol-tokens[1].StartCol, tt, semModDeclaration)
			}
			continue
		case prefix == "!" || prefix == ">":
			add(lineIdx, tokens[0].StartCol, len(prefix), semTypeOperator, 0)
			continue
		case inScript:
			add(lineIdx, tokens[0].StartCol, len(prefix), semTypeOperator, 0)
		}

		startIdx := 0
		if inScript {
			startIdx = 1
		}
		for i := startIdx; i < len(tokens); i++ {
			tok := tokens[i]
			raw := tok.Value
			if raw == "" || raw == "(" || raw == ")" || raw == ".." {
				continue
			}
			// Skip tokens overlapping <# ... #>
			if strings.HasPrefix(raw, "<#") || strings.HasSuffix(raw, "#>") {
				continue
			}
			if strings.HasPrefix(raw, "\"") && strings.HasSuffix(raw, "\"") {
				add(lineIdx, tok.StartCol, len(raw), semTypeString, 0)
				continue
			}
			if inScript {
				if _, err := strconv.ParseFloat(raw, 64); err == nil {
					add(lineIdx, tok.StartCol, len(raw), semTypeNumber, 0)
					continue
				}
				if raw == "true" || raw == "false" {
					add(lineIdx, tok.StartCol, len(raw), semTypeKeyword, semModDefaultLibrary)
					continue
				}
				if _, ok := lint.BuiltInWords[raw]; ok {
					add(lineIdx, tok.StartCol, len(raw), semTypeKeyword, semModDefaultLibrary)
					continue
				}
			}

			clean := strings.TrimPrefix(raw, "..")
			offset := len(raw) - len(clean)
			sc := tok.StartCol + offset

			if strings.HasPrefix(clean, "#") && !strings.ContainsAny(clean, "@$^") {
				add(lineIdx, sc, len(clean), semTypeNamespace, 0)
			} else if strings.HasPrefix(clean, "@") && !strings.ContainsAny(clean, "$^") {
				add(lineIdx, sc, len(clean), semTypeClass, 0)
			} else if strings.HasPrefix(clean, "$$") {
				add(lineIdx, sc, len(clean), semTypeProperty, 0)
			} else if strings.HasPrefix(clean, "$") {
				var mods uint32
				if sys, ok := lint.SystemVars[clean]; ok && sys.ReadOnly {
					mods |= semModReadonly | semModDefaultLibrary
				}
				add(lineIdx, sc, len(clean), semTypeVariable, mods)
			} else if strings.HasPrefix(clean, "&") {
				add(lineIdx, sc, len(clean), semTypeVariable, 0)
			} else if inScript {
				if _, ok := ir.ParseWordCallTarget(clean); ok {
					add(lineIdx, sc, len(clean), semTypeFunction, 0)
				} else if _, ok := ir.ParseWordRefTarget(clean); ok {
					add(lineIdx, sc, len(clean), semTypeFunction, 0)
				} else if _, ok := s.index.Words[lint.NormalizeKey(clean)]; ok || len(s.index.ScopedWords[lint.NormalizeKey(clean)]) > 0 {
					add(lineIdx, sc, len(clean), semTypeFunction, 0)
				}
			}
		}
	}

	sort.Slice(toks, func(i, j int) bool {
		if toks[i].line != toks[j].line {
			return toks[i].line < toks[j].line
		}
		return toks[i].col < toks[j].col
	})

	data := make([]uint32, 0, len(toks)*5)
	prevLine, prevCol := 0, 0
	for _, t := range toks {
		if t.line == prevLine && t.col < prevCol {
			continue // skip overlapping token
		}
		deltaLine := t.line - prevLine
		deltaCol := t.col
		if deltaLine == 0 {
			deltaCol = t.col - prevCol
		}
		data = append(data, uint32(deltaLine), uint32(deltaCol), uint32(t.length), t.tokType, t.mods)
		prevLine = t.line
		prevCol = t.col
	}
	return SemanticTokens{Data: data}
}

// onWorkspaceSymbol handles `workspace/symbol` (Cmd+T project-wide jump).
func (s *Server) onWorkspaceSymbol(params WorkspaceSymbolParams) []SymbolInformation {
	query := lint.NormalizeKey(strings.TrimSpace(params.Query))

	s.mu.Lock()
	defer s.mu.Unlock()

	var out []SymbolInformation
	matches := func(name string) bool {
		if query == "" {
			return true
		}
		return strings.Contains(lint.NormalizeKey(name), query)
	}

	for _, r := range s.index.Rooms {
		if matches("#"+r.Name) || matches(r.Name) {
			out = append(out, SymbolInformation{
				Name:          "#" + r.Name,
				Kind:          LSPSymbolFile,
				Location:      symbolToLSPLocation(r.Location),
				ContainerName: "rooms",
			})
		}
	}
	for _, defs := range s.index.Objects {
		for _, d := range defs {
			if matches("@"+d.Name) || matches(d.Name) {
				out = append(out, SymbolInformation{
					Name:          "@" + d.Name,
					Kind:          LSPSymbolClass,
					Location:      symbolToLSPLocation(d.Location),
					ContainerName: d.Scope,
				})
			}
		}
	}
	for _, defs := range s.index.ScopedWords {
		for _, d := range defs {
			if matches("^"+d.Name) || matches(d.Name) {
				out = append(out, SymbolInformation{
					Name:          "^ " + d.Name,
					Kind:          LSPSymbolFunction,
					Location:      symbolToLSPLocation(d.Location),
					ContainerName: d.Scope,
				})
			}
		}
	}
	for _, defs := range s.index.Variables {
		for _, d := range defs {
			if matches("$"+d.Name) || matches(d.Name) {
				out = append(out, SymbolInformation{
					Name:          "$" + d.Name,
					Kind:          LSPSymbolVariable,
					Location:      symbolToLSPLocation(d.Location),
					ContainerName: d.Scope,
				})
			}
		}
	}
	for _, cmd := range s.index.Commands {
		if matches("!"+cmd.Name) || matches(cmd.Name) {
			out = append(out, SymbolInformation{
				Name:          "! " + cmd.Name,
				Kind:          LSPSymbolEvent,
				Location:      symbolToLSPLocation(cmd.Location),
				ContainerName: cmd.Scope,
			})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Location.URI < out[j].Location.URI
	})
	return out
}

// onFormatting handles `textDocument/formatting`.
// Preserves logical block nesting levels while normalizing tabs/spaces and trimming trailing whitespace.
func (s *Server) onFormatting(params DocumentFormattingParams) []TextEdit {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	content, err := s.index.ReadFile(filePath)
	s.mu.Unlock()
	if err != nil {
		return nil
	}

	tabSize := params.Options.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	indentUnit := strings.Repeat(" ", tabSize)
	if !params.Options.InsertSpaces {
		indentUnit = "\t"
	}

	lines := strings.Split(content, "\n")
	var indentStack []int
	formatted := make([]string, len(lines))

	for i, line := range lines {
		trimmedRight := strings.TrimRight(line, " \t")
		if trimmedRight == "" {
			formatted[i] = ""
			continue
		}
		// Measure visual indentation
		rawIndent := 0
		bodyStart := 0
		for idx, r := range trimmedRight {
			if r == ' ' {
				rawIndent++
				bodyStart = idx + 1
			} else if r == '\t' {
				rawIndent += tabSize
				bodyStart = idx + 1
			} else {
				break
			}
		}
		body := trimmedRight[bodyStart:]
		if rawIndent == 0 {
			indentStack = indentStack[:0]
			formatted[i] = body
			continue
		}
		for len(indentStack) > 0 && rawIndent < indentStack[len(indentStack)-1] {
			indentStack = indentStack[:len(indentStack)-1]
		}
		if len(indentStack) == 0 || rawIndent > indentStack[len(indentStack)-1] {
			indentStack = append(indentStack, rawIndent)
		}
		level := len(indentStack)
		formatted[i] = strings.Repeat(indentUnit, level) + body
	}

	newText := strings.Join(formatted, "\n")
	if newText == content {
		return nil
	}
	lastLine := len(lines) - 1
	lastCol := len(lines[lastLine])
	return []TextEdit{{
		Range: Range{
			Start: Position{Line: 0, Character: 0},
			End:   Position{Line: lastLine, Character: lastCol},
		},
		NewText: newText,
	}}
}

// onFoldingRange handles `textDocument/foldingRange`.
// Computes indentation-based folding ranges for @, !, ^, ?, ~, %, >, and TEST blocks.
func (s *Server) onFoldingRange(params FoldingRangeParams) []FoldingRange {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	content, err := s.index.ReadFile(filePath)
	s.mu.Unlock()
	if err != nil {
		return nil
	}

	lines := strings.Split(content, "\n")
	var ranges []FoldingRange

	isBlockHeader := func(trimmed string) bool {
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			return false
		}
		if isIfTestFile(filePath) {
			return strings.HasPrefix(strings.ToUpper(trimmed), "TEST ")
		}
		c := trimmed[0]
		return c == '@' || c == '!' || c == '^' || c == '?' || c == '~' || c == '%' || c == '>'
	}

	leadingIndent := func(line string) int {
		n := 0
		for _, r := range line {
			if r == ' ' || r == '\t' {
				n++
			} else {
				break
			}
		}
		return n
	}

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if !isBlockHeader(trimmed) {
			continue
		}
		baseIndent := leadingIndent(lines[i])
		endLine := i
		for j := i + 1; j < len(lines); j++ {
			jt := strings.TrimSpace(lines[j])
			if jt == "" {
				continue
			}
			jIndent := leadingIndent(lines[j])
			if isIfTestFile(filePath) {
				if strings.HasPrefix(strings.ToUpper(jt), "TEST ") {
					break
				}
				endLine = j
				continue
			}
			if jIndent <= baseIndent {
				break
			}
			endLine = j
		}
		if endLine > i {
			ranges = append(ranges, FoldingRange{
				StartLine: i,
				EndLine:   endLine,
				Kind:      "region",
			})
		}
	}

	return ranges
}

// onCodeLens handles `textDocument/codeLens`.
// Provides room reachability lenses, reference counts on objects/words, and "Run test" lenses on .iftest files.
func (s *Server) onCodeLens(params CodeLensParams) []CodeLens {
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := s.index.ReadFile(filePath)
	if err != nil {
		return nil
	}

	var lenses []CodeLens

	// 1. .iftest "Run test" lenses
	if isIfTestFile(filePath) {
		lines := strings.Split(content, "\n")
		for i, line := range lines {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(strings.ToUpper(t), "TEST ") {
				testName := strings.TrimSpace(t[5:])
				lenses = append(lenses, CodeLens{
					Range: Range{Start: Position{Line: i, Character: 0}, End: Position{Line: i, Character: len(line)}},
					Command: &Command{
						Title:     "▶ Run .iftest",
						Command:   "if.runTestFile",
						Arguments: []any{filePath, testName},
					},
				})
			}
		}
		return lenses
	}

	// 2. Room file top-of-file reachability & map lens
	if roomName := s.index.RoomNameForFile(filePath); roomName != "" {
		graph := s.index.BuildRoomGraph()
		roomNorm := lint.NormalizeKey(roomName)
		for _, node := range graph.Nodes {
			if lint.NormalizeKey(node.Name) != roomNorm {
				continue
			}
			var title string
			if node.Start {
				title = fmt.Sprintf("★ Start room · %d outgoing", len(node.Outgoing))
			} else if len(node.Incoming) > 0 {
				seenFrom := make(map[string]bool)
				var froms []string
				for _, e := range node.Incoming {
					if !seenFrom[e.From] {
						seenFrom[e.From] = true
						froms = append(froms, "#"+e.From)
					}
				}
				sort.Strings(froms)
				title = fmt.Sprintf("Reachable from: %s · %d outgoing", strings.Join(froms, ", "), len(node.Outgoing))
			} else if node.Reachable {
				title = fmt.Sprintf("Reachable (global goto) · %d outgoing", len(node.Outgoing))
			} else {
				title = "⚠ Unreachable room"
			}
			lenses = append(lenses, CodeLens{
				Range: Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: 0, Character: 0}},
				Command: &Command{
					Title:   title,
					Command: "if.showRoomGraph",
				},
			})
			break
		}
	}

	// 3. Reference counts on object (@) and custom word (^) declarations in this file
	allRefs := s.index.CollectAllReferences()
	usageCounts := make(map[string]int)
	for _, r := range allRefs {
		if !r.IsDefinition {
			usageCounts[string(r.Kind)+":"+r.NormName]++
		}
	}

	fileRefs := s.index.CollectFileReferences(filePath, content)
	seenLine := make(map[int]bool)
	for _, r := range fileRefs {
		if !r.IsDefinition || seenLine[r.Location.Line] {
			continue
		}
		if r.Kind != lint.SymbolObject && r.Kind != lint.SymbolWord {
			continue
		}
		if r.Kind == lint.SymbolWord && (ir.ValidCallbackNames[r.NormName] || r.NormName == "_enter" || r.NormName == "_exit") {
			continue
		}
		seenLine[r.Location.Line] = true
		n := usageCounts[string(r.Kind)+":"+r.NormName]
		label := fmt.Sprintf("%d references", n)
		if n == 1 {
			label = "1 reference"
		}
		lenses = append(lenses, CodeLens{
			Range: Range{
				Start: Position{Line: r.Location.Line, Character: r.Location.StartCol},
				End:   Position{Line: r.Location.Line, Character: r.Location.EndCol},
			},
			Command: &Command{
				Title:     label,
				Command:   "if.showReferences",
				Arguments: []any{params.TextDocument.URI, r.Location.Line, r.Location.StartCol},
			},
		})
	}

	return lenses
}

// RoomGraphNodeResult extends lint.RoomNode with an editor file:// URI.
type RoomGraphNodeResult struct {
	lint.RoomNode
	URI string `json:"uri"`
}

// RoomGraphResult is returned by the custom `if/roomGraph` LSP request.
type RoomGraphResult struct {
	StartRoom string                `json:"startRoom"`
	Nodes     []RoomGraphNodeResult `json:"nodes"`
	Edges     []lint.RoomEdge       `json:"edges"`
}

// onRoomGraph handles custom request `if/roomGraph`.
func (s *Server) onRoomGraph() RoomGraphResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	graph := s.index.BuildRoomGraph()
	nodes := make([]RoomGraphNodeResult, 0, len(graph.Nodes))
	for _, n := range graph.Nodes {
		nodes = append(nodes, RoomGraphNodeResult{
			RoomNode: n,
			URI:      PathToURI(n.File),
		})
	}
	return RoomGraphResult{
		StartRoom: graph.StartRoom,
		Nodes:     nodes,
		Edges:     graph.Edges,
	}
}

// parseIfTestSymbols extracts TEST blocks for DocumentSymbol in .iftest files.
func parseIfTestSymbols(content string) []DocumentSymbol {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var syms []DocumentSymbol
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToUpper(t), "TEST ") {
			name := strings.TrimSpace(t[5:])
			endLine := i
			for j := i + 1; j < len(lines); j++ {
				jt := strings.TrimSpace(lines[j])
				if strings.HasPrefix(strings.ToUpper(jt), "TEST ") {
					break
				}
				if jt != "" {
					endLine = j
				}
			}
			syms = append(syms, DocumentSymbol{
				Name:           "TEST " + name,
				Detail:         "Story Test",
				Kind:           LSPSymbolFunction,
				Range:          Range{Start: Position{Line: i, Character: 0}, End: Position{Line: endLine, Character: len(lines[endLine])}},
				SelectionRange: Range{Start: Position{Line: i, Character: 0}, End: Position{Line: i, Character: len(line)}},
			})
		}
	}
	return syms
}

// validateIfTest performs lightweight structural validation on .iftest files.
func validateIfTest(filePath, content string) []lint.Diagnostic {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var diags []lint.Diagnostic
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "'") {
			continue
		}
		upper := strings.ToUpper(t)
		if upper == "TEST" {
			diags = append(diags, lint.Diagnostic{
				File:     filePath,
				Line:     i,
				StartCol: 0,
				EndCol:   len(line),
				Severity: lint.SeverityError,
				Code:     "empty-test-name",
				Message:  "TEST directive requires a test name.",
			})
		}
	}
	return diags
}
