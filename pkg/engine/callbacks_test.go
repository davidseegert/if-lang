package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnLoadCallback_InitNewGame(t *testing.T) {
	// Setup temporary game directory
	tmpDir, err := os.MkdirTemp("", "if_test_onload_init")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create necessary directories
	if err := os.MkdirAll(filepath.Join(tmpDir, "data", "rooms"), 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(tmpDir, "data", "callbacks"), 0755); err != nil {
		t.Fatalf("Failed to create callbacks dir: %v", err)
	}

	// Create dummy main room
	mainRoomPath := filepath.Join(tmpDir, "data", "rooms", "_main.if")
	if err := os.WriteFile(mainRoomPath, []byte("Hello World"), 0644); err != nil {
		t.Fatalf("Failed to write main room: %v", err)
	}

	// Create on_load callback
	callbackPath := filepath.Join(tmpDir, "data", "callbacks", "on_load.if")
	callbackContent := "^ on_load\n\t: set $on_load_triggered 1\n"
	if err := os.WriteFile(callbackPath, []byte(callbackContent), 0644); err != nil {
		t.Fatalf("Failed to write callback: %v", err)
	}

	// Initialize engine
	io := &MockIO{}
	eng, err := NewEngine(io, filepath.Join(tmpDir, "data"), false, false, nil)
	if err != nil {
		t.Fatalf("Failed to create engine: %v", err)
	}
	eng.BasePath = tmpDir
	eng.GameDir = "data"

	// Run initNewGame
	eng.initNewGame()

	// Verify global variable set by callback
	// Note: initNewGame enforces #_main context for onLoad via SetScriptContext(startRoom) afterwards?
	// My fix CLEARS context for onLoad. So variable should be GLOBAL (unqualified).
	// Test checks unqualified "$on_load_triggered".
	val, ok := eng.readKeyValue(eng.getCurrentFilePath(), "$on_load_triggered")
	if !ok || val != "1" {
		t.Errorf("Expected $on_load_triggered to be '1', got '%s' (ok=%v)", val, ok)
	}
}

func TestOnLoadCallback_LoadGame(t *testing.T) {
	// Setup temporary game directory
	tmpDir, err := os.MkdirTemp("", "if_test_onload_load")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create necessary directories
	gameDir := filepath.Join(tmpDir, "data")
	if err := os.MkdirAll(filepath.Join(gameDir, "rooms"), 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(gameDir, "callbacks"), 0755); err != nil {
		t.Fatalf("Failed to create callbacks dir: %v", err)
	}

	// Create on_load callback
	callbackPath := filepath.Join(gameDir, "callbacks", "on_load.if")
	callbackContent := "^ on_load\n\t: set $on_load_triggered_load 1\n"
	if err := os.WriteFile(callbackPath, []byte(callbackContent), 0644); err != nil {
		t.Fatalf("Failed to write callback: %v", err)
	}

	io := &MockIO{}
	eng, err := NewEngine(io, gameDir, false, false, nil)
	if err != nil {
		t.Fatalf("Failed to create engine: %v", err)
	}
	eng.BasePath = tmpDir // Force BasePath to temp dir so "save" folder is inside it
	eng.GameDir = "data"

	// Register words (required for 'set' command)
	eng.RegisterWords()

	// Create the "save" directory
	saveDir := eng.getGameSaveFolderPath()
	if err := os.MkdirAll(saveDir, 0755); err != nil {
		t.Fatalf("Failed to create save dir: %v", err)
	}

	// Create a save file "testsave.if"
	savePath := filepath.Join(saveDir, "testsave.if")
	if err := os.WriteFile(savePath, []byte("some save data"), 0644); err != nil {
		t.Fatalf("Failed to create save file: %v", err)
	}

	// Create destination "current" file/dir so it can be overwritten.
	currentPath := eng.getCurrentFilePath()
	if err := os.MkdirAll(filepath.Dir(currentPath), 0755); err != nil {
		t.Fatalf("Failed to create current dir: %v", err)
	}

	// Run loadGame
	eng.loadGame("testsave")

	// Verify global variable set by callback
	val, ok := eng.readKeyValue(eng.getCurrentFilePath(), "$on_load_triggered_load")
	if !ok || val != "1" {
		t.Errorf("Expected $on_load_triggered_load to be '1', got '%s' (ok=%v)", val, ok)
	}
}
