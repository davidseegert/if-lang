//go:build !js

package engine

import (
	"strings"
	"testing"
)

func setupPreControlEngine(t *testing.T, enabled bool) (*Engine, *TestMockIO) {
	t.Helper()
	cfg := "$ _pre_control_codes false\n"
	if enabled {
		cfg = "$ _pre_control_codes true\n"
	}
	e, mockIO := setupTempGame(t, map[string]string{
		"config.if":      cfg,
		"rooms/_main.if": "Start\n",
		"variables.if":   "$ name \"Welt\"\n",
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")
	mockIO.Output = nil
	return e, mockIO
}

func TestPreControlCodesDefaultOff(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": "Start\n",
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")
	mockIO.Output = nil

	e.interpret("|  A\n|  B\nAfter")
	out := strings.Join(mockIO.Output, "")
	if strings.Contains(out, "[[PRE_START]]") || strings.Contains(out, "[[PRE_END]]") {
		t.Fatalf("expected no PRE control codes when disabled, got:\n%s", out)
	}
	if out != "  A\n  B\nAfter\n" {
		t.Fatalf("unexpected output when disabled: %q", out)
	}
}

func TestPreControlCodesWrapContiguousBlocks(t *testing.T) {
	e, mockIO := setupPreControlEngine(t, true)

	e.interpret(`? = 1 0
    |HIDDEN
~
    |  [A] -- [B]
    |      |
|  Wert: $name
Normal
|  Second
|  Block
`)
	out := strings.Join(mockIO.Output, "")
	want := "[[PRE_START]]\n" +
		"  [A] -- [B]\n" +
		"      |\n" +
		"  Wert: Welt\n" +
		"[[PRE_END]]\n" +
		"Normal\n" +
		"[[PRE_START]]\n" +
		"  Second\n" +
		"  Block\n" +
		"[[PRE_END]]\n"
	if out != want {
		t.Fatalf("unexpected PRE output:\n got: %q\nwant: %q", out, want)
	}

	// CLI/log protocol filtering hides the wrapper tags (and drops empty tag lines).
	var filtered strings.Builder
	for _, chunk := range mockIO.Output {
		line := FilterProtocol(strings.TrimSuffix(chunk, "\n"))
		if line != "" {
			filtered.WriteString(line)
			filtered.WriteString("\n")
		}
	}
	if got := filtered.String(); got != "  [A] -- [B]\n      |\n  Wert: Welt\nNormal\n  Second\n  Block\n" {
		t.Fatalf("FilterProtocol stripped wrong text: %q", got)
	}
}

func TestPreControlCodesInsideChoiceBlock(t *testing.T) {
	e, mockIO := setupPreControlEngine(t, true)

	e.interpret(`> Pick:
    1 One
        |  A
        |  B
`)
	mockIO.Output = nil
	e.RunTurn("1")
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "[[PRE_START]]\n  A\n  B\n[[PRE_END]]") {
		t.Fatalf("expected PRE tags around selected choice block, got:\n%q", out)
	}
	e.flushPreBlock()
}
