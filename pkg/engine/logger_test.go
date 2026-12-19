//go:build !js

package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseLogModeAndNormalizeLogArgs(t *testing.T) {
	valid := []struct {
		in   string
		want LogMode
	}{
		{"", LogModeOff},
		{"off", LogModeOff},
		{"OFF", LogModeOff},
		{"full", LogModeFull},
		{" FULL ", LogModeFull},
		{"misses", LogModeMisses},
		{"inputs", LogModeInputs},
	}
	for _, tc := range valid {
		got, err := ParseLogMode(tc.in)
		if err != nil {
			t.Errorf("ParseLogMode(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ParseLogMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if _, err := ParseLogMode("bogus"); err == nil {
		t.Errorf("ParseLogMode(\"bogus\") expected error, got nil")
	}

	argCases := []struct {
		in   []string
		want []string
	}{
		{
			in:   []string{"--log"},
			want: []string{"--log=full"},
		},
		{
			in:   []string{"-log", "--game", "data"},
			want: []string{"--log=full", "--game", "data"},
		},
		{
			in:   []string{"--log", "misses", "--game", "data"},
			want: []string{"--log", "misses", "--game", "data"},
		},
		{
			in:   []string{"-log=inputs", "--debug"},
			want: []string{"-log=inputs", "--debug"},
		},
	}
	for _, tc := range argCases {
		got := NormalizeLogArgs(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("NormalizeLogArgs(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func setupLoggerTestGame(t *testing.T) (baseDir, gameDir string) {
	t.Helper()
	baseDir = t.TempDir()
	gameDir = filepath.Join(baseDir, "data")
	roomsDir := filepath.Join(gameDir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatalf("mkdir rooms: %v", err)
	}

	configIF := strings.Join([]string{
		`$ _start_room "#_main"`,
		`$ _message_unknown_command "Unknown command."`,
		`$ _message_object_not_found "Object not found."`,
		`$ _message_cant_do_that "Cannot do that."`,
		`$ _message_inventory_empty "Inventory empty."`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(gameDir, "config.if"), []byte(configIF), 0644); err != nil {
		t.Fatalf("write config.if: %v", err)
	}

	mainIF := strings.Join([]string{
		`Welcome to the lobby. <# image lobby.png #>`,
		`@ lamp`,
		`    ! take`,
		`        : player_take @lamp`,
		`        You take the lamp.`,
		`! go hall`,
		`    : goto #hall`,
		`    You walk into the hall.`,
		`! inv`,
		`    : player_inventory_print`,
		`! ask`,
		`    > Which way?`,
		`        1 Left`,
		`            You go left.`,
		`        2 Right`,
		`            You go right.`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(mainIF), 0644); err != nil {
		t.Fatalf("write _main.if: %v", err)
	}

	hallIF := "You are in the hall.\n"
	if err := os.WriteFile(filepath.Join(roomsDir, "hall.if"), []byte(hallIF), 0644); err != nil {
		t.Fatalf("write hall.if: %v", err)
	}

	return baseDir, gameDir
}

func readSingleLogFile(t *testing.T, logDir string) (string, string) {
	t.Helper()
	entries, err := os.ReadDir(logDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", logDir, err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 log file in %s, got %d", logDir, len(entries))
	}
	path := filepath.Join(logDir, entries[0].Name())
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	return entries[0].Name(), string(data)
}

func TestSessionLoggerModes(t *testing.T) {
	t.Run("full mode", func(t *testing.T) {
		baseDir, gameDir := setupLoggerTestGame(t)
		mockIO := NewTestMockIO("inv\nfrob\ngo hall\n")
		e, err := NewEngine(mockIO, gameDir, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e.BasePath = baseDir
		e.GameDir = "data"
		e.SetDebug(false) // logging must work without --debug

		if err := e.SetLogConfig(LogConfig{Mode: LogModeFull, Name: "alice"}); err != nil {
			if !DevMode {
				t.Fatalf("SetLogConfig unexpected error: %v", err)
			}
			t.Fatalf("SetLogConfig: %v", err)
		}
		e.Run("EN")

		logDir := filepath.Join(baseDir, "log")
		if !DevMode {
			if _, err := os.Stat(logDir); !os.IsNotExist(err) {
				t.Fatalf("expected no log dir in non-dev build, stat err=%v", err)
			}
			return
		}

		if _, err := os.Stat("log.txt"); err == nil {
			t.Fatalf("unexpected legacy log.txt created")
		}

		name, content := readSingleLogFile(t, logDir)
		if !strings.HasPrefix(name, "alice_") || !strings.HasSuffix(name, ".log") {
			t.Errorf("unexpected log filename %q", name)
		}
		for _, want := range []string{
			"# session:",
			"| game: data | mode: full | name: alice",
			"--- [intro] #_main ---",
			"Welcome to the lobby.",
			"--- [turn 1] #_main ---",
			"> inv",
			"Inventory empty.",
			"--- [turn 2] #_main ---",
			"> frob",
			"[miss: _message_unknown_command]",
			"--- [turn 3] #_main -> #hall ---",
			"> go hall",
			"You walk into the hall.",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("full log missing %q\n--- LOG ---\n%s", want, content)
			}
		}
		if strings.Contains(content, "<# image") {
			t.Errorf("full log should filter protocol tags, got:\n%s", content)
		}
	})

	t.Run("full mode choice answer", func(t *testing.T) {
		if !DevMode {
			t.Skip("dev build only")
		}
		baseDir, gameDir := setupLoggerTestGame(t)
		mockIO := NewTestMockIO("ask\n1\n")
		e, err := NewEngine(mockIO, gameDir, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e.BasePath = baseDir
		e.GameDir = "data"
		if err := e.SetLogConfig(LogConfig{Mode: LogModeFull}); err != nil {
			t.Fatalf("SetLogConfig: %v", err)
		}
		e.Run("EN")

		_, content := readSingleLogFile(t, filepath.Join(baseDir, "log"))
		for _, want := range []string{
			"--- [turn 1] #_main ---",
			"> ask",
			"Which way?",
			"--- [turn 2] #_main ---",
			"> 1",
			"You go left.",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("expected %q logged in full mode, got:\n%s", want, content)
			}
		}
	})

	t.Run("misses mode", func(t *testing.T) {
		if !DevMode {
			t.Skip("dev build only")
		}
		baseDir, gameDir := setupLoggerTestGame(t)
		mockIO := NewTestMockIO("inv\ntake lamp\nkick lamp\ntake key\nfrob\n")
		e, err := NewEngine(mockIO, gameDir, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e.BasePath = baseDir
		e.GameDir = "data"
		if err := e.SetLogConfig(LogConfig{Mode: LogModeMisses}); err != nil {
			t.Fatalf("SetLogConfig: %v", err)
		}
		e.Run("EN")

		_, content := readSingleLogFile(t, filepath.Join(baseDir, "log"))
		for _, want := range []string{
			"[turn 3] #_main | > kick lamp | _message_cant_do_that (cmd=kick obj=lamp)",
			"[turn 4] #_main | > take key | _message_object_not_found (cmd=take obj=key)",
			"[turn 5] #_main | > frob | _message_unknown_command",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("misses log missing %q\n--- LOG ---\n%s", want, content)
			}
		}
		for _, unwanted := range []string{"> inv", "> take lamp", "Inventory empty.", "You take the lamp."} {
			if strings.Contains(content, unwanted) {
				t.Errorf("misses log should not contain %q\n--- LOG ---\n%s", unwanted, content)
			}
		}
	})

	t.Run("inputs mode", func(t *testing.T) {
		if !DevMode {
			t.Skip("dev build only")
		}
		baseDir, gameDir := setupLoggerTestGame(t)
		mockIO := NewTestMockIO("take lamp\nask\n2\ngo hall\n")
		e, err := NewEngine(mockIO, gameDir, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e.BasePath = baseDir
		e.GameDir = "data"
		if err := e.SetLogConfig(LogConfig{Mode: LogModeInputs}); err != nil {
			t.Fatalf("SetLogConfig: %v", err)
		}
		e.Run("EN")

		_, content := readSingleLogFile(t, filepath.Join(baseDir, "log"))
		for _, want := range []string{
			"# #_main",
			"> take lamp",
			"> ask",
			"> 2",
			"> go hall",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("inputs log missing %q\n--- LOG ---\n%s", want, content)
			}
		}
		for _, unwanted := range []string{"You take the lamp.", "You go right.", "You walk into the hall."} {
			if strings.Contains(content, unwanted) {
				t.Errorf("inputs log should not contain narrative output %q\n--- LOG ---\n%s", unwanted, content)
			}
		}
	})

	t.Run("_log and _note require --debug and preserve note text", func(t *testing.T) {
		if !DevMode {
			t.Skip("dev build only")
		}
		// 1. Without --debug, _log and _note are ignored (unknown commands).
		baseDir1, gameDir1 := setupLoggerTestGame(t)
		mock1 := NewTestMockIO("_log full no_debug\n_note ignored\n")
		e1, err := NewEngine(mock1, gameDir1, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e1.BasePath = baseDir1
		e1.GameDir = "data"
		e1.SetDebug(false)
		e1.Run("EN")
		if _, err := os.Stat(filepath.Join(baseDir1, "log")); !os.IsNotExist(err) {
			t.Fatalf("expected _log without --debug to not create log dir")
		}

		// 2. With --debug, _log and _note control logging mid-session.
		baseDir2, gameDir2 := setupLoggerTestGame(t)
		mock2 := NewTestMockIO("_log full testrun\ntake lamp\n_note Fix door's lock!\n_log misses\nfrob\n_log off\ntake key\n")
		e2, err := NewEngine(mock2, gameDir2, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e2.BasePath = baseDir2
		e2.GameDir = "data"
		e2.SetDebug(true)
		e2.Run("EN")

		name, content := readSingleLogFile(t, filepath.Join(baseDir2, "log"))
		if !strings.HasPrefix(name, "testrun_") {
			t.Errorf("expected testrun_ prefix, got %q", name)
		}
		if !strings.Contains(content, "[note | turn ") ||
			!strings.Contains(content, "| #_main] Fix door's lock!") {
			t.Errorf("expected raw note text in log, got:\n%s", content)
		}
		if !strings.Contains(content, "# mode: misses") {
			t.Errorf("expected mode switch marker in log, got:\n%s", content)
		}
		if !strings.Contains(content, "> frob | _message_unknown_command") {
			t.Errorf("expected frob miss after switching to misses mode, got:\n%s", content)
		}
		for _, meta := range []string{"> _log", "> _note", "> take key"} {
			if strings.Contains(content, meta) {
				t.Errorf("log should not record %q as a game turn:\n%s", meta, content)
			}
		}
	})

	t.Run("name sanitization", func(t *testing.T) {
		if !DevMode {
			t.Skip("dev build only")
		}
		baseDir, gameDir := setupLoggerTestGame(t)
		mockIO := NewTestMockIO("inv\n")
		e, err := NewEngine(mockIO, gameDir, false, false, nil)
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		e.BasePath = baseDir
		e.GameDir = "data"
		if err := e.SetLogConfig(LogConfig{Mode: LogModeInputs, Name: "../bad name!"}); err != nil {
			t.Fatalf("SetLogConfig: %v", err)
		}
		e.Run("EN")

		name, _ := readSingleLogFile(t, filepath.Join(baseDir, "log"))
		if !strings.HasPrefix(name, "bad_name_") || !strings.HasSuffix(name, ".log") {
			t.Errorf("expected sanitized filename bad_name_<timestamp>.log, got %q", name)
		}
	})
}
