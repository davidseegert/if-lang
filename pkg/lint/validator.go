package lint

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/lex"
)

// Severity represents diagnostic severity matching LSP DiagnosticSeverity.
type Severity int

const (
	SeverityError       Severity = 1
	SeverityWarning     Severity = 2
	SeverityInformation Severity = 3
	SeverityHint        Severity = 4
)

func (s Severity) String() string {
	switch s {
	case SeverityError:
		return "ERROR"
	case SeverityWarning:
		return "WARN"
	case SeverityInformation:
		return "INFO"
	default:
		return "HINT"
	}
}

// Diagnostic represents a source-aware lint issue in a .if file.
type Diagnostic struct {
	File     string   `json:"file"`
	Line     int      `json:"line"`     // 0-indexed line
	StartCol int      `json:"startCol"` // 0-indexed start column
	EndCol   int      `json:"endCol"`   // 0-indexed end column
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Message  string   `json:"message"`
}

// ValidateWorkspace validates all .if files in the indexed game directory.
func (idx *Index) ValidateWorkspace() ([]Diagnostic, error) {
	if err := idx.Rebuild(); err != nil {
		return nil, err
	}

	var allDiags []Diagnostic
	seenFiles := make(map[string]bool)

	_ = filepath.WalkDir(idx.GameDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !strings.HasSuffix(d.Name(), ".if") {
			return nil
		}
		absPath, err := filepath.Abs(path)
		if err != nil {
			absPath = path
		}
		seenFiles[absPath] = true
		content, err := idx.ReadFile(absPath)
		if err != nil {
			return nil
		}
		diags := idx.ValidateDocument(absPath, content)
		allDiags = append(allDiags, diags...)
		return nil
	})

	// Also validate any open overlay files outside the walk
	for path, content := range idx.Overlays {
		if !seenFiles[path] && strings.HasSuffix(path, ".if") {
			diags := idx.ValidateDocument(path, content)
			allDiags = append(allDiags, diags...)
		}
	}

	sort.Slice(allDiags, func(i, j int) bool {
		if allDiags[i].File != allDiags[j].File {
			return allDiags[i].File < allDiags[j].File
		}
		if allDiags[i].Line != allDiags[j].Line {
			return allDiags[i].Line < allDiags[j].Line
		}
		return allDiags[i].StartCol < allDiags[j].StartCol
	})

	return allDiags, nil
}

