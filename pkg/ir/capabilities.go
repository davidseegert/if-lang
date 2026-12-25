package ir

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/diag"
	"github.com/davidseegert/if-lang/pkg/langspec"
)

// TargetCaps declares the language features supported by a compiled backend.
type TargetCaps struct {
	Target        langspec.Target
	Name          string // human-readable target description for warnings
	Floats        bool
	MUD           bool
	PasswordInput bool
}

var (
	CapsZCode = TargetCaps{
		Target:        langspec.TargetZCode,
		Name:          "Z-machine CLI mode",
		Floats:        false,
		MUD:           false,
		PasswordInput: false,
	}
	CapsGlulx = TargetCaps{
		Target:        langspec.TargetGlulx,
		Name:          "Glulx CLI mode",
		Floats:        true,
		MUD:           false,
		PasswordInput: false,
	}
	CapsCGen = TargetCaps{
		Target:        langspec.TargetCGen,
		Name:          "C CLI mode",
		Floats:        true,
		MUD:           false,
		PasswordInput: false,
	}
	CapsJSGen = TargetCaps{
		Target:        langspec.TargetJSGen,
		Name:          "JS mode",
		Floats:        true,
		MUD:           false,
		PasswordInput: true,
	}
	CapsPHPGen = TargetCaps{
		Target:        langspec.TargetPHPGen,
		Name:          "PHP mode",
		Floats:        true,
		MUD:           false,
		PasswordInput: true,
	}
	CapsPHPMud = TargetCaps{
		Target:        langspec.TargetPHPGen,
		Name:          "PHP MUD mode",
		Floats:        true,
		MUD:           true,
		PasswordInput: true,
	}
)

// TargetWarning describes a compile-time portability or unsupported-feature warning.
type TargetWarning struct {
	Key     string
	Code    string
	Message string
	Token   string // optional offending token to refine column underline
	Span    diag.Span
}

// ValidateForTarget walks all IR nodes in proj and reports warnings for features
// not supported by caps (MUD words, password input, float input/literals).
func ValidateForTarget(proj *GameProject, caps TargetCaps) []TargetWarning {
	var warnings []TargetWarning
	seen := make(map[string]bool)

	add := func(w TargetWarning) {
		if seen[w.Key] {
			return
		}
		seen[w.Key] = true
		warnings = append(warnings, w)
	}

	checkTokens := func(tokens []string, span diag.Span) {
		for _, tok := range tokens {
			if tok == "" {
				continue
			}
			// Unsupported built-in word (e.g. mud_* on non-MUD targets)
			if spec, ok := langspec.WordByName(tok); ok {
				if reason, unsup := spec.Unsupported[caps.Target]; unsup && !caps.MUD {
					keyPrefix := "unsupported_word_"
					label := "Word"
					if strings.HasPrefix(tok, "mud_") {
						keyPrefix = "mud_word_"
						label = "MUD word"
					}
					add(TargetWarning{
						Key:     keyPrefix + tok,
						Code:    "unsupported-word",
						Message: fmt.Sprintf("%s %q is not supported in %s (%s)", label, tok, caps.Name, reason),
						Token:   tok,
						Span:    span,
					})
				}
			}
			// Floating-point literal on integer-only targets (e.g. Z-machine)
			if !caps.Floats && isFloatLiteralToken(tok) {
				if fv, err := strconv.ParseFloat(tok, 64); err == nil {
					add(TargetWarning{
						Key:     "float_" + tok,
						Code:    "unsupported-float",
						Message: fmt.Sprintf("floating-point literal %q truncated to integer %d for %s", tok, int(fv), caps.Name),
						Token:   tok,
						Span:    span,
					})
				}
			}
		}
	}

	var walkNodes func(nodes []Node)
	walkNodes = func(nodes []Node) {
		for _, n := range nodes {
			switch x := n.(type) {
			case ScriptNode:
				checkTokens(x.Tokens, x.Span)
			case IfChainNode:
				for _, br := range x.Branches {
					checkTokens(br.CondTokens, br.Span)
					walkNodes(br.Body)
				}
			case WhileNode:
				checkTokens(x.CondTokens, x.Span)
				walkNodes(x.Body)
			case IterLoopNode:
				checkTokens(x.ExprTokens, x.Span)
				walkNodes(x.Body)
			case ChoiceNode:
				for _, opt := range x.Options {
					checkTokens(opt.CondTokens, x.Span)
					walkNodes(opt.Body)
				}
			case InputNode:
				if x.Spec.Type == "float" && !caps.Floats {
					add(TargetWarning{
						Key:     "input_float",
						Code:    "unsupported-float-input",
						Message: fmt.Sprintf("float input compiled as integer input (%s has no floating-point support)", caps.Name),
						Token:   "<float",
						Span:    x.Span,
					})
				}
				if x.Spec.Type == "password" && !caps.PasswordInput {
					add(TargetWarning{
						Key:     "input_password",
						Code:    "unsupported-password-input",
						Message: fmt.Sprintf("password input is not supported in %s", caps.Name),
						Token:   "<password",
						Span:    x.Span,
					})
				}
			case VarDefNode:
				if !caps.Floats && isFloatLiteralToken(x.Value) {
					if fv, err := strconv.ParseFloat(x.Value, 64); err == nil {
						add(TargetWarning{
							Key:     "float_" + x.Value,
							Code:    "unsupported-float",
							Message: fmt.Sprintf("floating-point literal %q truncated to integer %d for %s", x.Value, int(fv), caps.Name),
							Token:   x.Value,
							Span:    x.Span,
						})
					}
				}
			case TempVarDefNode:
				if !caps.Floats && isFloatLiteralToken(x.Value) {
					if fv, err := strconv.ParseFloat(x.Value, 64); err == nil {
						add(TargetWarning{
							Key:     "float_" + x.Value,
							Code:    "unsupported-float",
							Message: fmt.Sprintf("floating-point literal %q truncated to integer %d for %s", x.Value, int(fv), caps.Name),
							Token:   x.Value,
							Span:    x.Span,
						})
					}
				}
			}
		}
	}

	checkWordParams := func(params []WordParam, wordName string) {
		if caps.Floats {
			return
		}
		for _, p := range params {
			if p.Type == WordParamFloat {
				add(TargetWarning{
					Key:     "word_param_float_" + wordName + "_" + p.VarName,
					Code:    "unsupported-float-param",
					Message: fmt.Sprintf("float parameter %q on word %q allows integers only (%s has no floating-point support)", p.Raw, wordName, caps.Name),
					Token:   p.Raw,
					Span:    p.Span,
				})
			}
		}
	}

	walkObj := func(obj *ObjectDef) {
		walkNodes(obj.Body)
		for _, cmd := range obj.Commands {
			walkNodes(cmd.Body)
		}
		for _, wn := range obj.WordOrder {
			checkWordParams(obj.WordParams[wn], wn)
			walkNodes(obj.Words[wn])
		}
	}

	for _, rname := range proj.RoomOrder {
		r := proj.Rooms[rname]
		walkNodes(r.Body)
		walkNodes(r.OnEnter)
		walkNodes(r.OnExit)
		for _, cmd := range r.Commands {
			walkNodes(cmd.Body)
		}
		for _, wn := range r.WordOrder {
			checkWordParams(r.WordParams[wn], wn)
			walkNodes(r.Words[wn])
		}
		for i := range r.Objects {
			walkObj(&r.Objects[i])
		}
	}
	for _, gname := range proj.GlobalObjOrder {
		walkObj(proj.GlobalObjects[gname])
	}
	for _, cmd := range proj.GlobalCommands {
		walkNodes(cmd.Body)
	}
	for _, wn := range proj.CustomWordOrder {
		checkWordParams(proj.CustomWordParams[wn], wn)
		walkNodes(proj.CustomWords[wn])
	}
	var cbNames []string
	for k := range proj.Callbacks {
		cbNames = append(cbNames, k)
	}
	sort.Strings(cbNames)
	for _, k := range cbNames {
		walkNodes(proj.Callbacks[k])
	}
	var msgKeys []string
	for k := range proj.MessageHandlers {
		msgKeys = append(msgKeys, k)
	}
	sort.Strings(msgKeys)
	for _, k := range msgKeys {
		walkNodes(proj.MessageHandlers[k])
	}

	return warnings
}

