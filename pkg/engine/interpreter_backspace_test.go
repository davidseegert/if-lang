package engine

import (
	"strings"
	"testing"
)

func TestLeadingDotsBackspace(t *testing.T) {
	tests := []struct {
		name     string
		lines    []string
		expected string
	}{
		{
			name:     "Leading .. backspaces",
			lines:    []string{"Hello ..", ".. World"},
			expected: "Hello World\n",
		},
		{
			name:     "Trailing and leading .. combine",
			lines:    []string{"First ..", ".. Second ..", ".. Third"},
			expected: "First Second Third\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := NewTestEngine("")

			for _, line := range tt.lines {
				e.printFormattedText(line)
			}

			// Verify output
			mockIO := e.IO.(*TestMockIO)
			got := strings.Join(mockIO.Output, "")
			// Note: printFormattedText accumulates output.
			// "Hello .." -> outputs "Hello "
			// ".. World" -> outputs "World\n"
			if got != tt.expected {
				t.Errorf("Expected %q, got %q", tt.expected, got)
			}
		})
	}
}