// ValidateDocument validates a single .if file's content against the workspace Index.
func (idx *Index) ValidateDocument(filePath, content string) []Diagnostic {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	var diags []Diagnostic

	baseName := strings.ToLower(filepath.Base(filePath))
	slashPath := filepath.ToSlash(filePath)
	isAliasesFile := baseName == "aliases.if" || strings.Contains(slashPath, "/aliases/")
	isIgnoreFile := baseName == "ignore.if" || strings.Contains(slashPath, "/ignore/")
	if isAliasesFile || isIgnoreFile {
		return diags
	}

	// Collect local objects, local variables, and local ^ words declared in this file
	localObjects := make(map[string]bool)
	localVars := make(map[string]bool)
	localWords := make(map[string]bool)
	localWordParamCounts := make(map[string]int)
	isWordsFile := baseName == "words.if" || strings.Contains(slashPath, "/words/")
	isRoomFile := strings.Contains(slashPath, "/rooms/")
	for _, line := range lines {
		tokens := TokenizeLine(line)
		if len(tokens) == 0 {
			continue
		}
		if strings.HasPrefix(tokens[0].Value, "^") {
			tokVals := make([]string, len(tokens))
			for ti, tok := range tokens {
				tokVals[ti] = tok.Value
			}
			wn, wParams, _, _, _ := ir.ParseWordHeader(tokVals)
			if wn != "" {
				wNorm := NormalizeKey(wn)
				if (isWordsFile && ir.ValidCallbackNames[wNorm]) || (isRoomFile && (wNorm == "_enter" || wNorm == "_exit")) {
					continue
				}
				localWords[wNorm] = true
				if _, exists := localWordParamCounts[wNorm]; !exists {
					localWordParamCounts[wNorm] = len(wParams)
				} else if localWordParamCounts[wNorm] != len(wParams) {
					localWordParamCounts[wNorm] = -1
				}
			}
			continue
		}
		switch tokens[0].Value {
		case "@", "@*":
			if len(tokens) >= 2 {
				name, joined, _ := parseObjectHeaderNames(tokens)
				if name != "" {
					localObjects[NormalizeKey(name)] = true
				}
				if joined != "" {
					localObjects[NormalizeKey(joined)] = true
				}
			}
		case "$", "$*", "&":
			if len(tokens) >= 2 {
				clean := strings.TrimPrefix(strings.TrimPrefix(tokens[1].Value, "$"), "&")
				localVars[NormalizeKey(clean)] = true
			}
		case "!":
			for _, tok := range tokens[1:] {
				for _, part := range commandTokenParts(tok) {
					if strings.HasPrefix(part.Value, "<") && strings.HasSuffix(part.Value, ">") && strings.Contains(part.Value, "$") {
						inner := part.Value[1 : len(part.Value)-1]
						if pieces := strings.SplitN(inner, "$", 2); len(pieces) == 2 && pieces[1] != "" {
							localVars[NormalizeKey(pieces[1])] = true
						}
					}
				}
			}
		case ":", ";":
			for i := 1; i < len(tokens); i++ {
				if tokens[i].Value == "set" && i+1 < len(tokens) {
					if isTempVarRef(tokens[i+1].Value) {
						if clean := cleanVarToken(tokens[i+1].Value); clean != "" {
							localVars[NormalizeKey(clean)] = true
						}
					}
				}
			}
		default:
			if strings.HasPrefix(tokens[0].Value, "&") && len(tokens[0].Value) > 1 {
				localVars[NormalizeKey(tokens[0].Value[1:])] = true
			} else if strings.HasPrefix(tokens[0].Value, "%") && len(tokens[0].Value) > 1 {
				localVars[NormalizeKey(tokens[0].Value[1:])] = true
			}
		}
	}

	// Track active `?` conditional indentations for `~` validation
	activeIfIndents := make(map[int]bool)
	seenWordsInScope := make(map[string]bool)
	seenVarsInScope := make(map[string]bool) // "<scope>::<var>" -> isShared
	currentObjScope := ""
	currentObjIndent := -1
	currentObjShared := false
	currentCmdIndent := -1
	currentWordIndent := -1
	var currentWordParams map[string]bool
	effectiveLocalVars := func() map[string]bool {
		if len(currentWordParams) == 0 {
			return localVars
		}
		merged := make(map[string]bool, len(localVars)+len(currentWordParams))
		for k, v := range localVars {
			merged[k] = v
		}
		for k, v := range currentWordParams {
			merged[k] = v
		}
		return merged
	}
	type choiceScope struct {
		headerIndent int
		optIndent    int
	}
	var choiceStack []choiceScope

	for lineIdx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}

		indent := countLeadingWhitespace(line)
		// Clear deeper conditional states when indentation decreases
		for k := range activeIfIndents {
			if k > indent {
				delete(activeIfIndents, k)
			}
		}
		for len(choiceStack) > 0 && indent <= choiceStack[len(choiceStack)-1].headerIndent {
			choiceStack = choiceStack[:len(choiceStack)-1]
		}

		tokens := TokenizeLine(line)
		if len(tokens) == 0 {
			continue
		}

		prefix := tokens[0].Value

		if currentObjScope != "" && indent <= currentObjIndent && prefix != "@" && prefix != "@*" {
			currentObjScope = ""
			currentObjIndent = -1
			currentObjShared = false
		}
		if currentCmdIndent >= 0 && indent <= currentCmdIndent && prefix != "!" {
			currentCmdIndent = -1
		}
		if currentWordIndent >= 0 && indent <= currentWordIndent {
			currentWordIndent = -1
			currentWordParams = nil
		}

		if prefix != "?" && prefix != "~" {
			delete(activeIfIndents, indent)
		}

		if len(choiceStack) > 0 && prefix != ">" {
			top := &choiceStack[len(choiceStack)-1]
			if top.optIndent == -1 && indent > top.headerIndent {
				top.optIndent = indent
			}
			if indent == top.optIndent {
				keyTok := tokens[0]
				if strings.HasPrefix(keyTok.Value, "0.") {
					if autoNum, _ := ir.ParseChoiceKey(keyTok.Value); !autoNum {
						// Allow purely numeric decimal keys such as "0.5", reject malformed "0." or "0.bad.id"
						afterDot := keyTok.Value[2:]
						allDigits := len(afterDot) > 0
						for i := 0; i < len(afterDot); i++ {
							if afterDot[i] < '0' || afterDot[i] > '9' {
								allDigits = false
								break
							}
						}
						if !allDigits {
							diags = append(diags, Diagnostic{
								File:     filePath,
								Line:     lineIdx,
								StartCol: keyTok.StartCol,
								EndCol:   keyTok.EndCol,
								Severity: SeverityError,
								Code:     "invalid-choice-key",
								Message:  fmt.Sprintf("Invalid auto-numbered choice key %q; expected 0.<id> starting with a letter or '_' and containing only letters, digits, '_' or '-'.", keyTok.Value),
							})
						}
					}
				}
				for ti := 1; ti < len(tokens); ti++ {
					if tokens[ti].Value == "?" {
						if ti+1 >= len(tokens) {
							diags = append(diags, Diagnostic{
								File:     filePath,
								Line:     lineIdx,
								StartCol: tokens[ti].StartCol,
								EndCol:   tokens[ti].EndCol,
								Severity: SeverityError,
								Code:     "empty-condition",
								Message:  "Choice option conditional '?' is missing a condition expression.",
							})
						} else {
							offset := tokens[ti].EndCol
							condToks := TokenizeScriptLine(line[offset:])
							for ci := range condToks {
								condToks[ci].StartCol += offset
								condToks[ci].EndCol += offset
							}
							diags = append(diags, idx.validateScriptTokens(filePath, lineIdx, "?", condToks, localObjects, effectiveLocalVars(), localWords, localWordParamCounts)...)
						}
						break
					}
				}
			}
		}

		if strings.HasPrefix(prefix, "^") {
			tokVals := make([]string, len(tokens))
			for ti, tok := range tokens {
				tokVals[ti] = tok.Value
			}
			wordName, params, variadic, invalidParams, dupParams := ir.ParseWordHeader(tokVals)
			if wordName == "" {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[0].StartCol,
					EndCol:   tokens[0].EndCol,
					Severity: SeverityError,
					Code:     "empty-word-def",
					Message:  "Word definition '^' is missing a word name.",
				})
				continue
			}
			wTok := tokens[0]
			if prefix == "^" && len(tokens) >= 2 {
				wTok = tokens[1]
			}
			if strings.Contains(wordName, ":") {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: wTok.StartCol,
					EndCol:   wTok.EndCol,
					Severity: SeverityError,
					Code:     "reserved-colon-identifier",
					Message:  fmt.Sprintf("Word name '%s' cannot contain ':' (reserved).", wordName),
				})
			}
			wNorm := NormalizeKey(wordName)
			isCallback := isWordsFile && strings.HasPrefix(wNorm, "_")
			isRoomLifecycle := isRoomFile && (wNorm == "_enter" || wNorm == "_exit")
			if isCallback {
				if !ir.ValidCallbackNames[wNorm] {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: wTok.StartCol,
						EndCol:   wTok.EndCol,
						Severity: SeverityWarning,
						Code:     "unknown-callback",
						Message:  fmt.Sprintf("Unknown callback hook '^ %s' (expected lifecycle hook such as _load, _before_input, _after_input, etc.).", wTok.Value),
					})
				}
			} else if !isRoomLifecycle {
				if _, isBuiltin := BuiltInWords[wNorm]; isBuiltin {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: wTok.StartCol,
						EndCol:   wTok.EndCol,
						Severity: SeverityError,
						Code:     "builtin-word-override",
						Message:  fmt.Sprintf("Cannot define custom word '^ %s': conflicts with built-in word.", wTok.Value),
					})
				}
			}
			scopeKey := currentObjScope + ":" + wNorm
			if seenWordsInScope[scopeKey] {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: wTok.StartCol,
					EndCol:   wTok.EndCol,
					Severity: SeverityError,
					Code:     "duplicate-word-def",
					Message:  fmt.Sprintf("Duplicate word definition '^ %s' in the same scope.", wTok.Value),
				})
			}
			seenWordsInScope[scopeKey] = true

			if (isCallback || isRoomLifecycle) && (len(params) > 0 || variadic || len(invalidParams) > 0 || len(dupParams) > 0) {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: wTok.StartCol,
					EndCol:   tokens[len(tokens)-1].EndCol,
					Severity: SeverityError,
					Code:     "callback-params",
					Message:  fmt.Sprintf("Lifecycle hook '^ %s' cannot declare input variables.", wordName),
				})
			} else {
				paramStartIdx := 1
				if prefix == "^" {
					paramStartIdx = 2
				}
				seenEllipsis := false
				seenP := make(map[string]bool)
				for _, ptok := range tokens[paramStartIdx:] {
					if strings.HasPrefix(ptok.Value, "'") {
						break
					}
					if seenEllipsis {
						diags = append(diags, Diagnostic{
							File:     filePath,
							Line:     lineIdx,
							StartCol: ptok.StartCol,
							EndCol:   ptok.EndCol,
							Severity: SeverityError,
							Code:     "invalid-word-param",
							Message:  fmt.Sprintf("Unexpected token '%s' after variadic '...'; '...' must be the last input on word '^ %s'.", ptok.Value, wordName),
						})
						continue
					}
					if ptok.Value == "..." {
						seenEllipsis = true
						continue
					}
					p, ok := ir.ParseWordParam(ptok.Value)
					if !ok {
						diags = append(diags, Diagnostic{
							File:     filePath,
							Line:     lineIdx,
							StartCol: ptok.StartCol,
							EndCol:   ptok.EndCol,
							Severity: SeverityError,
							Code:     "invalid-word-param",
							Message:  fmt.Sprintf("Invalid word input variable '%s' (expected '&name', '<type&name>', or trailing '...').", ptok.Value),
						})
						continue
					}
					if seenP[p.VarName] {
						diags = append(diags, Diagnostic{
							File:     filePath,
							Line:     lineIdx,
							StartCol: ptok.StartCol,
							EndCol:   ptok.EndCol,
							Severity: SeverityError,
							Code:     "duplicate-word-param",
							Message:  fmt.Sprintf("Duplicate input variable '&%s' on word '^ %s'.", p.VarName, wordName),
						})
						continue
					}
					seenP[p.VarName] = true
				}
			}

			if len(params) > 0 {
				currentWordIndent = indent
				currentWordParams = make(map[string]bool, len(params))
				for _, p := range params {
					currentWordParams[NormalizeKey(p.VarName)] = true
				}
			}
			continue
		}

		switch prefix {
		case "@", "@*":
			if len(tokens) < 2 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[0].StartCol,
					EndCol:   tokens[0].EndCol,
					Severity: SeverityError,
					Code:     "empty-object-def",
					Message:  "Object definition '" + prefix + "' is missing an object name.",
				})
				continue
			}
			objN, _ := parseObjectHeader(tokens)
			if strings.Contains(objN, ":") {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[1].StartCol,
					EndCol:   tokens[1].EndCol,
					Severity: SeverityError,
					Code:     "reserved-colon-identifier",
					Message:  fmt.Sprintf("Object name '%s' cannot contain ':' (reserved).", objN),
				})
			}
			if currentObjScope == "" || indent != currentObjIndent {
				currentObjScope = NormalizeKey(objN)
				currentObjIndent = indent
				currentObjShared = prefix == "@*"
			} else if prefix == "@*" {
				currentObjShared = true
			}
			// Check inheritance `< Parent`
			for i := 2; i < len(tokens); i++ {
				if tokens[i].Value == "<" {
					if i+1 >= len(tokens) {
						diags = append(diags, Diagnostic{
							File:     filePath,
							Line:     lineIdx,
							StartCol: tokens[i].StartCol,
							EndCol:   tokens[i].EndCol,
							Severity: SeverityError,
							Code:     "missing-parent-object",
							Message:  "Inheritance operator '<' is missing a parent object name.",
						})
					} else {
						parentTok := tokens[i+1]
						if !idx.hasGlobalObject(parentTok.Value) {
							diags = append(diags, Diagnostic{
								File:     filePath,
								Line:     lineIdx,
								StartCol: parentTok.StartCol,
								EndCol:   parentTok.EndCol,
								Severity: SeverityWarning,
								Code:     "unknown-parent-object",
								Message:  fmt.Sprintf("Parent object template '%s' not found in objects/.", parentTok.Value),
							})
						}
					}
				}
			}

		case "!":
			currentCmdIndent = indent
			if len(tokens) < 2 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[0].StartCol,
					EndCol:   tokens[0].EndCol,
					Severity: SeverityWarning,
					Code:     "empty-command-def",
					Message:  "Command definition '!' has no trigger words.",
				})
				continue
			}
			// Validate placeholders like <number$amount:1..100> or <word&item>, and object refs (@obj / @@obj / #room@obj)
			for _, tok := range tokens[1:] {
				for _, part := range commandTokenParts(tok) {
					if _, anonymous := ir.AnonymousPlaceholderType(part.Value); anonymous {
						// Anonymous placeholder; no variable binding to validate.
						continue
					}
					if strings.HasPrefix(part.Value, "<") && strings.HasSuffix(part.Value, ">") {
						if _, ok := ir.ParsePlaceholderSpec(part.Value); !ok {
							inner := part.Value[1 : len(part.Value)-1]
							varIdx := strings.IndexAny(inner, "$&")
							if varIdx <= 0 || varIdx >= len(inner)-1 {
								diags = append(diags, Diagnostic{
									File:     filePath,
									Line:     lineIdx,
									StartCol: part.StartCol,
									EndCol:   part.EndCol,
									Severity: SeverityError,
									Code:     "invalid-placeholder",
									Message:  fmt.Sprintf("Invalid command parameter placeholder '%s' (expected <type$var[:min..max]> or <type&var[:min..max]>).", part.Value),
								})
							} else {
								rawType := strings.ToLower(inner[:varIdx])
								if rawType != "number" && rawType != "float" && rawType != "word" && rawType != "object" && rawType != "text" && rawType != "password" {
									diags = append(diags, Diagnostic{
										File:     filePath,
										Line:     lineIdx,
										StartCol: part.StartCol,
										EndCol:   part.EndCol,
										Severity: SeverityWarning,
										Code:     "unknown-placeholder-type",
										Message:  fmt.Sprintf("Unsupported placeholder type '%s' in '%s' (supported types: 'number', 'float', 'word', 'object', 'text', 'password').", rawType, part.Value),
									})
								} else {
									diags = append(diags, Diagnostic{
										File:     filePath,
										Line:     lineIdx,
										StartCol: part.StartCol,
										EndCol:   part.EndCol,
										Severity: SeverityError,
										Code:     "invalid-placeholder",
										Message:  fmt.Sprintf("Invalid command parameter placeholder '%s' (expected <type$var[:min..max]> or <type&var[:min..max]>).", part.Value),
									})
								}
							}
						}
					} else if isValidObjectRefSyntax(part.Value) {
						diags = append(diags, idx.validateObjectToken(filePath, lineIdx, part, localObjects)...)
					}
				}
			}

		case "$", "$*":
			isSharedDecl := prefix == "$*"
			if len(tokens) < 3 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[0].StartCol,
					EndCol:   tokens[len(tokens)-1].EndCol,
					Severity: SeverityError,
					Code:     "invalid-variable-decl",
					Message:  "Variable declaration requires a name and an initial value (e.g. '" + prefix + " score 0').",
				})
				continue
			}
			varName := strings.TrimPrefix(tokens[1].Value, "$")
			if strings.Contains(varName, ":") {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[1].StartCol,
					EndCol:   tokens[1].EndCol,
					Severity: SeverityError,
					Code:     "reserved-colon-identifier",
					Message:  fmt.Sprintf("Variable name '%s' cannot contain ':' (reserved).", varName),
				})
			}
			varNorm := NormalizeKey(varName)
			declScope := currentObjScope
			if declScope == "" {
				declScope = "__file__"
			}
			scopeVarKey := declScope + "::" + varNorm
			if isSharedDecl {
				if isReservedSharedSysVar(varNorm) {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: tokens[1].StartCol,
						EndCol:   tokens[1].EndCol,
						Severity: SeverityError,
						Code:     "reserved-shared-variable",
						Message:  fmt.Sprintf("System variable '$%s' cannot be declared shared with '$*'.", varName),
					})
				}
				if currentCmdIndent >= 0 && indent > currentCmdIndent {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: tokens[0].StartCol,
						EndCol:   tokens[0].EndCol,
						Severity: SeverityError,
						Code:     "shared-var-in-command",
						Message:  "Shared variable declarations ('$*') must appear at top level of variables.if, a room, or an object — not inside a '!' command.",
					})
				}
				if currentObjScope != "" && indent > currentObjIndent && currentObjShared {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: tokens[0].StartCol,
						EndCol:   tokens[0].EndCol,
						Severity: SeverityWarning,
						Code:     "redundant-shared-in-shared-object",
						Message:  fmt.Sprintf("Variables inside shared object '@* %s' are already shared; plain '$' suffices.", currentObjScope),
					})
				}
			}
			if prevShared, exists := seenVarsInScope[scopeVarKey]; exists && prevShared != isSharedDecl {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[1].StartCol,
					EndCol:   tokens[1].EndCol,
					Severity: SeverityError,
					Code:     "duplicate-shared-personal-var",
					Message:  fmt.Sprintf("Variable '$%s' cannot be declared both personal ('$') and shared ('$*') in the same scope.", varName),
				})
			} else {
				seenVarsInScope[scopeVarKey] = isSharedDecl
			}
			// Warn if this declaration shadows a variable of opposite sharing mode in an outer scope
			effectiveShared := isSharedDecl || (currentObjScope != "" && indent > currentObjIndent && currentObjShared)
			if defs := idx.Variables[varNorm]; len(defs) > 0 && currentCmdIndent == -1 {
				for _, d := range defs {
					if d.Location.File == filePath && d.Location.Line == lineIdx {
						continue
					}
					if d.Scope == "global" && d.Shared != effectiveShared {
						diags = append(diags, Diagnostic{
							File:     filePath,
							Line:     lineIdx,
							StartCol: tokens[1].StartCol,
							EndCol:   tokens[1].EndCol,
							Severity: SeverityWarning,
							Code:     "shared-shadowing",
							Message:  fmt.Sprintf("Variable '$%s' shadows a %s global variable of the same name.", varName, sharedLabel(d.Shared)),
						})
						break
					}
				}
			}
			// If value is a room reference `#room`, object reference `@obj`/`#room@obj`, or word ref `~word`, validate it exists
			valTok := tokens[2]
			if isRoomRef(valTok.Value) {
				diags = append(diags, idx.validateRoomToken(filePath, lineIdx, valTok)...)
			} else if isValidObjectRefSyntax(valTok.Value) {
				diags = append(diags, idx.validateObjectToken(filePath, lineIdx, valTok, localObjects)...)
			} else if pt, ok := ir.ParseWordRefTarget(valTok.Value); ok {
				diags = append(diags, idx.validateWordTargetToken(filePath, lineIdx, valTok, pt, localObjects, localWords, true)...)
			}

		case "&":
			if len(tokens) >= 2 {
				tName := strings.TrimPrefix(tokens[1].Value, "&")
				if strings.Contains(tName, ":") {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: tokens[1].StartCol,
						EndCol:   tokens[1].EndCol,
						Severity: SeverityError,
						Code:     "reserved-colon-identifier",
						Message:  fmt.Sprintf("Temp variable name '%s' cannot contain ':' (reserved).", tName),
					})
				}
			}

		case "?":
			activeIfIndents[indent] = true
			if len(tokens) < 2 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[0].StartCol,
					EndCol:   tokens[0].EndCol,
					Severity: SeverityError,
					Code:     "empty-condition",
					Message:  "Conditional '?' is missing a condition expression.",
				})
				continue
			}
			diags = append(diags, idx.validateScriptTokens(filePath, lineIdx, "?", TokenizeScriptLine(line)[1:], localObjects, effectiveLocalVars(), localWords, localWordParamCounts)...)

		case "~":
			if !activeIfIndents[indent] {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tokens[0].StartCol,
					EndCol:   tokens[0].EndCol,
					Severity: SeverityError,
					Code:     "dangling-else",
					Message:  "'~' (else/elseif) has no matching '?' conditional at the same indentation level.",
				})
			}
			if len(tokens) > 1 {
				diags = append(diags, idx.validateScriptTokens(filePath, lineIdx, "~", TokenizeScriptLine(line)[1:], localObjects, effectiveLocalVars(), localWords, localWordParamCounts)...)
			}

		case ":", ";":
			if len(tokens) < 2 {
				continue
			}
			diags = append(diags, idx.validateScriptTokens(filePath, lineIdx, prefix, TokenizeScriptLine(line)[1:], localObjects, effectiveLocalVars(), localWords, localWordParamCounts)...)

		case ">":
			choiceStack = append(choiceStack, choiceScope{headerIndent: indent, optIndent: -1})

		default:
			if strings.HasPrefix(prefix, "%") {
				if len(tokens) < 2 {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: tokens[0].StartCol,
						EndCol:   tokens[0].EndCol,
						Severity: SeverityError,
						Code:     "empty-loop",
						Message:  "Loop '%' is missing a condition or iterator values.",
					})
					continue
				}
				diags = append(diags, idx.validateScriptTokens(filePath, lineIdx, prefix, TokenizeScriptLine(line)[1:], localObjects, effectiveLocalVars(), localWords, localWordParamCounts)...)
			}
		}
	}

	return diags
}

