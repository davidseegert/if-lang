package engine

import (
	"os"
	"testing"
)

// TestStack tests the basic functionality of the script execution stack.
// It verifies that push and pop operations work in the correct last-in, first-out (LIFO) order.
func TestStack(t *testing.T) {
	e := NewTestEngine("")
	e.clearStack()
	e.stackPush("a")
	e.stackPush("b")

	if val := e.stackPopRaw(); val != "b" {
		t.Errorf("Expected b, got %v", val)
	}
	if val := e.stackPopRaw(); val != "a" {
		t.Errorf("Expected a, got %v", val)
	}
}

// TestSplitQuotedString tests the SplitQuotedString function.
// It ensures that the function correctly splits a string by spaces while treating quoted sections as a single token.
func TestSplitQuotedString(t *testing.T) {
	tests := []struct {
		input    string
		expected []Token
	}{
		{"a b c", []Token{
			NewToken("a", 1, 2),
			NewToken("b", 3, 4),
			NewToken("c", 5, 6),
		}},
		{"a \"b c\" d", []Token{
			NewToken("a", 1, 2),
			NewToken("\"b c\"", 3, 8),
			NewToken("d", 9, 10),
		}},
		{"test \"a b\"", []Token{
			NewToken("test", 1, 5),
			NewToken("\"a b\"", 6, 11),
		}},
		{"a b ' c", []Token{
			NewToken("a", 1, 2),
			NewToken("b", 3, 4),
		}},
		{"\"hello \\\" world\"", []Token{
			NewToken("\"hello \\\" world\"", 1, 17),
		}},
		{"(\"a(b)\")", []Token{
			NewToken("(\"a(b)\")", 1, 9),
		}},
		{"\"a(b)\" x", []Token{
			NewToken("\"a(b)\"", 1, 7),
			NewToken("x", 8, 9),
		}},
		{"a 'comment b", []Token{
			NewToken("a", 1, 2),
			NewToken("'comment", 3, 11),
			NewToken("b", 12, 13),
		}},
		{"a \"unclosed quote", []Token{
			NewToken("a", 1, 2),
			NewToken("\"unclosed quote", 3, 18),
		}},
	}

	for _, tt := range tests {
		got := splitQuotedString(tt.input)
		if len(got) != len(tt.expected) {
			t.Errorf("SplitQuotedString(%q) returned %d tokens, want %d", tt.input, len(got), len(tt.expected))
			continue
		}
		for i := range got {
			if got[i] != tt.expected[i] {
				t.Errorf("SplitQuotedString(%q)[%d] = %+v; want %+v", tt.input, i, got[i], tt.expected[i])
			}
		}
	}
}

// TestPlayerHas tests the playerHas function.
// It verifies that the function correctly checks if the player has an item in their inventory,
// based on the contents of the inventory file.
func TestPlayerHas(t *testing.T) {
	e := NewTestEngine("")

	// Setup state for item1 using writeKeyValue logic.
	// We want item1 to be in inventory.
	// Key: item1$_amountVal: 1, item1$_location: _inventory

	currentSavePath := e.getCurrentFilePath()
	// No defer cleanup of entire file here because other tests might run in parallel?
	// Go tests in same package run sequentially?
	// Better to cleanup specific keys or file if we are sure it's isolated.
	// NewTestEngine uses data_test.
	// We should probably rely on the test engine to point to a valid file.
	// _current.if for data_test might be shared.
	// But let's assume sequential execution or just overwrite.

	// We'll write to it, and maybe cleanup.
	defer os.Remove(currentSavePath)

	e.writeKeyValue(currentSavePath, "item1$_amount", "1")
	e.writeKeyValue(currentSavePath, "item1$_location", "_inventory")

	if !e.playerHas("item1") {
		t.Errorf("playerHas(item1) should be true")
	}
	if e.playerHas("item2") {
		t.Errorf("playerHas(item2) should be false")
	}
	if e.playerHas("item3") {
		t.Errorf("playerHas(item3) should be false")
	}
}

func TestMathAndComparisonWords(t *testing.T) {
	e := NewTestEngine("")

	// Test * (multiplication)
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken("*", 1, 1), NewToken("4", 3, 3), NewToken("3", 5, 5)})
	if res := e.stackPopNumber(); res != 12 {
		t.Errorf("Expected 3 * 4 = 12, got %v", res)
	}

	// Test > (greater than)
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken(">", 1, 1), NewToken("10", 3, 4), NewToken("5", 6, 6)})
	if res := e.stackPopBoolean(); !res {
		t.Errorf("Expected 10 > 5 to be true")
	}
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken(">", 1, 1), NewToken("5", 3, 3), NewToken("10", 5, 6)})
	if res := e.stackPopBoolean(); res {
		t.Errorf("Expected 5 > 10 to be false")
	}

	// Test < (less than)
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken("<", 1, 1), NewToken("5", 3, 3), NewToken("10", 5, 6)})
	if res := e.stackPopBoolean(); !res {
		t.Errorf("Expected 5 < 10 to be true")
	}

	// Test >= (greater than or equal)
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken(">=", 1, 2), NewToken("10", 4, 5), NewToken("10", 7, 8)})
	if res := e.stackPopBoolean(); !res {
		t.Errorf("Expected 10 >= 10 to be true")
	}

	// Test <= (less than or equal)
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken("<=", 1, 2), NewToken("10", 4, 5), NewToken("10", 7, 8)})
	if res := e.stackPopBoolean(); !res {
		t.Errorf("Expected 10 <= 10 to be true")
	}

	// Test != (not equal)
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken("!=", 1, 2), NewToken("10", 4, 5), NewToken("5", 7, 7)})
	if res := e.stackPopBoolean(); !res {
		t.Errorf("Expected 10 != 5 to be true")
	}
	e.clearStack()
	e.interpretScriptLine([]Token{NewToken("!=", 1, 2), NewToken("10", 4, 5), NewToken("10", 7, 8)})
	if res := e.stackPopBoolean(); res {
		t.Errorf("Expected 10 != 10 to be false")
	}
}
