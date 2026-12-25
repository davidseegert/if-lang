package engine

import (
	"strconv"
	"strings"
)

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

func (e *Engine) resolveBoundFloat(expr string) (float64, bool) {
	raw := strings.TrimSpace(expr)
	if isVariableReference(raw) || isTempVariableReference(raw) {
		raw = strings.TrimSpace(e.resolveValue(raw))
	}
	raw = strings.Trim(raw, `"`)
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false
	}
	return val, true
}

func (e *Engine) resolveBoundInt(expr string) (int, bool) {
	raw := strings.TrimSpace(expr)
	if isVariableReference(raw) || isTempVariableReference(raw) {
		raw = strings.TrimSpace(e.resolveValue(raw))
	}
	raw = strings.Trim(raw, `"`)
	if v, err := strconv.Atoi(raw); err == nil {
		return v, true
	}
	if fv, err := strconv.ParseFloat(raw, 64); err == nil && fv == float64(int(fv)) {
		return int(fv), true
	}
	return 0, false
}

func (e *Engine) checkIntBounds(val int, hasMin bool, minVal int, hasMax bool, maxVal int) bool {
	if hasMin && hasMax && minVal > maxVal {
		minVal, maxVal = maxVal, minVal
	}
	if hasMin && val < minVal {
		return false
	}
	if hasMax && val > maxVal {
		return false
	}
	return true
}

func (e *Engine) checkFloatBounds(val float64, hasMin bool, minVal float64, hasMax bool, maxVal float64) bool {
	if hasMin && hasMax && minVal > maxVal {
		minVal, maxVal = maxVal, minVal
	}
	if hasMin && val < minVal {
		return false
	}
	if hasMax && val > maxVal {
		return false
	}
	return true
}

func (e *Engine) matchNumericToken(spec PlaceholderSpec, token string) bool {
	if spec.Type != "number" && spec.Type != "float" {
		return false
	}
	v, err := strconv.ParseFloat(token, 64)
	if err != nil {
		return false
	}
	var minV, maxV float64
	hasMin, hasMax := spec.HasMin, spec.HasMax
	if hasMin {
		var ok bool
		minV, ok = e.resolveBoundFloat(spec.MinExpr)
		if !ok {
			return false
		}
	}
	if hasMax {
		var ok bool
		maxV, ok = e.resolveBoundFloat(spec.MaxExpr)
		if !ok {
			return false
		}
	}
	return e.checkFloatBounds(v, hasMin, minV, hasMax, maxV)
}

func (e *Engine) assignPlaceholderValue(varRef string, value string) {
	if strings.HasPrefix(varRef, "&") {
		e.TempVariables[strings.TrimPrefix(varRef, "&")] = value
		return
	}
	if strings.Contains(varRef, "$_") {
		e.printfOut("ERROR: System variable [%s] is read-only.\n", varRef)
		return
	}
	resolvedKey, ok := e.ResolveVariableWritePath(varRef)
	if !ok {
		e.i18nError(ErrorVariableDoesNotExist, varRef)
		return
	}
	e.writeStateKey(resolvedKey, value)
}