func (idx *Index) customWordArity(word string, pt *ir.ParsedWordTarget, localWords map[string]bool, localWordParamCounts map[string]int) (int, bool) {
	norm := NormalizeKey(word)
	if pt != nil {
		norm = NormalizeKey(pt.WordName)
		if pt.Kind == ir.WordTargetGlobal {
			if cw, ok := idx.Words[norm]; ok {
				return len(cw.Params), true
			}
			return 0, false
		}
		if pt.Kind == ir.WordTargetRoom {
			rNorm := NormalizeKey(pt.Room)
			arity := -1
			for _, d := range idx.ScopedWords[norm] {
				if d.Scope == rNorm {
					if arity == -1 {
						arity = len(d.Params)
					} else if arity != len(d.Params) {
						return 0, false
					}
				}
			}
			if arity >= 0 {
				return arity, true
			}
			return 0, false
		}
		if pt.Kind == ir.WordTargetObject || pt.Kind == ir.WordTargetGlobalObject || pt.Kind == ir.WordTargetRoomObject {
			oNorm := NormalizeKey(pt.Obj)
			rNorm := NormalizeKey(pt.Room)
			arity := -1
			for _, d := range idx.ScopedWords[norm] {
				match := false
				if pt.Kind == ir.WordTargetRoomObject {
					match = d.Scope == rNorm+"@"+oNorm
				} else if pt.Kind == ir.WordTargetGlobalObject {
					match = d.Scope == "@"+oNorm
				} else {
					match = d.Scope == "@"+oNorm || strings.HasSuffix(d.Scope, "@"+oNorm)
				}
				if match {
					if arity == -1 {
						arity = len(d.Params)
					} else if arity != len(d.Params) {
						return 0, false
					}
				}
			}
			if arity >= 0 {
				return arity, true
			}
			return 0, false
		}
	}

	if localWords[norm] {
		if cnt, ok := localWordParamCounts[norm]; ok && cnt >= 0 {
			return cnt, true
		}
		return 0, false
	}

	arity := -1
	for _, d := range idx.ScopedWords[norm] {
		if arity == -1 {
			arity = len(d.Params)
		} else if arity != len(d.Params) {
			return 0, false
		}
	}
	if cw, ok := idx.Words[norm]; ok {
		if arity == -1 {
			arity = len(cw.Params)
		} else if arity != len(cw.Params) {
			return 0, false
		}
	}
	if arity >= 0 {
		return arity, true
	}
	return 0, false
}

