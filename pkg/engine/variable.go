package engine

import (
	"strconv"
	"strings"
	"unicode"
)

func isValueOrReference(input string) bool {
	// A value can be any of the following types: Integer, Number, String, Room, Object, Variable, TempVariable, WordRef, Boolean, or ERROR
	if isNumber(input) || isString(input) || isRoom(input) || isObject(input) || isVariableReference(input) || isTempVariableReference(input) || isWordReference(input) || isBoolean(input) || isError(input) {
		return true
	}
	return false
}

func isInteger(s string) bool {
	// Atoi returns (int, error). We only care if an error occurred.
	_, err := strconv.Atoi(s)

	// If err is nil, the conversion was successful, meaning it's a valid int string.
	return err == nil
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func isString(s string) bool {
	_, err := strconv.Unquote(s)
	return err == nil
}

func isValidVariableName(name string) bool {
	if name == "" {
		return false
	}
	for _, char := range name {
		if unicode.IsLetter(char) || unicode.IsDigit(char) || char == '_' {
			continue
		}
		return false
	}
	return true
}

func (e *Engine) hasGlobalVariableDef(variableName string) bool {
	data, err := e.ReadGameFile(e.getVariablesFilePath())
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" || strings.HasPrefix(trimmedLine, "'") {
			continue
		}
		tokens := splitQuotedString(line)
		if len(tokens) == 3 && (tokens[0].Value == "$" || tokens[0].Value == "$*") && tokens[1].Value == variableName {
			return true
		}
	}
	return false
}

func (e *Engine) readVariableFromFile(filePath string, variableName string) (string, bool) {

	data, err := e.ReadGameFile(filePath) // Use FS abstraction
	if err != nil {
		return "", false
	}

	// 2. Convert the byte slice to a string and split by newline '\n'
	// This gives you a slice of strings, where each element is a line.
	lines := strings.Split(string(data), "\n")

	// 3. Iterate over the lines
	for i, line := range lines {
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" || strings.HasPrefix(trimmedLine, "'") {
			continue
		}
		tokens := splitQuotedString(line)
		if len(tokens) != 3 {
			e.printfOut("\n\n|| ERROR: Syntax error. %v:%v\n", e.getVariablesFilePath(), i)
			e.printfOut("|| %v\n\n", line)

			continue
		}
		if tokens[0].Value != "$" && tokens[0].Value != "$*" {
			continue
		}
		key := tokens[1].Value
		if key != variableName {
			continue
		}

		value := tokens[2].Value
		return value, true
	}

	//TODO: join dirs gameDir variablesFileName
	e.i18nError(ErrorVariableNotDefined, "$"+variableName)
	return "", false
}

func isVariableReference(val string) bool {
	if strings.HasPrefix(val, "$") {
		return isValidVariableName(strings.TrimLeft(val, "$"))
	}
	if strings.HasPrefix(val, "@") && strings.Contains(val, "$") {
		idx := strings.LastIndex(val, "$")
		return isValidVariableName(val[idx+1:])
	}
	if strings.HasPrefix(val, "#") && strings.Contains(val, "$") {
		idx := strings.LastIndex(val, "$")
		return isValidVariableName(val[idx+1:])
	}
	return false
}

func isTempVariableReference(val string) bool {
	return strings.HasPrefix(val, "&") && isValidVariableName(val[1:])
}

func isWordReference(val string) bool {
	_, ok := parseWordRefTarget(val)
	return ok
}

func isObject(val string) bool {
	if strings.HasPrefix(val, "@") && !strings.Contains(val, "$") && !strings.Contains(val, "^") {
		return true
	}
	if strings.HasPrefix(val, "#") && strings.Contains(val, "@") && !strings.Contains(val, "$") && !strings.Contains(val, "!") && !strings.Contains(val, "^") {
		return true
	}
	return false
}

func isRoom(val string) bool {

	if strings.HasPrefix(val, "#") && !strings.Contains(val, "@") && !strings.Contains(val, "$") && !strings.Contains(val, "!") && !strings.Contains(val, "^") {
		return true
	}
	return false
}

func isBoolean(val string) bool {
	// Only literal true or false (case-sensitive, no quotes)
	return val == "true" || val == "false"
}

func isError(val string) bool {
	// Only literal ERROR (case-sensitive, no quotes)
	return val == "ERROR"
}

func getDataType(val string) string {
	// Check types in precedence order
	if isError(val) {
		return "ERROR"
	}
	if isBoolean(val) {
		return "Boolean"
	}
	if isInteger(val) {
		return "Integer"
	}
	if isNumber(val) {
		return "Number"
	}
	if isString(val) {
		return "String"
	}
	if isRoom(val) {
		return "Room"
	}
	if isObject(val) {
		return "Object"
	}
	if isTempVariableReference(val) {
		return "TempVariable"
	}
	if isVariableReference(val) {
		return "Variable"
	}
	if isWordReference(val) {
		return "WordRef"
	}
	return "Word"
}
