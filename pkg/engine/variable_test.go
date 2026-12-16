package engine

import (
	"os"
	"strings"
	"testing"
)

func TestIsValidVariableName(t *testing.T) {
	tests := []struct {
		name  string
		want  bool
		label string
	}{
		{"valid", true, "Valid name"},
		{"another_valid", true, "Valid name with underscore"},
		{"var123", true, "Valid name with numbers"},
		{"", false, "Empty string"},
		{" invalid", false, "leading space"},
		{"invalid:char", false, "colon"},
		{"invalid!char", false, "exclamation mark"},
		{"invalid@char", false, "at symbol"},
		{"invalid#char", false, "hash symbol"},
		{"invalid$char", false, "dollar symbol"},
		{"invalid&char", false, "ampersand symbol"},
		{"invalid.char", false, "period"},
		{"nur_punkte...", false, "punctuation only"},
	}

	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			if got := isValidVariableName(tt.name); got != tt.want {
				t.Errorf("isValidVariableName(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestVariableReferenceValidation(t *testing.T) {
	tempCases := []struct {
		input string
		want  bool
	}{
		{"&", false},
		{"&.", false},
		{"&C.", false},
		{"&counter", true},
		{"&_command", true},
		{"&&", false},
	}
	for _, tt := range tempCases {
		if got := isTempVariableReference(tt.input); got != tt.want {
			t.Errorf("isTempVariableReference(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}

	varCases := []struct {
		input string
		want  bool
	}{
		{"$", false},
		{"$.", false},
		{"$gold", true},
		{"$$gold", true},
		{"$_room", true},
		{"@box$count", true},
		{"#room$flag", true},
		{"@box$", false},
		{"#room$.", false},
	}
	for _, tt := range varCases {
		if got := isVariableReference(tt.input); got != tt.want {
			t.Errorf("isVariableReference(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestIsInteger(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"123", true},
		{"-456", true},
		{"0", true},
		{"abc", false},
		{"12.34", false},
		{"", false},
		{" 123", false},
		{"123 ", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := isInteger(tt.input); got != tt.want {
				t.Errorf("isInteger(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsString(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		// --- VALID (Should return true) ---
		{`"hello"`, true},               // Simple valid string
		{`""`, true},                    // Empty quoted string
		{`"\""`, true},                  // String containing an escaped quote (e.g., ")
		{`"a \"b\" c"`, true},           // String with escaped quotes inside
		{`"with a backslash \\"`, true}, // String with an escaped backslash
		{`"\n"`, true},                  // String with a newline escape sequence

		// --- INVALID (Should return false) ---
		// 1. Missing Quotes
		{`hello`, false},                // No quotes
		{`"missing end quote`, false},   // Missing closing quote
		{`missing start quote"`, false}, // Missing opening quote

		// 2. Unescaped Quotes / Malformed String
		{`"un-escaped" quote"`, false}, // Internal quote is NOT escaped (syntax error)

		// 3. Invalid Characters/Whitespace
		{``, false},         // Empty string (not quoted)
		{` "hello"`, false}, // Leading whitespace (Unquote fails)
		{`"hello" `, false}, // Trailing whitespace (Unquote fails)

		// 4. Invalid Escape Sequence
		{`"w@\z escape"`, false}, // \z is not a valid Go escape sequence
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := isString(tt.input); got != tt.want {
				t.Errorf("isString(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestVariableScope(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords() // Already in NewTestEngine but okay

	// Set state to scope_room
	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#scope_room")

	// Load room
	room, ok := e.loadRoomAbstraction("#scope_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Helper to run command and check output
	runAndCheck := func(cmd, expected string) {
		// e.IO is mockIO. Clear output.
		e.IO.(*TestMockIO).Output = []string{}

		e.parseInputAbstraction(cmd, room)

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, expected) {
			t.Errorf("Command '%s': Expected output containing '%s', got '%s'", cmd, expected, output)
		}
	}

	// Test 1: Check local variable in object
	// Should print 200
	runAndCheck("check_local box", "200")

	// Test 2: Check parent variable from object
	// Should print 100
	runAndCheck("check_parent box", "100")

	// Test 3: Check local variable in room
	// Should print 100
	runAndCheck("check_room_local", "100")

	// Test 4: Set local variable
	// Should print 300
	runAndCheck("set_local box", "300")
}

func TestVariableSyntax(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	// Set state to syntax_room
	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#syntax_room")

	// Load room
	room, ok := e.loadRoomAbstraction("#syntax_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Helper to run command and check output
	runAndCheck := func(cmd, expected string) {
		e.IO.(*TestMockIO).Output = []string{}
		e.parseInputAbstraction(cmd, room)

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, expected) {
			t.Errorf("Command '%s': Expected output containing '%s', got '%s'", cmd, expected, output)
		}
	}

	// Should print 123
	runAndCheck("check_syntax", "123")
}

func TestVariableQuotedString(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	// Set state to quoted_room
	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#quoted_room")

	// Load room
	room, ok := e.loadRoomAbstraction("#quoted_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Helper to run command and check output
	runAndCheck := func(cmd, expected string) {
		e.IO.(*TestMockIO).Output = []string{}
		e.parseInputAbstraction(cmd, room)

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, expected) {
			t.Errorf("Command '%s': Expected output containing '%s', got '%s'", cmd, expected, output)
		}
	}

	runAndCheck("check_quoted", "hello world")
}

func TestCaseInsensitiveLookup(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	// Set state to case_room
	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#case_room")

	// Load room
	room, ok := e.loadRoomAbstraction("#case_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Helper to run command and check output
	runAndCheck := func(cmd, expected string) {
		e.IO.(*TestMockIO).Output = []string{}
		e.parseInputAbstraction(cmd, room)

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, expected) {
			t.Errorf("Command '%s': Expected output containing '%s', got '%s'", cmd, expected, output)
		}
	}

	// 1. Exact match
	runAndCheck("check_case_sensitive", "case_value")

	// 2. Lowercase match
	runAndCheck("check_case_insensitive_lower", "case_value")

	// 3. Uppercase match
	runAndCheck("check_case_insensitive_upper", "case_value")
}

func TestCustomWordExecution(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	// Set state to word_room
	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#word_room")

	// Load room
	room, ok := e.loadRoomAbstraction("#word_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Helper to run command and check output
	runAndCheck := func(cmd, expected string) {
		e.IO.(*TestMockIO).Output = []string{}
		e.parseInputAbstraction(cmd, room)

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, expected) {
			t.Errorf("Command '%s': Expected output containing '%s', got '%s'", cmd, expected, output)
		}
	}

	runAndCheck("check_custom_word", "3")
}