func (idx *Index) validateScriptTokens(filePath string, lineIdx int, prefix string, exprTokens []Token, localObjects, localVars, localWords map[string]bool, localWordParamCounts map[string]int) []Diagnostic {
	var diags []Diagnostic

	exprTokens = NormalizeScriptTokens(exprTokens)
	values := make([]string, len(exprTokens))
	for i, tok := range exprTokens {
		values[i] = tok.Value
	}
	if bad := lex.ValidateParens(values); bad != nil {
		tok := exprTokens[bad.Index]
		diags = append(diags, Diagnostic{
			File:     filePath,
			Line:     lineIdx,
			StartCol: tok.StartCol,
			EndCol:   tok.EndCol,
			Severity: SeverityError,
			Code:     "unmatched-paren",
			Message:  fmt.Sprintf("Unmatched '%s' in script expression.", bad.Token),
		})
		return diags
	}

	stackDepth := 0
	dynamicStack := prefix == ";" // `;` preserves caller stack, so initial depth is dynamic
	type lintFrame struct {
		depth   int
		dynamic bool
	}
	var frames []lintFrame

	// Validate tokens right-to-left, matching interpreter execution order
	for i := len(exprTokens) - 1; i >= 0; i-- {
		tok := exprTokens[i]
		word := tok.Value

		// Script own-stack blocks: source ')' opens a frame in execution order;
		// source '(' closes it and splices its results back to the parent.
		if word == ")" {
			frames = append(frames, lintFrame{depth: stackDepth, dynamic: dynamicStack})
			stackDepth = 0
			dynamicStack = false
			continue
		}
		if word == "(" {
			if len(frames) > 0 {
				frame := frames[len(frames)-1]
				frames = frames[:len(frames)-1]
				resDepth := stackDepth
				resDynamic := dynamicStack
				stackDepth = frame.depth
				dynamicStack = frame.dynamic
				if resDynamic || dynamicStack {
					dynamicStack = true
				} else {
					stackDepth += resDepth
				}
			}
			continue
		}

		// 1. Range literal (e.g. 1..5)
		if count, ok := parseRangeCount(word); ok {
			stackDepth += count
			continue
		}

		// 1.5. Word reference (~word, ~^^word, ~@obj^word, ~#room^word)
		if pt, ok := ir.ParseWordRefTarget(word); ok {
			// Skip existence warning if immediately passed to `exists` (intentional check)
			isExistsArg := i > 0 && exprTokens[i-1].Value == "exists"
			if !isExistsArg {
				diags = append(diags, idx.validateWordTargetToken(filePath, lineIdx, tok, pt, localObjects, localWords, true)...)
			}
			stackDepth++
			continue
		}

		// 2. Room reference (#room)
		if isRoomRef(word) {
			diags = append(diags, idx.validateRoomToken(filePath, lineIdx, tok)...)
			stackDepth++
			continue
		}

		// 3. Object reference (@obj, @@obj, #room@obj)
		if isObjectRef(word) {
			diags = append(diags, idx.validateObjectToken(filePath, lineIdx, tok, localObjects)...)
			stackDepth++
			continue
		}

		// 4. Other literals & variable references ($var, $$var, &temp, numbers, strings, booleans)
		if isLiteralOrVarRef(word) {
			if strings.HasPrefix(word, "#") && strings.Contains(word, "$") {
				// #room$var or #room@obj$var -> check room part
				roomPart := strings.SplitN(word, "$", 2)[0]
				if idxAt := strings.Index(roomPart, "@"); idxAt != -1 {
					roomPart = roomPart[:idxAt]
				}
				if isRoomRef(roomPart) {
					roomTok := Token{Value: roomPart, StartCol: tok.StartCol, EndCol: tok.StartCol + len(roomPart)}
					diags = append(diags, idx.validateRoomToken(filePath, lineIdx, roomTok)...)
				}
			}

			// Check for undefined variables:
			// - Temporary variables (&temp) may be created on the fly via `set`.
			// - Persistent variables ($var, $$var, #room$var, @obj$var, ...) must be declared with `$` before reading or writing.
			isSetTarget := i > 0 && exprTokens[i-1].Value == "set"
			if isVarRef(word) || (!isSetTarget && isTempVarRef(word)) {
				cleanVar := cleanVarToken(word)
				if cleanVar != "" && !strings.HasPrefix(cleanVar, "_") {
					normVar := NormalizeKey(cleanVar)
					if !localVars[normVar] && len(idx.Variables[normVar]) == 0 {
						sev := SeverityWarning
						msg := fmt.Sprintf("Variable '%s' is read here, but never defined in the project.", word)
						if isSetTarget {
							sev = SeverityError
							msg = fmt.Sprintf("Persistent variable '%s' must be declared with '$' before assigning via 'set'.", word)
						}
						diags = append(diags, Diagnostic{
							File:     filePath,
							Line:     lineIdx,
							StartCol: tok.StartCol,
							EndCol:   tok.EndCol,
							Severity: sev,
							Code:     "undefined-variable",
							Message:  msg,
						})
					}
				}
			}

			stackDepth++
			continue
		}

		// 5. Built-in Forth word
		if info, ok := BuiltInWords[word]; ok {
			if word == "pick" || word == "and_n" || word == "or_n" {
				if i+1 < len(exprTokens) {
					if cnt, err := strconv.Atoi(exprTokens[i+1].Value); err == nil && cnt > 0 {
						needed := 1 + cnt
						if !dynamicStack && stackDepth < needed {
							diags = append(diags, Diagnostic{
								File:     filePath,
								Line:     lineIdx,
								StartCol: tok.StartCol,
								EndCol:   tok.EndCol,
								Severity: SeverityError,
								Code:     "stack-underflow",
								Message:  fmt.Sprintf("Stack underflow: '%s %d' requires %d item(s) on the stack, but only %d available (evaluated right-to-left).", word, cnt, needed, stackDepth),
							})
							stackDepth = 1
						} else {
							stackDepth = stackDepth - needed + 1
						}
						continue
					}
				}
				dynamicStack = true
				stackDepth = 1
				continue
			}
			if word == "and_all" || word == "or_all" {
				if !dynamicStack && stackDepth < 1 {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: tok.StartCol,
						EndCol:   tok.EndCol,
						Severity: SeverityError,
						Code:     "stack-underflow",
						Message:  fmt.Sprintf("Stack underflow: '%s' requires at least 1 item on the stack (%s), but stack is empty.", word, info.Signature),
					})
				}
				stackDepth = 1
				continue
			}
			if !dynamicStack && stackDepth < info.PopCount {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tok.StartCol,
					EndCol:   tok.EndCol,
					Severity: SeverityError,
					Code:     "stack-underflow",
					Message:  fmt.Sprintf("Stack underflow: '%s' requires %d item(s) on the stack (%s), but only %d available (evaluated right-to-left).", word, info.PopCount, info.Signature, stackDepth),
				})
				stackDepth = 0
			} else {
				stackDepth -= info.PopCount
			}
			if info.PushCount < 0 {
				dynamicStack = true
			} else {
				stackDepth += info.PushCount
			}

			// Extra semantic checks for specific built-in words
			if word == "goto" && i+1 < len(exprTokens) && strings.EqualFold(exprTokens[i+1].Value, "#_hidden") {
				targetTok := exprTokens[i+1]
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: targetTok.StartCol,
					EndCol:   targetTok.EndCol,
					Severity: SeverityError,
					Code:     "invalid-goto-hidden",
					Message:  "Cannot 'goto #_hidden'; '#_hidden' is a sentinel location for hidden objects.",
				})
			}
			if word == "set" && i+1 < len(exprTokens) {
				targetTok := exprTokens[i+1]
				if strings.HasPrefix(targetTok.Value, "$_") || strings.Contains(targetTok.Value, "$_") {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: targetTok.StartCol,
						EndCol:   targetTok.EndCol,
						Severity: SeverityError,
						Code:     "readonly-system-var",
						Message:  fmt.Sprintf("System variable '%s' is read-only and cannot be modified with 'set'.", targetTok.Value),
					})
				} else if !isVarRef(targetTok.Value) && !isTempVarRef(targetTok.Value) {
					diags = append(diags, Diagnostic{
						File:     filePath,
						Line:     lineIdx,
						StartCol: targetTok.StartCol,
						EndCol:   targetTok.EndCol,
						Severity: SeverityWarning,
						Code:     "set-invalid-target",
						Message:  fmt.Sprintf("'set' expects a variable reference ($var or &temp) as its first argument, got '%s'.", targetTok.Value),
					})
				}
			}
			continue
		}

		// 5.5. Explicit custom word call (^word, ^^word, #room^word, @obj^word, @@obj^word, #room@obj^word)
		if pt, ok := ir.ParseWordCallTarget(word); ok {
			diags = append(diags, idx.validateWordTargetToken(filePath, lineIdx, tok, pt, localObjects, localWords, false)...)
			if n, known := idx.customWordArity(pt.WordName, &pt, localWords, localWordParamCounts); known && !dynamicStack && stackDepth < n {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tok.StartCol,
					EndCol:   tok.EndCol,
					Severity: SeverityError,
					Code:     "stack-underflow",
					Message:  fmt.Sprintf("Stack underflow: '%s' requires %d input(s) on the stack, but only %d available (evaluated right-to-left).", word, n, stackDepth),
				})
			}
			stackDepth = 0
			dynamicStack = true
			continue
		}

		// 6. Custom ^ word (global, local file, or inherited/scoped)
		normWordKey := NormalizeKey(word)
		if localWords[normWordKey] || len(idx.ScopedWords[normWordKey]) > 0 {
			if n, known := idx.customWordArity(normWordKey, nil, localWords, localWordParamCounts); known && !dynamicStack && stackDepth < n {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tok.StartCol,
					EndCol:   tok.EndCol,
					Severity: SeverityError,
					Code:     "stack-underflow",
					Message:  fmt.Sprintf("Stack underflow: '%s' requires %d input(s) on the stack, but only %d available (evaluated right-to-left).", word, n, stackDepth),
				})
			}
			stackDepth = 0
			dynamicStack = true
			continue
		}
		if _, ok := idx.Words[normWordKey]; ok {
			if n, known := idx.customWordArity(normWordKey, nil, localWords, localWordParamCounts); known && !dynamicStack && stackDepth < n {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     lineIdx,
					StartCol: tok.StartCol,
					EndCol:   tok.EndCol,
					Severity: SeverityError,
					Code:     "stack-underflow",
					Message:  fmt.Sprintf("Stack underflow: '%s' requires %d input(s) on the stack, but only %d available (evaluated right-to-left).", word, n, stackDepth),
				})
			}
			stackDepth = 0
			dynamicStack = true
			continue
		}

		// 7. Unknown token/word
		msg := fmt.Sprintf("Unknown Forth word '%s' (not a built-in word, custom ^ word, or valid reference).", word)
		normWord := NormalizeKey(word)
		if ir.ValidCallbackNames[normWord] || normWord == "_enter" || normWord == "_exit" {
			msg = fmt.Sprintf("Lifecycle hook '%s' is invoked by the engine and cannot be called directly from scripts.", word)
		} else if localObjects[normWord] || idx.hasObject(word) {
			msg = fmt.Sprintf("Unknown word '%s' — did you mean object '@%s'?", word, word)
		} else if _, ok := idx.Rooms[normWord]; ok {
			msg = fmt.Sprintf("Unknown word '%s' — did you mean room '#%s'?", word, word)
		} else if _, ok := idx.Variables[normWord]; ok {
			msg = fmt.Sprintf("Unknown word '%s' — did you mean variable '$%s'?", word, word)
		}
		diags = append(diags, Diagnostic{
			File:     filePath,
			Line:     lineIdx,
			StartCol: tok.StartCol,
			EndCol:   tok.EndCol,
			Severity: SeverityError,
			Code:     "unknown-word",
			Message:  msg,
		})
		// Prevent cascading stack-underflow errors on the same line
		dynamicStack = true
	}

	return diags
}

