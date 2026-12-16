package ir

import "strings"

// PlaceholderSpec represents a typed input placeholder such as:
//
//	<word$item>, <text&msg>, <number&n:10..20>, <float$bet:0.5..$gold>,
//	<password&pw>, <object$target>
type PlaceholderSpec struct {
	Type    string // "text", "word", "number", "float", "password", "object"
	VarRef  string // "$var", "$$var", or "&var"
	VarName string // bare variable name without $, $$, or &
	IsTemp  bool   // true when VarRef starts with "&"
	HasMin  bool
	MinExpr string
	HasMax  bool
	MaxExpr string
}

// ParsePlaceholderSpec parses a single <type$var[:min..max]> or <type&var[:min..max]> token.
func ParsePlaceholderSpec(tok string) (PlaceholderSpec, bool) {
	if len(tok) < 4 || !strings.HasPrefix(tok, "<") || !strings.HasSuffix(tok, ">") {
		return PlaceholderSpec{}, false
	}
	inner := tok[1 : len(tok)-1]
	if inner == "" || strings.ContainsAny(inner, " \t\r\n") {
		return PlaceholderSpec{}, false
	}

	mainPart, rangePart, hasRange := strings.Cut(inner, ":")

	varIdx := strings.IndexAny(mainPart, "$&")
	if varIdx <= 0 || varIdx >= len(mainPart)-1 {
		return PlaceholderSpec{}, false
	}

	paramType := strings.ToLower(mainPart[:varIdx])
	switch paramType {
	case "text", "word", "number", "float", "password", "object":
	default:
		return PlaceholderSpec{}, false
	}

	varRef := mainPart[varIdx:]
	isTemp := strings.HasPrefix(varRef, "&")
	var varName string
	if isTemp {
		varName = strings.TrimPrefix(varRef, "&")
	} else if strings.HasPrefix(varRef, "$$") {
		varName = strings.TrimPrefix(varRef, "$$")
	} else {
		varName = strings.TrimPrefix(varRef, "$")
	}
	if varName == "" || strings.ContainsAny(varName, "$&:") {
		return PlaceholderSpec{}, false
	}

	spec := PlaceholderSpec{
		Type:    paramType,
		VarRef:  varRef,
		VarName: varName,
		IsTemp:  isTemp,
	}

	if hasRange {
		if paramType != "number" && paramType != "float" {
			return PlaceholderSpec{}, false
		}
		minExpr, maxExpr, ok := strings.Cut(rangePart, "..")
		if !ok || (minExpr == "" && maxExpr == "") {
			return PlaceholderSpec{}, false
		}
		if minExpr != "" {
			spec.HasMin = true
			spec.MinExpr = minExpr
		}
		if maxExpr != "" {
			spec.HasMax = true
			spec.MaxExpr = maxExpr
		}
	}

	return spec, true
}

// ParseTypedInputLine checks if a '>' line is a typed input line such as:
//
//	> <number&n:10..20> Enter a number:
func ParseTypedInputLine(line string) (PlaceholderSpec, string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, ">") {
		return PlaceholderSpec{}, "", false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
	if !strings.HasPrefix(rest, "<") {
		return PlaceholderSpec{}, "", false
	}
	closeIdx := strings.IndexByte(rest, '>')
	if closeIdx <= 0 {
		return PlaceholderSpec{}, "", false
	}
	tok := rest[:closeIdx+1]
	spec, ok := ParsePlaceholderSpec(tok)
	if !ok {
		return PlaceholderSpec{}, "", false
	}
	prompt := strings.TrimSpace(rest[closeIdx+1:])
	return spec, prompt, true
}
