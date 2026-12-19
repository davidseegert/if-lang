package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeStatusTestProject(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"config.if":        "$ _prompt \"> \"\n$ _start_room \"#_main\"\n" + config,
		"variables.if":     "$ score 7\n$ status_runs 0\n",
		"rooms/_main.if":   "Main room.\n! bump\n    : set $score + 1 $score\n    Score: $score\n! check\n    Runs: $status_runs\n! quit\n    : quit\n",
		"words/_status.if": "^ _status\n    : set $status_runs + 1 $status_runs\n    STATUS: $score\n",
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	return dir
}

func runStatusTestEngine(t *testing.T, gameDir string) string {
	t.Helper()
	input := "check\nbump\nquit\n"
	mockIO := NewTestMockIO(input)
	e, err := NewEngineWithStorage(mockIO, gameDir, false, false, nil, &memStatusStorage{files: make(map[string][]byte)})
	if err != nil {
		t.Fatalf("NewEngineWithStorage: %v", err)
	}
	e.BasePath = filepath.Dir(gameDir)
	e.GameDir = filepath.Base(gameDir)
	e.SaveDir = t.TempDir()
	e.Run("EN")
	return strings.Join(mockIO.Output, "")
}

type memStatusStorage struct {
	files map[string][]byte
}

func (m *memStatusStorage) Read(path string) ([]byte, error) {
	d, ok := m.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), d...), nil
}
func (m *memStatusStorage) Write(path string, data []byte) error {
	m.files[path] = append([]byte(nil), data...)
	return nil
}
func (m *memStatusStorage) Delete(path string) error {
	delete(m.files, path)
	return nil
}
func (m *memStatusStorage) Exists(path string) bool {
	_, ok := m.files[path]
	return ok
}
func (m *memStatusStorage) Rename(oldPath, newPath string) error {
	m.files[newPath] = m.files[oldPath]
	delete(m.files, oldPath)
	return nil
}

func TestStatusCallbackEnabledByConfig(t *testing.T) {
	dir := writeStatusTestProject(t, "$ _status true\n")
	out := runStatusTestEngine(t, dir)
	if !strings.Contains(out, "STATUS: 7") || !strings.Contains(out, "STATUS: 8") {
		t.Fatalf("expected status lines for both turns, got:\n%s", out)
	}
	// Three turns (check, bump, quit) each run _status once before the prompt.
	if !strings.Contains(out, "Runs: 1") {
		t.Fatalf("expected callback side effect before check, got:\n%s", out)
	}
}

func TestStatusCallbackSkippedWhenNotTrue(t *testing.T) {
	for _, cfg := range []string{"", "$ _status false\n", "$ _status 1\n", "$ _status yes\n"} {
		t.Run(strings.TrimSpace(cfg), func(t *testing.T) {
			dir := writeStatusTestProject(t, cfg)
			out := runStatusTestEngine(t, dir)
			if strings.Contains(out, "STATUS:") {
				t.Fatalf("status callback should not print when config %q, got:\n%s", cfg, out)
			}
			if strings.Contains(out, "Runs: 1") {
				t.Fatalf("status callback should not execute when config %q, got:\n%s", cfg, out)
			}
			if !strings.Contains(out, "Runs: 0") {
				t.Fatalf("expected side-effect variable untouched, got:\n%s", out)
			}
		})
	}
}