func (idx *Index) validateRoomToken(filePath string, lineIdx int, tok Token) []Diagnostic {
	if len(idx.Rooms) == 0 {
		return nil
	}
	raw := tok.Value
	if strings.EqualFold(raw, "#_hidden") {
		return nil
	}
	roomName := strings.TrimPrefix(raw, "#")
	if _, ok := idx.Rooms[NormalizeKey(roomName)]; !ok {
		return []Diagnostic{{
			File:     filePath,
			Line:     lineIdx,
			StartCol: tok.StartCol,
			EndCol:   tok.EndCol,
			Severity: SeverityError,
			Code:     "missing-room",
			Message:  fmt.Sprintf("Room '%s' does not exist (expected rooms/%s.if).", raw, roomName),
		}}
	}
	return nil
}

func (idx *Index) validateObjectToken(filePath string, lineIdx int, tok Token, localObjects map[string]bool) []Diagnostic {
	raw := tok.Value
	if strings.HasPrefix(raw, "#") && strings.Contains(raw, "@") {
		parts := strings.SplitN(raw, "@", 2)
		roomTok := Token{Value: parts[0], StartCol: tok.StartCol, EndCol: tok.StartCol + len(parts[0])}
		diags := idx.validateRoomToken(filePath, lineIdx, roomTok)
		objName := parts[1]
		if !idx.hasObject(objName) {
			diags = append(diags, Diagnostic{
				File:     filePath,
				Line:     lineIdx,
				StartCol: tok.StartCol + len(parts[0]) + 1,
				EndCol:   tok.EndCol,
				Severity: SeverityWarning,
				Code:     "missing-object",
				Message:  fmt.Sprintf("Object '@%s' is not defined in '%s'.", objName, parts[0]),
			})
		}
		return diags
	}

	objName := strings.TrimPrefix(strings.TrimPrefix(raw, "@@"), "@")
	norm := NormalizeKey(objName)
	if norm == "_player" || localObjects[norm] || idx.hasObject(objName) {
		return nil
	}

	if len(idx.Objects) == 0 && len(localObjects) == 0 {
		return nil
	}

	return []Diagnostic{{
		File:     filePath,
		Line:     lineIdx,
		StartCol: tok.StartCol,
		EndCol:   tok.EndCol,
		Severity: SeverityWarning,
		Code:     "missing-object",
		Message:  fmt.Sprintf("Object '%s' is not defined in this room or in objects/.", raw),
	}}
}

