package jsgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSGenStatusCallback(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if":        "$ _prompt \"> \"\n$ _start_room \"#_main\"\n$ _status false\n",
		"variables.if":     "$ score 7\n",
		"rooms/_main.if":   "Main room.\n! bump\n    : set $$score + 1 $$score\n! quit\n    : quit\n",
		"words/_status.if": "^ _status\n    <# bold #>STATUS<# /bold #>: $$score\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "game.js"), []byte(res.JSSource), 0644); err != nil {
		t.Fatal(err)
	}
	script := `const IFGame = require('./game.js');
var statuses = [];
var out = '';
var g = IFGame.create({
    onOutput: function (s) { out += s; },
    onStatus: function (s) { statuses.push(s); }
});
g.start();
g.sendInput('bump');
g.sendInput('quit');

var plainOut = '';
var g2 = IFGame.create({
    onOutput: function (s) { plainOut += s; }
});
g2.start();
g2.sendInput('quit');
process.stdout.write(JSON.stringify({ statuses: statuses, out: out, plainOut: plainOut }));
`
	out := runNodeScript(t, workDir, script)
	var parsed struct {
		Statuses []string `json:"statuses"`
		Out      string   `json:"out"`
		PlainOut string   `json:"plainOut"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, out)
	}
	if len(parsed.Statuses) != 2 {
		t.Fatalf("expected 2 status updates, got %#v", parsed.Statuses)
	}
	if parsed.Statuses[0] != "<# bold #>STATUS<# /bold #>: 7" {
		t.Fatalf("unexpected initial status %q", parsed.Statuses[0])
	}
	if parsed.Statuses[1] != "<# bold #>STATUS<# /bold #>: 8" {
		t.Fatalf("unexpected updated status %q", parsed.Statuses[1])
	}
	if strings.Contains(parsed.Out, "STATUS") {
		t.Fatalf("status text must not enter main output:\n%s", parsed.Out)
	}
	if strings.Contains(parsed.PlainOut, "STATUS") {
		t.Fatalf("status text must not enter plain output when host lacks onStatus:\n%s", parsed.PlainOut)
	}
}