func isFloatLiteralToken(tok string) bool {
	if len(tok) < 3 || strings.HasPrefix(tok, "\"") || strings.Contains(tok, "..") {
		return false
	}
	if !strings.ContainsRune(tok, '.') {
		return false
	}
	_, err := strconv.ParseFloat(tok, 64)
	return err == nil
}

// FormatWarnings renders target warnings with file:line:col and ~~~~ source underlines.
func FormatWarnings(proj *GameProject, warnings []TargetWarning) string {
	var b strings.Builder
	fileCache := make(map[string][]byte)

	readFile := func(spanFile string) (string, []byte) {
		if spanFile == "" {
			return "", nil
		}
		fullPath := spanFile
		if !filepath.IsAbs(fullPath) && proj != nil && proj.GameDir != "" {
			fullPath = filepath.Join(proj.GameDir, filepath.FromSlash(spanFile))
		}
		if data, ok := fileCache[fullPath]; ok {
			return fullPath, data
		}
		data, _ := os.ReadFile(fullPath)
		fileCache[fullPath] = data
		return fullPath, data
	}

	for _, w := range warnings {
		span := w.Span
		fullPath, src := readFile(span.File)
		displayFile := span.File
		span.File = fullPath

		// Refine StartCol/EndCol to underline the exact offending token when present on the line.
		if w.Token != "" && len(src) > 0 && span.Line > 0 {
			lines := strings.Split(string(src), "\n")
			if span.Line <= len(lines) {
				line := lines[span.Line-1]
				if idx := strings.Index(line, w.Token); idx >= 0 {
					startCol := len([]rune(line[:idx])) + 1
					tokRunes := len([]rune(w.Token))
					// For <float... / <password..., underline through closing '>'
					if strings.HasPrefix(w.Token, "<") {
						if closeIdx := strings.IndexByte(line[idx:], '>'); closeIdx >= 0 {
							tokRunes = len([]rune(line[idx : idx+closeIdx+1]))
						}
					}
					span.StartCol = startCol
					span.EndCol = startCol + tokRunes
				}
			}
		}

		b.WriteString(diag.FormatDiagnostic("warning", w.Code, w.Message, span, displayFile, src))
	}
	return b.String()
}
