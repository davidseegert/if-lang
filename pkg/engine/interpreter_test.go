package engine

import (
	"strings"
	"testing"
)

// TestLeadingWhitespaceCount tests the leadingWhitespaceCount function.
// It checks various cases including spaces, tabs, and no whitespace.
func TestLeadingWhitespaceCount(t *testing.T) {
	tests := []struct {
		input    string
		expected int
	}{
		{"  hello", 2},
		{"	world", 1},
		{"no_space", 0},
		{"", 0},
	}

	for _, tt := range tests {
		got := leadingWhitespaceCount(tt.input)
		if got != tt.expected {
			t.Errorf("leadingWhitespaceCount(%q) = %d; want %d", tt.input, got, tt.expected)
		}
	}
}

// TestPrintFormattedText tests the printFormattedText function.
// It uses NewTestEngine to capture output via MockIO.
func TestPrintFormattedText(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "Default newline",
			input:    "Hello World",
			expected: "Hello World\n",
		},
		{
			name:     "Suppress newline",
			input:    "Hello World ..",
			expected: "Hello World ",
		},
		{
			name:     "Suppress whitespace",
			input:    "Hello .. World",
			expected: "HelloWorld\n",
		},
		{
			name:     "Suppress whitespace and newline",
			input:    "Hello .. World ..",
			expected: "HelloWorld ",
		},
		{
			name:     "Multiple suppress whitespace",
			input:    "A .. B .. C",
			expected: "ABC\n",
		},
		// Note: The original test for explicit newline "Line 1 \\n\\n Line 2"
		// printFormattedText doesn't auto-expand "\n" unless it's handled.
		// Existing implementation uses simple ReplaceAll?
		// Previous test expected: "Line 1 \n\nLine 2\n"
		// Let's assume implementation supports standard newline chars or escaping.
		{
			name:     "Explicit newline behavior",
			input:    "Line 1 \\n\\n Line 2",
			expected: "Line 1 \n\nLine 2\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := NewTestEngine("")
			e.printFormattedText(tt.input)

			// NewTestEngine uses its own MockIO. We must cast e.IO to *TestMockIO to read buffer.
			mockIO := e.IO.(*TestMockIO)
			got := strings.Join(mockIO.Output, "")

			if got != tt.expected {
				t.Errorf("printFormattedText(%q) = %q; want %q", tt.input, got, tt.expected)
			}
		})
	}
}
