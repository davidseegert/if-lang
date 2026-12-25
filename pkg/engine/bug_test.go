package engine

import (
	"testing"
)

func TestBugSingleVariableLine(t *testing.T) {
	// User reported that "$abc" on a line by itself is not printed,
	// but "-- $abc --" is.
	input := ""
	e := NewTestEngine(input)

	// Test if $ definition works
	script := `
$ myvar 123
$myvar
`
	e.interpret(script)

	cleanOut := getOutputLines(e.IO.(*TestMockIO))
	found123 := false
	for _, line := range cleanOut {
		if line == "123" {
			found123 = true
		}
	}

	if !found123 {
		t.Errorf("Expected variable definition to work (found '123'), but output was: %v", cleanOut)
	}

	// The previous test part
	script2 := `$ abc 0
: set $abc 999
-- $abc --
$abc
End
`
	e.interpret(script2)
	// ...

	cleanOut = getOutputLines(e.IO.(*TestMockIO))

	// Helper to find "End" to avoid looking at debug output if any?
	// But getOutputLines should be clean.

	// Let's check if "999" is present.
	found999 := false
	foundFormatted := false

	for _, line := range cleanOut {
		if line == "999" {
			found999 = true
		}
		if line == "-- 999 --" {
			foundFormatted = true
		}
	}

	if !foundFormatted {
		t.Errorf("Expected formatted output '-- 999 --', but not found. Output: %v", cleanOut)
	}
	if !found999 {
		t.Errorf("Expected single variable output '999', but not found. Output: %v", cleanOut)
	}
}
