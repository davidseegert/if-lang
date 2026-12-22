package engine

import (
	"path/filepath"
	"testing"
)

func TestStorageLayout(t *testing.T) {
	t.Run("absolute game dir places save and users next to project folder", func(t *testing.T) {
		tmp := t.TempDir()
		gameDir := filepath.Join(tmp, "my_game", "data")
		e, err := NewEngine(NewTestMockIO(""), gameDir, false, true, nil)
		if err != nil {
			t.Fatalf("NewEngine failed: %v", err)
		}
		project := filepath.Join(tmp, "my_game")
		if got, want := e.getGameFolderPath(), gameDir; got != want {
			t.Errorf("getGameFolderPath() = %q, want %q", got, want)
		}
		if got, want := e.getSaveFolderPath(), filepath.Join(project, "save"); got != want {
			t.Errorf("getSaveFolderPath() = %q, want %q", got, want)
		}
		if got, want := e.getGameSaveFolderPath(), filepath.Join(project, "save", "data"); got != want {
			t.Errorf("getGameSaveFolderPath() = %q, want %q", got, want)
		}
		if got, want := e.getUsersPath(), filepath.Join(project, "users", "data"); got != want {
			t.Errorf("getUsersPath() = %q, want %q", got, want)
		}
	})

	t.Run("nested relative game dir uses basename namespace", func(t *testing.T) {
		base, name := storageLayout(filepath.Join("if-demos", "kontor", "data"), "")
		if name != "data" {
			t.Errorf("storage name = %q, want data", name)
		}
		if filepath.Base(base) != "kontor" {
			t.Errorf("storage base = %q, want .../kontor", base)
		}
	})

	t.Run("BasePath isolation preserved", func(t *testing.T) {
		tmp := t.TempDir()
		e, err := NewEngine(NewTestMockIO(""), "data", false, true, nil)
		if err != nil {
			t.Fatalf("NewEngine failed: %v", err)
		}
		e.BasePath = tmp
		if got, want := e.getGameSaveFolderPath(), filepath.Join(tmp, "save", "data"); got != want {
			t.Errorf("getGameSaveFolderPath() = %q, want %q", got, want)
		}
		if got, want := e.getUsersPath(), filepath.Join(tmp, "users", "data"); got != want {
			t.Errorf("getUsersPath() = %q, want %q", got, want)
		}
	})

	t.Run("dot game dir preserves root-level save storage", func(t *testing.T) {
		tmp := t.TempDir()
		e, err := NewEngine(NewTestMockIO(""), ".", false, true, nil)
		if err != nil {
			t.Fatalf("NewEngine failed: %v", err)
		}
		e.BasePath = tmp
		if got, want := e.getGameSaveFolderPath(), filepath.Join(tmp, "save"); got != want {
			t.Errorf("getGameSaveFolderPath() = %q, want %q", got, want)
		}
		if got, want := e.getUsersPath(), filepath.Join(tmp, "users"); got != want {
			t.Errorf("getUsersPath() = %q, want %q", got, want)
		}
	})
}
