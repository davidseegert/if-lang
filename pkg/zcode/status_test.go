package zcode

import (
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/internal/testvm"
)

func TestStatusCallbackZMachine(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if":        "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"variables.if":     "$ score 7\n",
		"rooms/_main.if":   "Main room.\n! go\n    : goto #hall\n! bump\n    : set $score + 1 $score\n! restart\n    : reset\n! quit\n    : quit\n",
		"rooms/hall.if":    "Hall.\n! restart\n    : reset\n! quit\n    : quit\n",
		"words/_status.if": "^ _status\n    ROOM: $_room Score: $score\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir, Version: 5})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out, status, err := testvm.RunZMachineWithStatus(res.StoryBytes, []string{"bump", "go", "restart", "quit"})
	if err != nil {
		t.Fatalf("RunZMachineWithStatus: %v\nOutput:\n%s\nStatus:\n%s", err, out, status)
	}
	if strings.Contains(out, "ROOM:") || strings.Contains(out, "STATUS") {
		t.Fatalf("status text should not appear in main output:\n%s", out)
	}
	if status != "ROOM: #_main Score: 7" {
		t.Fatalf("unexpected final status line after restart %q", status)
	}
}
