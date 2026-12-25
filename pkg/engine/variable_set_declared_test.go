package engine

import (
	"strings"
	"testing"
)

func TestSetRequiresDeclaredPersistentVariable(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"variables.if": "$ declared_global 10\n",
		"objects/gem.if": `@ gem
    $ color "red"
    A gem.
`,
		"rooms/_main.if": `$ declared_room 1
Main room.
@ box
    $ open false
    A box.
    ! set_undeclared_in_obj
        : set $nope 99
    ! set_temp
        : set &tmp 42
        TMP=&tmp
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	cases := []struct {
		name  string
		stmt  string
		probe string
	}{
		{"bare", ": set $undeclared 1", "$undeclared"},
		{"explicit_global", ": set $$undeclared_g 1", "$$undeclared_g"},
		{"explicit_room", ": set #_main$undeclared_r 1", "#_main$undeclared_r"},
		{"local_obj", ": set @box$undeclared_o 1", "@box$undeclared_o"},
		{"explicit_room_obj", ": set #_main@box$undeclared_ro 1", "#_main@box$undeclared_ro"},
		{"explicit_global_obj", ": set @@gem$undeclared_go 1", "@@gem$undeclared_go"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mockIO.Output = nil
			e.interpret(tc.stmt)
			out := strings.Join(mockIO.Output, "")
			if !strings.Contains(out, "ERROR:") && !strings.Contains(out, "ErrorVariableDoesNotExist") {
				t.Errorf("expected error for %q, got %q", tc.stmt, out)
			}
			e.interpret(": exists " + tc.probe)
			if len(e.Stack) == 0 || e.Stack[len(e.Stack)-1] != "false" {
				t.Errorf("variable %s should not exist after failed set, stack=%v", tc.probe, e.Stack)
			}
			e.Stack = nil
		})
	}

	// Declared persistent variables can still be set.
	mockIO.Output = nil
	e.interpret(": set $declared_room 2\n: set $$declared_global 20\n: set @box$open true\n: set @@gem$color \"blue\"\n")
	if out := strings.Join(mockIO.Output, ""); strings.Contains(out, "ERROR:") {
		t.Fatalf("unexpected error setting declared variables: %q", out)
	}
	if v, ok := e.getVariable("$declared_room"); !ok || v != "2" {
		t.Errorf("declared_room = %q (ok=%v), want 2", v, ok)
	}
	if v, ok := e.getVariable("$$declared_global"); !ok || v != "20" {
		t.Errorf("declared_global = %q (ok=%v), want 20", v, ok)
	}
	if v, ok := e.getVariable("@box$open"); !ok || v != "true" {
		t.Errorf("@box$open = %q (ok=%v), want true", v, ok)
	}
	if v, ok := e.getVariable("@@gem$color"); !ok || v != `"blue"` {
		t.Errorf("@@gem$color = %q (ok=%v), want \"blue\"", v, ok)
	}

	// Temporary variables (&temp) CAN be created via set.
	mockIO.Output = nil
	e.interpret(": set &fresh_temp 77\nVAL &fresh_temp\n")
	out := strings.Join(mockIO.Output, "")
	if strings.Contains(out, "ERROR:") || strings.Contains(out, "ErrorVariable") || !strings.Contains(out, "VAL 77") {
		t.Errorf("expected &fresh_temp creation via set to succeed, got %q", out)
	}
}

func TestInheritedVariableCopyOnWritePerInstance(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"objects/_test.if": `@ _test
    $ var "0"
`,
		"rooms/_main.if": `Main room.
@ a < _test
    ! run
        Value before is $var
        : set $var 1
        Value after is $var
    ! reset_var
        : unset $var
        After unset is $var
@ b < _test
    ! run
        Value before is $var
        : set $var 2
        Value after is $var
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	e.RunTurn("run a")
	e.RunTurn("run b")
	e.RunTurn("reset_var a")

	lines := getOutputLines(mockIO)
	got := strings.Join(lines, "\n")
	want := strings.Join([]string{
		"Value before is 0",
		"Value after is 1",
		"Value before is 0",
		"Value after is 2",
		"After unset is 0",
	}, "\n")
	if got != want {
		t.Errorf("inheritance copy-on-write mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}
