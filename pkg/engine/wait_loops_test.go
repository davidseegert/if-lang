package engine

import (
	"strings"
	"testing"
)

func TestNestedIteratorLoopWaitWithCommasAndMinimalKeys(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": `Main.
! matrix
    %row "a,b" "c d"
        %col 1..2
            > Mark $row $col?
                1 Yes
                    MARKED $row $col
        ROW_DONE $row
    ALL_DONE
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	// Start command -> pauses at first prompt (row="a,b", col=1)
	e.RunTurn("matrix")
	if !e.hasPendingWait() {
		t.Fatalf("expected pending wait after starting matrix")
	}

	// Verify minimal .if-like keys in state file (no _end/_indent/_type/_var/_after_end, no redundant _file)
	state, err := e.readKeyValueFile(e.getCurrentFilePath())
	if err != nil {
		t.Fatalf("readKeyValueFile: %v", err)
	}
	if _, ok := state["$_wait_loop_0_line"]; !ok {
		t.Fatalf("missing $_wait_loop_0_line in state: %v", state)
	}
	if _, ok := state["$_wait_loop_1_line"]; !ok {
		t.Fatalf("missing $_wait_loop_1_line in state: %v", state)
	}
	if got := state["$_wait_loop_0_rem"]; got != `"a,b" "c d"` {
		t.Fatalf("$_wait_loop_0_rem = %q, want %q", got, `"a,b" "c d"`)
	}
	for _, forbidden := range []string{
		"$_wait_loop_0_file", "$_wait_loop_0_end", "$_wait_loop_0_indent",
		"$_wait_loop_0_type", "$_wait_loop_0_var", "$_wait_loop_0_after_end",
	} {
		if _, exists := state[forbidden]; exists {
			t.Errorf("unexpected redundant key %q in state: %v", forbidden, state)
		}
	}

	// Answer all 4 prompts (2 rows x 2 cols)
	for step := 0; step < 4; step++ {
		e.RunTurn("1")
	}
	if e.hasPendingWait() {
		t.Fatalf("expected no pending wait after completing all 4 prompts")
	}

	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{
		"MARKED a,b 1",
		"MARKED a,b 2",
		"ROW_DONE a,b",
		"MARKED c d 1",
		"MARKED c d 2",
		"ROW_DONE c d",
		"ALL_DONE",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestNestedConditionalLoopWaitBreakAndNoRem(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": `$ outer 0
$ inner 0
$ reply ""
Main.
! run
    % < $outer 2
        : set $outer + $outer 1
        : set $inner 0
        % < $inner 3
            : set $inner + $inner 1
            > <word$reply> Step $outer $inner:
            ? = $reply "stop"
                : break
            GOT $outer $inner $reply
        OUTER_END $outer
    FINISHED
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	e.RunTurn("run")
	state, err := e.readKeyValueFile(e.getCurrentFilePath())
	if err != nil {
		t.Fatalf("readKeyValueFile: %v", err)
	}
	if _, exists := state["$_wait_loop_0_rem"]; exists {
		t.Errorf("conditional loop must not write _rem")
	}
	if _, exists := state["$_wait_loop_1_rem"]; exists {
		t.Errorf("conditional loop must not write _rem")
	}

	// Outer 1: inner 1 = "go", inner 2 = "stop" (breaks ONLY inner loop!)
	e.RunTurn("go")
	e.RunTurn("stop")
	// Outer 2: inner 1 = "ok", inner 2 = "stop"
	e.RunTurn("ok")
	e.RunTurn("stop")

	if e.hasPendingWait() {
		t.Fatalf("expected loops to finish cleanly")
	}

	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{
		"GOT 1 1 go",
		"OUTER_END 1",
		"GOT 2 1 ok",
		"OUTER_END 2",
		"FINISHED",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "GOT 1 2") || strings.Contains(out, "GOT 2 2") {
		t.Errorf("inner break should have skipped remaining inner iterations, got:\n%s", out)
	}
}

func TestNestedLoopAcrossCustomWordFile(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"words.if": `^ ask_two
    %n 1..2
        > Confirm $n?
            1 Ok
                WORD_OK $n
`,
		"rooms/_main.if": `Main.
! go
    %tag "x,y" "z"
        : ask_two
        AFTER_TAG $tag
    DONE_ALL
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	e.RunTurn("go")
	state, err := e.readKeyValueFile(e.getCurrentFilePath())
	if err != nil {
		t.Fatalf("readKeyValueFile: %v", err)
	}
	if got := state["$_wait_loop_0_file"]; got != "rooms/_main.if" {
		t.Fatalf("expected outer loop _file = rooms/_main.if (different from words.if), got %q (state=%v)", got, state)
	}

	for i := 0; i < 4; i++ {
		e.RunTurn("1")
	}
	if e.hasPendingWait() {
		t.Fatalf("expected no pending wait")
	}

	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{
		"WORD_OK 1",
		"WORD_OK 2",
		"AFTER_TAG x,y",
		"AFTER_TAG z",
		"DONE_ALL",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}
