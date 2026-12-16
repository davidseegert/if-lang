package engine

import (
	"io/fs"
	"strings"
	"testing"
)

func TestMemoryFSBasicOperations(t *testing.T) {
	memFS := NewMemoryFS(map[string]string{
		"config.if":      "$ _start_room \"#_main\"\n",
		"rooms/_main.if": "Main room\n",
		"rooms/attic.if": "Attic room\n",
	})

	data, err := fs.ReadFile(memFS, "rooms/_main.if")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "Main room\n" {
		t.Fatalf("unexpected file content: %q", string(data))
	}

	entries, err := fs.ReadDir(memFS, "rooms")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 2 || entries[0].Name() != "_main.if" || entries[1].Name() != "attic.if" {
		t.Fatalf("unexpected rooms entries: %#v", entries)
	}

	var walked []string
	if err := fs.WalkDir(memFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			walked = append(walked, path)
		}
		return nil
	}); err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
	if len(walked) != 3 {
		t.Fatalf("expected 3 files from WalkDir, got %v", walked)
	}

	if _, err := fs.ReadFile(memFS, "rooms/missing.if"); err == nil {
		t.Fatalf("expected error reading missing file")
	}
}

func TestMemoryFSReplace(t *testing.T) {
	memFS := NewMemoryFS(map[string]string{
		"rooms/_main.if": "Old room\n",
		"rooms/old.if":   "Old room file\n",
	})
	memFS.Replace(map[string]string{
		"rooms/_main.if": "Updated room\n",
		"rooms/new.if":   "New room file\n",
	})

	data, err := fs.ReadFile(memFS, "rooms/_main.if")
	if err != nil {
		t.Fatalf("ReadFile after replace: %v", err)
	}
	if string(data) != "Updated room\n" {
		t.Fatalf("unexpected replaced content: %q", string(data))
	}
	if _, err := fs.ReadFile(memFS, "rooms/old.if"); err == nil {
		t.Fatalf("expected removed file to be gone")
	}
	if _, err := fs.ReadFile(memFS, "rooms/new.if"); err != nil {
		t.Fatalf("expected new file to exist: %v", err)
	}
	entries, err := fs.ReadDir(memFS, "rooms")
	if err != nil {
		t.Fatalf("ReadDir after replace: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 room entries after replace, got %d", len(entries))
	}
}

func TestEngineHotReloadWithMemoryFS(t *testing.T) {
	memFS := NewMemoryFS(map[string]string{
		"rooms/_main.if": "Old room text.\n\n! peek\n    : look\n\n! north\n    : goto #attic\n",
		"rooms/attic.if": "Attic text.\n\n! south\n    : goto #_main\n",
	})
	mockIO := NewTestMockIO("")
	e, err := NewEngineWithFS(mockIO, "data", memFS, false, false, nil, newMemStorage())
	if err != nil {
		t.Fatalf("NewEngineWithFS: %v", err)
	}
	e.BasePath = "/"
	e.bootstrapRuntime("EN")
	e.initNewGame()
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "Old room text.") {
		t.Fatalf("missing initial room output: %s", out)
	}

	memFS.Replace(map[string]string{
		"rooms/_main.if": "Edited room text.\n\n! peek\n    : look\n\n! north\n    : goto #attic\n",
		"rooms/attic.if": "Edited attic text.\n\n! south\n    : goto #_main\n",
	})
	mockIO.Output = nil
	e.RunTurn("peek")
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "Edited room text.") {
		t.Fatalf("expected edited room text after reload, got: %s", out)
	}
	if !strings.Contains(e.CurrentRoomName(), "_main") {
		t.Fatalf("expected game state to remain in _main, got %q", e.CurrentRoomName())
	}
}

func TestEngineWithMemoryFS(t *testing.T) {
	memFS := NewMemoryFS(map[string]string{
		"rooms/_main.if": "You are in the main room.\n\n! north\n    : goto #attic\n",
		"rooms/attic.if": "You climb into the attic.\n\n! south\n    : goto #_main\n",
	})
	mockIO := NewTestMockIO("north\nlook\n")
	e, err := NewEngineWithFS(mockIO, "data", memFS, false, false, nil, newMemStorage())
	if err != nil {
		t.Fatalf("NewEngineWithFS: %v", err)
	}
	e.BasePath = "/"
	e.Run("EN")

	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "You are in the main room.") {
		t.Errorf("missing starting room output: %s", out)
	}
	if !strings.Contains(out, "You climb into the attic.") {
		t.Errorf("missing navigated room output: %s", out)
	}
}
