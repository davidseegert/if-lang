//go:build !js

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEphemeralCurrentStateKeepsSaveSlotsOnDisk(t *testing.T) {
	baseDir, gameDir := setupLoggerTestGame(t)

	mock := NewTestMockIO("")
	e, err := NewEngine(mock, gameDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	e.BasePath = baseDir
	e.GameDir = "data"
	e.UseEphemeralCurrentState()

	if resumed := e.ResumeSession("EN"); resumed {
		t.Fatal("expected a fresh session")
	}

	currentPath := filepath.Join(baseDir, "save", "data", "_current.if")
	if _, err := os.Stat(currentPath); !os.IsNotExist(err) {
		t.Fatalf("_current.if must not be written to disk, stat err=%v", err)
	}

	e.RunTurn("take lamp")
	if out := strings.Join(mock.Output, ""); !strings.Contains(out, "You take the lamp.") {
		t.Fatalf("expected take lamp output, got:\n%s", out)
	}
	if _, err := os.Stat(currentPath); !os.IsNotExist(err) {
		t.Fatalf("_current.if must remain off disk during play, stat err=%v", err)
	}

	e.saveGame("slot1")
	slotPath := filepath.Join(baseDir, "save", "data", "slot1.if")
	slotData, err := os.ReadFile(slotPath)
	if err != nil {
		t.Fatalf("save slot should be written to disk: %v", err)
	}
	if !strings.Contains(string(slotData), "@lamp$_location") {
		t.Fatalf("expected slot snapshot to contain lamp inventory state, got:\n%s", string(slotData))
	}

	e.RunTurn("go hall")
	if room, _ := e.ReadKeyValueDirect("$_room"); room != "#hall" {
		t.Fatalf("expected room #hall after move, got %q", room)
	}
	if out := strings.Join(mock.Output, ""); !strings.Contains(out, "You are in the hall.") {
		t.Fatalf("expected hall output, got:\n%s", out)
	}

	e.loadGame("slot1")
	if room, _ := e.ReadKeyValueDirect("$_room"); room != "#_main" {
		t.Fatalf("expected loaded room #_main, got %q", room)
	}
	if _, err := os.Stat(currentPath); !os.IsNotExist(err) {
		t.Fatalf("loadGame must keep active state in RAM, stat err=%v", err)
	}
}
