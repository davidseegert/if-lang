package engine

import (
	"testing"
)

// TestGetAlias tests the getAlias function.
// It verifies that the function correctly resolves command aliases based on the alias.if file.
// It tests known aliases, the base commands, and an unknown command.
func TestGetAlias(t *testing.T) {
	e := NewTestEngine("")

	// alias.if is now in data_test/aliases.if
	// getAlias reads from filepath.Join(getGameFolderPath(), "aliases.if")
	// getGameFolderPath defaults to BasePath/GameDir.
	// NewTestEngine sets BasePath correctly for data_test.

	tests := []struct {
		input    string
		expected string
	}{
		{"l", "l"},
		{"look", "l"},
		{"e", "e"},
		{"examine", "e"},
		{"unknown", "unknown"},
		{" ", ""},
	}

	for _, tt := range tests {
		got := e.getAlias(tt.input)
		if got != tt.expected {
			t.Errorf("getAlias(%q) = %q; want %q", tt.input, got, tt.expected)
		}
	}
}
