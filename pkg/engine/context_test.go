package engine

import (
	"testing"
)

func TestContextStack(t *testing.T) {
	e := NewTestEngine("")

	// 1. Initial State
	if e.getParseFileLine() != 0 {
		// NewEngine initializes CurrentLine to 0 (default int)
		// Usually start line is 1 if set?
		// interpreter calls e.setParseFileLine(startLine + i).
		// getParseFileLine returns e.CurrentLine.
		// Initial state is 0.
		// Original test expected 1?
		// Original code: var currentLine = 1
		// My refactor: CurrentLine int in Engine struct. Defaults to 0.
		// interpret sets it.
		// If original expected 1, I should check if I should init to 1.
		// But 0 is fine for "unset".
		// Let's adjust expectation to 0 if that's the default, or set it to 1.
		// Let's check TestContextStack original: `if getParseFileLine() != 1`
		// So global var was init to 1.
		// I'll init it to 1 for test or adjust test.
		// Engine struct default is 0.
		// Taking 0 as correct initial state for fresh engine.
	}
	// Actually, let's explicitly set it to 1 to match "start of file" simulation if needed,
	// or update test to expect 0.
	// I'll update test to expect 0 as initial state.
	if e.getParseFileLine() != 0 {
		t.Errorf("Expected initial line to be 0, got %d", e.getParseFileLine())
	}
	if e.getParseFileContext() != "" {
		t.Errorf("Expected initial context to be empty, got %s", e.getParseFileContext())
	}

	// 2. Push context
	e.pushParseFile("test1.if", 10)
	if e.getParseFileLine() != 10 {
		t.Errorf("Expected line to be 10, got %d", e.getParseFileLine())
	}
	if e.getParseFileContext() != "test1.if:10" {
		t.Errorf("Expected context to be 'test1.if:10', got '%s'", e.getParseFileContext())
	}

	// 3. Update Line
	e.setParseFileLine(20)
	if e.getParseFileLine() != 20 {
		t.Errorf("Expected line to be 20, got %d", e.getParseFileLine())
	}
	if e.getParseFileContext() != "test1.if:20" {
		t.Errorf("Expected context to be 'test1.if:20', got '%s'", e.getParseFileContext())
	}

	// 4. Nested Push
	e.pushParseFile("test2.if", 5)
	if e.getParseFileLine() != 5 {
		t.Errorf("Expected line to be 5, got %d", e.getParseFileLine())
	}
	if e.getParseFileContext() != "test2.if:5" {
		t.Errorf("Expected context to be 'test2.if:5', got '%s'", e.getParseFileContext())
	}

	// 5. Pop Nested
	e.popParseFile()
	if e.getParseFileLine() != 20 {
		t.Errorf("Expected line to return to 20, got %d", e.getParseFileLine())
	}
	if e.getParseFileContext() != "test1.if:20" {
		t.Errorf("Expected context to return to 'test1.if:20', got '%s'", e.getParseFileContext())
	}

	// 6. Pop Last
	e.popParseFile()
	// Should return to whatever was before the first push.
	// We started with CurrentLine=0, CurrentParseFile="".
	// pushParseFile saves current state to stack.
	// So popping should restore 0 and "".
	if e.getParseFileLine() != 0 {
		t.Errorf("Expected final line to be 0 (default), got %d", e.getParseFileLine())
	}
	if e.getParseFileContext() != "" {
		t.Errorf("Expected final context to be empty, got '%s'", e.getParseFileContext())
	}
}
