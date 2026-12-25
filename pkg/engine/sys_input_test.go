//go:build !js

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type memSysInputStorage struct {
	files map[string][]byte
}

func (m *memSysInputStorage) Read(path string) ([]byte, error) {
	d, ok := m.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), d...), nil
}

func (m *memSysInputStorage) Write(path string, data []byte) error {
	m.files[path] = append([]byte(nil), data...)
	return nil
}

func (m *memSysInputStorage) Delete(path string) error {
	delete(m.files, path)
	return nil
}

func (m *memSysInputStorage) Exists(path string) bool {
	_, ok := m.files[path]
	return ok
}

func (m *memSysInputStorage) Rename(oldPath, newPath string) error {
	m.files[newPath] = m.files[oldPath]
	delete(m.files, oldPath)
	return nil
}

func TestSysInputBehavior(t *testing.T) {
	gameDir := t.TempDir()
	for rel, content := range map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n$ _language \"EN\"\n",
		"rooms/_main.if": `$ name ""
Start: $_input
! Go <word$dir>
    Mixed: $_input
    > <text$name>
    AfterPrompt: $_input / $name
! trywrite
    : set $_input "hack"
    AfterWrite: $_input
! restart
    : reset
    AfterReset: $_input
! quit
    : quit
`,
	} {
		full := filepath.Join(gameDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	inputs := strings.Join([]string{
		"  Go North  ",
		"Alice Smith",
		"trywrite",
		"restart",
		"quit",
	}, "\n") + "\n"

	mockIO := NewTestMockIO(inputs)
	e, err := NewEngineWithStorage(mockIO, gameDir, false, false, nil, &memSysInputStorage{files: make(map[string][]byte)})
	if err != nil {
		t.Fatalf("NewEngineWithStorage: %v", err)
	}
	e.BasePath = filepath.Dir(gameDir)
	e.GameDir = filepath.Base(gameDir)
	e.SaveDir = t.TempDir()
	e.Run("EN")

	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{
		"Start:",
		"Mixed: Go North",
		"AfterPrompt: Go North / Alice Smith",
		"ERROR: System variable [$_input] is read-only.",
		"AfterWrite: trywrite",
		"AfterReset:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q\n--- got ---\n%s", want, out)
		}
	}
	if strings.Contains(out, "AfterReset: restart") {
		t.Errorf("expected $_input to clear on reset, got:\n%s", out)
	}
}
