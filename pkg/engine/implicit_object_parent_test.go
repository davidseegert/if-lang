package engine

import (
	"strings"
	"testing"
)

func TestImplicitObjectParentFromObjectsIf(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"objects.if": `@ _object
	$ default_var "DEFAULT"
	$ _name "Default Thing"
	& default_temp "TEMP_FROM_OBJECT"
	! inspect_default
		DEFAULT obj $_object var $default_var temp &default_temp
	^ describe_word
		WORD obj $_object var $default_var
`,
		"objects/furniture.if": `@ furniture
	$ furniture_var "FURN"
	! sit
		SIT $_object f $furniture_var d $default_var
`,
		"rooms/_main.if": `Main
@ chair < furniture
	$ _name "Chair"
	$ default_var "CHAIR"
	A chair.
@ rock
	A rock.
@ direct < _object
	A direct thing.
! set_rock
	: set @rock$default_var "ROCK_SET"
	ROCK_SET
! room_check
	ROOM chair @chair$default_var rock @rock$default_var global @@_object$default_var
! names
	: print object_name @rock
	: print "|"
	: print object_name @chair
! call_word
	: @rock^describe_word
`,
	})
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatalf("failed to load #_main")
	}
	run := func(cmd string) string {
		e.seedTempVariables(room)
		mockIO.Output = nil
		e.parseInputAbstraction(cmd, room)
		e.ClearTempVariables()
		return strings.Join(mockIO.Output, "")
	}

	if out := run("inspect_default rock"); !strings.Contains(out, "DEFAULT obj @rock var DEFAULT temp TEMP_FROM_OBJECT") {
		t.Fatalf("rock should inherit command/vars/temp from _object: %q", out)
	}
	if out := run("inspect_default chair"); !strings.Contains(out, "DEFAULT obj @chair var CHAIR temp TEMP_FROM_OBJECT") {
		t.Fatalf("chair should inherit _object fallback after furniture: %q", out)
	}
	if out := run("sit chair"); !strings.Contains(out, "SIT @chair f FURN d CHAIR") {
		t.Fatalf("chair should still inherit explicit parent: %q", out)
	}
	if out := run("names"); !strings.Contains(out, "Default Thing|Chair") {
		t.Fatalf("_name should fall back to _object: %q", out)
	}
	if out := run("call_word"); !strings.Contains(out, "WORD obj @rock var DEFAULT") {
		t.Fatalf("custom word should fall back to _object: %q", out)
	}
	if out := run("inspect_default direct"); !strings.Contains(out, "DEFAULT obj @direct var DEFAULT temp TEMP_FROM_OBJECT") {
		t.Fatalf("explicit < _object should work: %q", out)
	}
	if out := run("set_rock"); !strings.Contains(out, "ROCK_SET") {
		t.Fatalf("set_rock unexpected: %q", out)
	}
	if out := run("room_check"); !strings.Contains(out, "ROOM chair CHAIR rock ROCK_SET global DEFAULT") {
		t.Fatalf("copy-on-write must not mutate _object or siblings: %q", out)
	}
	if out := run("inspect_default rock"); !strings.Contains(out, "DEFAULT obj @rock var ROCK_SET temp TEMP_FROM_OBJECT") {
		t.Fatalf("rock copy-on-write read unexpected: %q", out)
	}
}

func TestImplicitObjectParentAbsentIsSilent(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"config.if": `$ _message_unknown_command "UNKNOWN"`,
		"rooms/_main.if": `Main
@ rock
	A rock.
! poke
	POKE
`,
	})
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatalf("failed to load #_main")
	}
	e.seedTempVariables(room)
	mockIO.Output = nil
	e.parseInputAbstraction("inspect_default rock", room)
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "UNKNOWN") {
		t.Fatalf("expected unknown-command fallback when _object is undefined, got %q", out)
	}
	if strings.Contains(out, "ERROR") {
		t.Fatalf("missing implicit _object must not emit an error: %q", out)
	}
}

func TestImplicitObjectParentSelfDoesNotInherit(t *testing.T) {
	if parent, implicit := effectiveObjectParent("_object", ""); parent != "" || implicit {
		t.Fatalf("_object must not self-inherit, got parent=%q implicit=%v", parent, implicit)
	}
	if parent, implicit := effectiveObjectParent("rock", ""); parent != "_object" || !implicit {
		t.Fatalf("rock should implicitly fall back to _object, got parent=%q implicit=%v", parent, implicit)
	}
	if parent, implicit := effectiveObjectParent("rock", "@furniture"); parent != "furniture" || implicit {
		t.Fatalf("explicit parent should win, got parent=%q implicit=%v", parent, implicit)
	}
}
