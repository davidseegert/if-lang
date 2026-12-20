package engine

import (
	"strings"
	"testing"
)

func TestMissingMainRoomBootsAsEmpty(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"commands.if": "! ping\n    PONG\n",
	})

	e.bootstrapRuntime("EN")
	e.initNewGame()

	if !e.Running {
		t.Fatalf("expected game to keep running with missing _main.if")
	}
	if got := e.CurrentRoomName(); got != "#_main" {
		t.Fatalf("expected current room #_main, got %q", got)
	}

	out := strings.Join(mockIO.Output, "")
	if strings.Contains(out, "ERROR") || strings.Contains(out, "Error reading file") {
		t.Fatalf("unexpected boot error for missing _main.if: %q", out)
	}

	mockIO.Output = nil
	e.RunTurn("ping")
	if got := strings.Join(mockIO.Output, ""); !strings.Contains(got, "PONG") {
		t.Fatalf("expected global command to run with empty room, got %q", got)
	}
}

func TestMissingMainRoomAllowsGotoMain(t *testing.T) {
	e, _ := setupTempGame(t, map[string]string{
		"commands.if": "! start\n    : goto #_main\n",
	})

	e.bootstrapRuntime("EN")
	e.initNewGame()
	e.RunTurn("start")

	if got := e.CurrentRoomName(); got != "#_main" {
		t.Fatalf("expected goto #_main to succeed with empty room, got %q", got)
	}
}