func (idx *Index) hasObject(name string) bool {
	defs, ok := idx.Objects[NormalizeKey(name)]
	return ok && len(defs) > 0
}

func (idx *Index) hasGlobalObject(name string) bool {
	defs, ok := idx.Objects[NormalizeKey(name)]
	if !ok {
		return false
	}
	for _, d := range defs {
		if d.Scope == "global" {
			return true
		}
	}
	return true
}

func parseRangeCount(word string) (int, bool) {
	if !strings.Contains(word, "..") {
		return 0, false
	}
	parts := strings.Split(word, "..")
	if len(parts) != 2 {
		return 0, false
	}
	start, err1 := strconv.Atoi(parts[0])
	end, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, false
	}
	if start <= end {
		return end - start + 1, true
	}
	return start - end + 1, true
}

func (idx *Index) validateWordTargetToken(filePath string, lineIdx int, tok Token, pt ir.ParsedWordTarget, localObjects, localWords map[string]bool, isRef bool) []Diagnostic {
	var diags []Diagnostic
	if pt.Room != "" {
		roomTok := Token{Value: "#" + pt.Room, StartCol: tok.StartCol, EndCol: tok.EndCol}
		diags = append(diags, idx.validateRoomToken(filePath, lineIdx, roomTok)...)
	}
	if pt.Obj != "" {
		if !localObjects[NormalizeKey(pt.Obj)] && !idx.hasObject(pt.Obj) {
			diags = append(diags, Diagnostic{
				File:     filePath,
				Line:     lineIdx,
				StartCol: tok.StartCol,
				EndCol:   tok.EndCol,
				Severity: SeverityError,
				Code:     "missing-object",
				Message:  fmt.Sprintf("Object '@%s' in '%s' is not defined.", pt.Obj, tok.Value),
			})
		}
	}
	wNorm := NormalizeKey(pt.WordName)
	found := false
	switch pt.Kind {
	case ir.WordTargetGlobal:
		_, found = idx.Words[wNorm]
	default:
		if localWords[wNorm] || len(idx.ScopedWords[wNorm]) > 0 {
			found = true
		} else if _, ok := idx.Words[wNorm]; ok {
			found = true
		}
	}
	if !found {
		sev := SeverityError
		if isRef {
			sev = SeverityWarning
		}
		msg := fmt.Sprintf("Custom word '%s' in '%s' is not defined.", pt.WordName, tok.Value)
		if ir.ValidCallbackNames[wNorm] || wNorm == "_enter" || wNorm == "_exit" {
			msg = fmt.Sprintf("Lifecycle hook '%s' is invoked by the engine and cannot be called directly from scripts.", pt.WordName)
		}
		diags = append(diags, Diagnostic{
			File:     filePath,
			Line:     lineIdx,
			StartCol: tok.StartCol,
			EndCol:   tok.EndCol,
			Severity: sev,
			Code:     "unknown-word",
			Message:  msg,
		})
	}
	return diags
}

