package engine

import (
	"strings"
	"testing"
)

func getOutputLines(tio *TestMockIO) []string {
	var lines []string
	currentLine := ""
	for _, chunk := range tio.Output {
		if chunk == "\n" {
			lines = append(lines, strings.TrimSpace(currentLine))
			currentLine = ""
		} else {
			currentLine += chunk
		}
	}
	if strings.TrimSpace(currentLine) != "" {
		lines = append(lines, strings.TrimSpace(currentLine))
	}
	return lines
}

func TestLoopIterator(t *testing.T) {
	input := ""
	e := NewTestEngine(input)

	// Test 1: Simple Range
	// %i 1..3
	//    Val: $i
	// done
	script := `%i 1..3
	Val: $i
done`

	e.interpret(script)

	expected := []string{"Val: 1", "Val: 2", "Val: 3", "done"}

	cleanOut := getOutputLines(e.IO.(*TestMockIO))

	if len(cleanOut) != len(expected) {
		t.Errorf("Expected %d lines, got %d. Output: %v", len(expected), len(cleanOut), cleanOut)
	} else {
		for i, line := range cleanOut {
			if line != expected[i] {
				t.Errorf("Line %d: Expected '%s', got '%s'", i, expected[i], line)
			}
		}
	}
}

func TestLoopNested(t *testing.T) {
	input := ""
	e := NewTestEngine(input)

	// Test 2: Nested Loop with $
	script := `%x 1 2
	%y 3 4
		Val: $x $y
done`

	e.interpret(script)

	expected := []string{"Val: 1 3", "Val: 1 4", "Val: 2 3", "Val: 2 4", "done"}

	cleanOut := getOutputLines(e.IO.(*TestMockIO))

	if len(cleanOut) != len(expected) {
		t.Errorf("Expected %d lines, got %d. Output: %v", len(expected), len(cleanOut), cleanOut)
	} else {
		for i, line := range cleanOut {
			if line != expected[i] {
				t.Errorf("Line %d: Expected '%s', got '%s'", i, expected[i], line)
			}
		}
	}
}

func TestLoopShadowingPrecedence(t *testing.T) {
	input := ""
	e := NewTestEngine(input)

	// User Example:
	/*
	   $ test 10
	   $test ..
	   %test 3 6 9
	       $test ..
	   $test
	*/
	// Output should be: 10 3 6 9 10

	// We use ": set" to define the variable in script and "Val: $var" to print it
	// IMPORTANT: Top level script lines must have 0 indentation
	script := `: set $test 10
Val: $test
%test 3 6 9
    Val: $test
Val: $test
`
	e.interpret(script)

	expected := []string{"Val: 10", "Val: 3", "Val: 6", "Val: 9", "Val: 10"}

	cleanOut := getOutputLines(e.IO.(*TestMockIO))

	if len(cleanOut) != len(expected) {
		t.Errorf("Expected %d lines, got %d. Output: %v", len(expected), len(cleanOut), cleanOut)
	} else {
		for i, line := range cleanOut {
			if line != expected[i] {
				t.Errorf("Line %d: Expected '%s', got '%s'", i, expected[i], line)
			}
		}
	}
}
