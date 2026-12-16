package engine

import (
	"strings"
	"testing"
)

func TestStringWordsAndToNumber(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": "Start",
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	mockIO.Output = nil
	e.interpret(`
: print str_trim "  hi there  "
: print str_starts_with "hello" "he"
: print str_ends_with "hello" "lo"
: print str_starts_with "hello" "lo"
: print str_ends_with "hello" "he"
`)
	if got := strings.TrimSpace(strings.Join(mockIO.Output, "")); got != "hi theretruetruefalsefalse" {
		t.Errorf("string predicate words got %q", got)
	}

	// str_split pushes pieces first-on-top so %var iterates left to right.
	mockIO.Output = nil
	e.interpret(`
%part str_split "a,b,,c" ","
    : print str_concat "<" str_concat $part ">"
`)
	got := strings.TrimSpace(strings.Join(mockIO.Output, ""))
	if got != "<a><b><><c>" {
		t.Errorf("str_split loop got %q", got)
	}

	// Empty separator returns the whole string as one piece.
	e.interpret(`: str_split "abc" ""`)
	if len(e.Stack) != 1 || e.Stack[0] != `"abc"` {
		t.Errorf("str_split empty sep stack = %v", e.Stack)
	}

	// to_number parses numbers and numeric strings; invalid -> ERROR.
	e.interpret(`: to_number "42"`)
	if len(e.Stack) != 1 || e.Stack[0] != "42" {
		t.Errorf("to_number 42 = %v", e.Stack)
	}
	e.interpret(`: to_number " -3.5 "`)
	if len(e.Stack) != 1 || e.Stack[0] != "-3.5" {
		t.Errorf("to_number -3.5 = %v", e.Stack)
	}
	e.interpret(`: to_number "abc"`)
	if len(e.Stack) != 1 || e.Stack[0] != "ERROR" {
		t.Errorf("to_number abc = %v", e.Stack)
	}
	e.interpret(`: to_number 7`)
	if len(e.Stack) != 1 || e.Stack[0] != "7" {
		t.Errorf("to_number 7 = %v", e.Stack)
	}
}

func TestObjectsHereAndUnset(t *testing.T) {
	e, _ := setupTempGame(t, map[string]string{
		"variables.if": `$ hp 100`,
		"rooms/_main.if": `Main room.
$ lamp_on false
@ brass_key
    A key.
@ lamp
    A lamp.
@ chest
    A chest.
@ gem
    $ _location @chest
    A gem.
`,
	})
	e.initNewGame()

	// Direct room occupants sorted by display name, first on top.
	e.interpret(`: objects_here`)
	want := []string{"@lamp", "@chest", "@brass_key"}
	if strings.Join(e.Stack, "|") != strings.Join(want, "|") {
		t.Errorf("objects_here stack = %v, want %v", e.Stack, want)
	}

	// Inventory items and hidden objects leave the room; container contents never match.
	e.interpret(`: player_take @lamp`)
	e.interpret(`: objects_here`)
	want = []string{"@chest", "@brass_key"}
	if strings.Join(e.Stack, "|") != strings.Join(want, "|") {
		t.Errorf("objects_here after take = %v, want %v", e.Stack, want)
	}
	e.interpret(`: object_hide @chest`)
	e.interpret(`: objects_here`)
	want = []string{"@brass_key"}
	if strings.Join(e.Stack, "|") != strings.Join(want, "|") {
		t.Errorf("objects_here after hide = %v, want %v", e.Stack, want)
	}
	e.interpret(`: object_move @lamp #_main`)
	e.interpret(`: objects_here`)
	want = []string{"@lamp", "@brass_key"}
	if strings.Join(e.Stack, "|") != strings.Join(want, "|") {
		t.Errorf("objects_here after move back = %v, want %v", e.Stack, want)
	}

	// unset restores authored defaults for persistent variables.
	e.interpret(`: set $hp 5`)
	e.interpret(`: print $hp`)
	e.interpret(`: unset $hp`)
	e.interpret(`: get $hp`)
	if len(e.Stack) != 1 || e.Stack[0] != "100" {
		t.Errorf("unset $hp should restore default 100, stack=%v", e.Stack)
	}

	// unset removes runtime-created variables so exists becomes false.
	hasScratch := func() bool {
		e.interpret(`: exists $scratch`)
		v := e.Stack[len(e.Stack)-1]
		e.Stack = nil
		return v == "true"
	}
	e.interpret(`: set $scratch 7`)
	if !hasScratch() {
		t.Fatal("$scratch should exist after set")
	}
	e.interpret(`: unset $scratch`)
	if hasScratch() {
		t.Fatal("$scratch should not exist after unset")
	}

	// Room-scoped override reverts to the authored room default.
	e.interpret(`: set #_main$lamp_on true`)
	e.interpret(`: unset #_main$lamp_on`)
	e.interpret(`: get #_main$lamp_on`)
	if len(e.Stack) != 1 || e.Stack[0] != "false" {
		t.Errorf("unset room var should restore default false, stack=%v", e.Stack)
	}

	// Temp variables are dropped from the interaction temp map.
	e.interpret(`: set &tmp 9`)
	e.interpret(`: unset &tmp`)
	if _, ok := e.TempVariables["tmp"]; ok {
		t.Error("unset &tmp should remove the temp variable")
	}

	// System variables are read-only.
	e.interpret(`: unset $_room`)
	if len(e.Stack) != 0 {
		t.Errorf("unset $_room should not push, stack=%v", e.Stack)
	}
}