func isRoomRef(val string) bool {
	return strings.HasPrefix(val, "#") && !strings.Contains(val, "@") && !strings.Contains(val, "$") && !strings.Contains(val, "!") && !strings.Contains(val, "^")
}

func isObjectRef(val string) bool {
	if strings.HasPrefix(val, "@") && !strings.Contains(val, "$") && !strings.Contains(val, "^") {
		return true
	}
	if strings.HasPrefix(val, "#") && strings.Contains(val, "@") && !strings.Contains(val, "$") && !strings.Contains(val, "!") && !strings.Contains(val, "^") {
		return true
	}
	return false
}

func isValidObjectRefSyntax(val string) bool {
	if !isObjectRef(val) {
		return false
	}
	if strings.HasPrefix(val, "#") {
		at := strings.Index(val, "@")
		return at > 1 && at < len(val)-1
	}
	clean := strings.TrimPrefix(strings.TrimPrefix(val, "@@"), "@")
	return clean != ""
}

func isVarRef(val string) bool {
	val = strings.TrimPrefix(val, "..")
	if strings.HasPrefix(val, "$") {
		return true
	}
	if strings.HasPrefix(val, "@") && strings.Contains(val, "$") {
		return true
	}
	if strings.HasPrefix(val, "#") && strings.Contains(val, "$") {
		return true
	}
	return false
}

