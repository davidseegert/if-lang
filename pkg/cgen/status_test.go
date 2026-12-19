package cgen

import (
	"strings"
	"testing"
)

func statusTestProject(t *testing.T, config string) string {
	t.Helper()
	return writeTestProject(t, map[string]string{
		"config.if":        "$ _prompt \"> \"\n$ _start_room \"#_main\"\n" + config,
		"variables.if":     "$ score 7\n$ status_runs 0\n",
		"rooms/_main.if":   "Main room.\n! bump\n    : set $$score + 1 $$score\n    Score: $$score\n! check\n    Runs: $$status_runs\n! quit\n    : quit\n",
		"words/_status.if": "^ _status\n    : set $$status_runs + 1 $$status_runs\n    STATUS: $$score\n",
	})
}

func TestCGenStatusLineConfigGating(t *testing.T) {
	t.Run("enabled", func(t *testing.T) {
		dir := statusTestProject(t, "$ _status true\n")
		res, err := Compile(CompileOptions{GameDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		out := compileAndRunC(t, res.CSource, t.TempDir(), "check\nbump\nquit\n")
		if !strings.Contains(out, "STATUS: 7") || !strings.Contains(out, "STATUS: 8") {
			t.Fatalf("expected status lines in C output, got:\n%s", out)
		}
		if !strings.Contains(out, "Runs: 1") {
			t.Fatalf("expected _status callback to execute, got:\n%s", out)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		for _, cfg := range []string{"", "$ _status false\n", "$ _status yes\n"} {
			dir := statusTestProject(t, cfg)
			res, err := Compile(CompileOptions{GameDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			out := compileAndRunC(t, res.CSource, t.TempDir(), "check\nbump\nquit\n")
			if strings.Contains(out, "STATUS:") {
				t.Fatalf("status should be skipped for %q, got:\n%s", cfg, out)
			}
			if !strings.Contains(out, "Runs: 0") {
				t.Fatalf("_status callback should not execute for %q, got:\n%s", cfg, out)
			}
		}
	})
}
