//go:build !js

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOneShotSessionResumeResetAndAppendLog(t *testing.T) {
	baseDir, gameDir := setupLoggerTestGame(t)
	callbacksDir := filepath.Join(gameDir, "callbacks")
	if err := os.MkdirAll(callbacksDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(callbacksDir, "on_load.if"), []byte("^ on_load\n\tONLOAD_BANNER\n"), 0644); err != nil {
		t.Fatal(err)
	}

	runOneShot := func(session string, reset bool, cmd string, logMode LogMode) (string, bool) {
		mock := NewTestMockIO("")
		e, err := NewEngine(mock, gameDir, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e.BasePath = baseDir
		e.GameDir = "data"
		e.SessionID = session
		if reset {
			if err := e.ResetSession(); err != nil {
				t.Fatalf("ResetSession: %v", err)
			}
		}
		if DevMode && logMode != LogModeOff {
			if err := e.SetLogConfig(LogConfig{Mode: logMode, Append: true, Reset: reset}); err != nil {
				t.Fatalf("SetLogConfig: %v", err)
			}
			defer e.CloseLogger()
		}
		resumed := e.ResumeSession("EN")
		if cmd != "" {
			e.RunTurn(cmd)
		}
		return strings.Join(mock.Output, ""), resumed
	}

	// 1. Fresh init with empty cmd: prints intro + onLoad, creates session save.
	out1, resumed1 := runOneShot("bot1", true, "", LogModeFull)
	if resumed1 {
		t.Fatalf("expected fresh init, got resumed=true")
	}
	if !strings.Contains(out1, "Welcome to the lobby.") || !strings.Contains(out1, "ONLOAD_BANNER") {
		t.Errorf("expected intro and onLoad on init, got:\n%s", out1)
	}

	// 2. Turn 1: silent resume (no intro, no onLoad), take lamp.
	out2, resumed2 := runOneShot("bot1", false, "take lamp", LogModeFull)
	if !resumed2 {
		t.Fatalf("expected resumed=true on turn 1")
	}
	if strings.Contains(out2, "Welcome to the lobby.") || strings.Contains(out2, "ONLOAD_BANNER") {
		t.Errorf("silent resume should not re-print intro or onLoad:\n%s", out2)
	}
	if !strings.Contains(out2, "You take the lamp.") {
		t.Errorf("expected take lamp output, got:\n%s", out2)
	}

	// 3. Turn 2 & 3: multi-turn choice across separate engine instances.
	out3, _ := runOneShot("bot1", false, "ask", LogModeFull)
	if !strings.Contains(out3, "Which way?") {
		t.Errorf("expected choice prompt, got:\n%s", out3)
	}
	out4, _ := runOneShot("bot1", false, "99", LogModeFull)
	if !strings.Contains(out4, "Which way?") {
		t.Errorf("expected invalid choice to re-prompt, got:\n%s", out4)
	}
	out5, _ := runOneShot("bot1", false, "2", LogModeFull)
	if !strings.Contains(out5, "You go right.") {
		t.Errorf("expected choice option 2 branch, got:\n%s", out5)
	}

	// 4. Turn 4: move to #hall and verify persisted inventory & room.
	out6, _ := runOneShot("bot1", false, "go hall", LogModeFull)
	if !strings.Contains(out6, "You are in the hall.") {
		t.Errorf("expected hall room output, got:\n%s", out6)
	}

	if DevMode {
		logPath := filepath.Join(baseDir, "log", "bot1.log")
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", logPath, err)
		}
		logText := string(data)
		if strings.Count(logText, "# session:") != 1 {
			t.Errorf("expected single # session header in appended log, got:\n%s", logText)
		}
		for _, want := range []string{
			"--- [intro] #_main ---",
			"--- [turn 1] #_main ---",
			"> take lamp",
			"--- [turn 2] #_main ---",
			"> ask",
			"--- [turn 3] #_main ---",
			"> 99",
			"--- [turn 4] #_main ---",
			"> 2",
			"--- [turn 5] #_main -> #hall ---",
			"> go hall",
		} {
			if !strings.Contains(logText, want) {
				t.Errorf("appended session log missing %q:\n%s", want, logText)
			}
		}
	}

	// 5. Reset wipes session save and starts fresh.
	outReset, resumedReset := runOneShot("bot1", true, "", LogModeFull)
	if resumedReset {
		t.Fatalf("expected reset to start a fresh session")
	}
	if !strings.Contains(outReset, "Welcome to the lobby.") {
		t.Errorf("expected intro after reset, got:\n%s", outReset)
	}
}