func isTempVarRef(val string) bool {
	return strings.HasPrefix(val, "&")
}

func isLiteralOrVarRef(val string) bool {
	if val == "true" || val == "false" || val == "ERROR" {
		return true
	}
	if _, err := strconv.ParseFloat(val, 64); err == nil {
		return true
	}
	if _, err := strconv.Unquote(val); err == nil {
		return true
	}
	if isVarRef(val) || isTempVarRef(val) {
		return true
	}
	return false
}

var reservedSharedSysVars = map[string]bool{
	"_room":                      true,
	"_focus":                     true,
	"_input":                     true,
	"_object":                    true,
	"_player":                    true,
	"_player_name":               true,
	"_mud_user":                  true,
	"_mud":                       true,
	"_go":                        true,
	"_js":                        true,
	"_c":                         true,
	"_z":                         true,
	"_glulx":                     true,
	"_php":                       true,
	"_ai_mode":                   true,
	"_name":                      true,
	"_room_name":                 true,
	"_object_name":               true,
	"_location":                  true,
	"_amount":                    true,
	"_controller":                true,
	"_id":                        true,
	"_language":                  true,
	"_prompt":                    true,
	"_tags":                      true,
	"_debug":                     true,
	"_describe_room_objects":     true,
	"_describe_dropped_objects":  true,
	"_mud_describe_room_players": true,
	"_mud_shared_drop_on_logout": true,
}

func isReservedSharedSysVar(normName string) bool {
	if reservedSharedSysVars[normName] {
		return true
	}
	return strings.HasPrefix(normName, "_message_")
}

func sharedLabel(shared bool) string {
	if shared {
		return "shared"
	}
	return "personal"
}
