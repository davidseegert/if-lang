package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStackSize(t *testing.T) {
	e := NewTestEngine("")
	e.clearStack()

	// Initial check
	if handler, ok := e.Words["stack_size"]; ok {
		handler(e)
	} else {
		t.Fatal("stack_size word not found")
	}

	if val := e.stackPopInteger(); val != 0 {
		t.Errorf("Expected stack size 0, got %d", val)
	}

	// Push 2 items
	e.stackPush("a")
	e.stackPush("b")
	e.Words["stack_size"](e)
	if val := e.stackPopInteger(); val != 2 {
		t.Errorf("Expected stack size 2, got %d", val)
	}
	// Check stack integrity
	if len(e.Stack) != 2 {
		t.Errorf("Stack should still have 2 items, has %d", len(e.Stack))
	}
}

func TestTypedInputText(t *testing.T) {
	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.interpret("$ name \"\"\n> <text$name> Enter name:\nGOT: $name")
	e.flowSignal = flowNone
	if !e.hasPendingWait() {
		t.Fatalf("expected pending wait for > <text$name>")
	}
	e.RunTurn("  test input  ")

	val, ok := e.getVariable("$name")
	if !ok || val != "\"test input\"" {
		t.Errorf("Expected '\"test input\"', got %q (ok=%v)", val, ok)
	}
}

func TestTypedInputWord(t *testing.T) {
	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.writeKeyValue(e.getCurrentFilePath(), "$$got", "")
	e.interpret("> <word&w> Enter word:\n: set $$got &w")
	e.flowSignal = flowNone

	// Invalid (two words) -> keeps waiting
	e.RunTurn("two words")
	if !e.hasPendingWait() {
		t.Fatalf("expected wait to remain active on invalid multi-word input")
	}
	// Valid (one word)
	e.RunTurn("oneWord")
	if e.hasPendingWait() {
		t.Fatalf("expected wait to clear on valid word input")
	}
	val, ok := e.getVariable("$$got")
	if !ok || val != "oneWord" {
		t.Errorf("Expected 'oneWord', got %q (ok=%v)", val, ok)
	}
}

func TestTypedInputNumber(t *testing.T) {
	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.writeKeyValue(e.getCurrentFilePath(), "$$got", "")
	e.interpret("> <number&n:10..20> Pick:\n: set $$got &n")
	e.flowSignal = flowNone

	for _, bad := range []string{"abc", "5", "25"} {
		e.RunTurn(bad)
		if !e.hasPendingWait() {
			t.Fatalf("expected wait to stay active for invalid input %q", bad)
		}
	}
	e.RunTurn("15")
	val, ok := e.getVariable("$$got")
	if !ok || val != "15" {
		t.Errorf("Expected '15', got %q (ok=%v)", val, ok)
	}
}

func TestTypedInputNumberSwappedRangeAndUnbounded(t *testing.T) {
	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.writeKeyValue(e.getCurrentFilePath(), "$$got", "")
	e.interpret("> <number&n:20..10>\n: set $$got &n")
	e.flowSignal = flowNone
	e.RunTurn("15")
	if val, _ := e.getVariable("$$got"); val != "15" {
		t.Errorf("Expected '15' for swapped range, got %q", val)
	}

	// Unbounded number
	e2 := NewTestEngine("")
	e2.BasePath = t.TempDir()
	e2.interpret("$ big 0\n> <number$big>\n")
	e2.flowSignal = flowNone
	e2.RunTurn("-9999")
	if val, _ := e2.getVariable("$big"); val != "-9999" {
		t.Errorf("Expected '-9999' for unbounded number, got %q", val)
	}
}

func TestTypedInputFloat(t *testing.T) {
	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.writeKeyValue(e.getCurrentFilePath(), "$$got", "")
	e.interpret("> <float&f:1.5..2.5>\n: set $$got &f")
	e.flowSignal = flowNone

	for _, bad := range []string{"abc", "1.0", "3.0"} {
		e.RunTurn(bad)
		if !e.hasPendingWait() {
			t.Fatalf("expected wait to stay active for invalid float %q", bad)
		}
	}
	e.RunTurn("2.0")
	if val, _ := e.getVariable("$$got"); val != "2" {
		t.Errorf("Expected '2', got %q", val)
	}
}

func TestTypedInputFloatSwappedRange(t *testing.T) {
	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.writeKeyValue(e.getCurrentFilePath(), "$$got", "")
	e.interpret("> <float&f:2.5..1.5>\n: set $$got &f")
	e.flowSignal = flowNone
	e.RunTurn("2.25")
	if val, _ := e.getVariable("$$got"); val != "2.25" {
		t.Errorf("Expected '2.25', got %q", val)
	}
}

func TestOldForthInputWordsRemoved(t *testing.T) {
	e := NewTestEngine("")
	for _, w := range []string{"input", "input_word", "input_number", "input_float", "input_password"} {
		if _, ok := e.Words[w]; ok {
			t.Errorf("expected Forth word %q to be removed", w)
		}
	}
}

func TestSaveLoadStackWords(t *testing.T) {
	// Setup temporary game directory similar to callbacks_test.go
	tmpDir, err := os.MkdirTemp("", "if_test_saveload_words")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	gameDir := filepath.Join(tmpDir, "data")
	if err := os.MkdirAll(filepath.Join(gameDir, "rooms"), 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}

	// Create dummy main room
	mainRoomPath := filepath.Join(gameDir, "rooms", "_main.if")
	if err := os.WriteFile(mainRoomPath, []byte("Hello World"), 0644); err != nil {
		t.Fatalf("Failed to write main room: %v", err)
	}

	io := &MockIO{}
	eng, err := NewEngine(io, gameDir, false, false, nil)
	if err != nil {
		t.Fatalf("Failed to create engine: %v", err)
	}
	eng.BasePath = tmpDir
	eng.GameDir = "data"

	eng.RegisterWords()
	eng.RegisterInputCommands()

	// Initialize new game to create the current file
	eng.initNewGame()

	// Test save word with a custom save name
	saveName := "mysave"
	eng.stackPushString(saveName)
	if handler, ok := eng.Words["save"]; ok {
		handler(eng)
	} else {
		t.Fatal("save word not found")
	}

	// Verify save file exists
	savePath := filepath.Join(eng.getGameSaveFolderPath(), saveName+".if")
	if _, err := os.Stat(savePath); os.IsNotExist(err) {
		t.Errorf("Expected save file to exist at %s", savePath)
	}

	// Mutate current game state (e.g. write a variable)
	currentPath := eng.getCurrentFilePath()
	eng.writeKeyValue(currentPath, "$testvar", "mutated")

	// Verify mutated value is set
	if val, ok := eng.readKeyValue(currentPath, "$testvar"); !ok || val != "mutated" {
		t.Errorf("Expected $testvar to be 'mutated', got '%s'", val)
	}

	// Test load word
	eng.stackPushString(saveName)
	if handler, ok := eng.Words["load"]; ok {
		handler(eng)
	} else {
		t.Fatal("load word not found")
	}

	// Verify current game state is restored (mutated variable should be gone)
	if val, ok := eng.readKeyValue(currentPath, "$testvar"); ok {
		t.Errorf("Expected $testvar to be cleared or restored, but found '%s'", val)
	}
}
