//go:build !js

package engine

import (
	"strings"
	"testing"
)

func TestDisplayNamesAndWords(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"config.if": `$ _prompt "> "
$ _start_room "#_main"
$ _name "Config Room"`,
		"objects/tpl_item.if": `@ tpl_item
    $ _name "Gegenstand"
`,
		"rooms/kitchen.if": `$ _name "Die Küche"
Room body: $_name
`,
		"rooms/cellar.if": `Cellar body: $_name
`,
		"rooms/_main.if": `$ _name "Der Saal"
<# b #>$_name<# /b #>
Raum: $_room_name
Objekt: $_object_name

@ silver_key
    $ _name "silberner Schlüssel"
    Ein Schlüssel.

@ brass_key
    Ein Messingschlüssel.

@ inherited_thing < tpl_item
    Ein Ding.

! inv
    : player_inventory_print

! names
    : print current_room_name
    : print "|"
    : print current_object_name
    : print "|"
    : print room_name #kitchen
    : print "|"
    : print room_name #cellar
    : print "|"
    : print object_name @silver_key
    : print "|"
    : print object_name @brass_key
    : print "|"
    : print @silver_key$_name
    : print "|"
    : print #kitchen$_name
    : print "|"
    : print @inherited_thing$_name
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	mockIO.Output = nil
	e.interpret(`$ _name "Runtime Must Not Persist"`)
	// $ _name in interpreted room text is metadata and must not be persisted.
	e.mu.RLock()
	_, hasNameState := e.stateCache["$_name"]
	e.mu.RUnlock()
	if hasNameState {
		t.Fatalf("$_name must not be persisted as state")
	}

	// Room context: $_name resolves room name; fallback on unnamed room.
	e.SetScriptContext("#_main", "")
	mockIO.Output = nil
	e.interpret("Body: $_name")
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "Body: Der Saal") {
		t.Fatalf("room $_name = %q", out)
	}
	e.SetScriptContext("#cellar", "")
	mockIO.Output = nil
	e.interpret("Body: $_name")
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "Body: cellar") {
		t.Fatalf("unnamed room fallback = %q", out)
	}

	// Object context: $_name resolves object name; $_room_name still room.
	e.SetScriptContext("#_main", "@silver_key")
	mockIO.Output = nil
	e.interpret(`
Obj name: $_name
Room name: $_room_name
ObjNameVar: $_object_name
`)
	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{"Obj name: silberner Schlüssel", "Room name: Der Saal", "ObjNameVar: silberner Schlüssel"} {
		if !strings.Contains(out, want) {
			t.Fatalf("object context missing %q in %q", want, out)
		}
	}

	// Inheritance and fallback.
	e.SetScriptContext("#_main", "@inherited_thing")
	mockIO.Output = nil
	e.interpret("Inherited: $_name")
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "Inherited: Gegenstand") {
		t.Fatalf("inherited name = %q", out)
	}
	e.SetScriptContext("#_main", "@brass_key")
	mockIO.Output = nil
	e.interpret("Fallback: $_name")
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "Fallback: brass key") {
		t.Fatalf("object fallback = %q", out)
	}

	// Inventory and children use display names, sorted by display name.
	e.SetScriptContext("#_main", "")
	mockIO.Output = nil
	e.interpret(": player_take @silver_key\n: player_take @brass_key\n: player_inventory_print")
	inv := strings.Join(mockIO.Output, "")
	if !strings.Contains(inv, "brass key\nsilberner Schlüssel\n") {
		t.Fatalf("inventory display output = %q", inv)
	}

	e.SetScriptContext("#_main", "")
	mockIO.Output = nil
	e.interpret(": print current_room_name\n: print \"|\"\n: print room_name #kitchen\n: print \"|\"\n: print room_name #cellar\n: print \"|\"\n: print object_name @silver_key\n: print \"|\"\n: print object_name @brass_key\n: print \"|\"\n: print @silver_key$_name\n: print \"|\"\n: print #kitchen$_name\n: print \"|\"\n: print @inherited_thing$_name")
	got := strings.Join(mockIO.Output, "")
	want := "Der Saal|Die Küche|cellar|silberner Schlüssel|brass key|silberner Schlüssel|Die Küche|Gegenstand"
	if got != want {
		t.Fatalf("name words/vars = %q, want %q", got, want)
	}
}

func TestDisplayNameCurrentRoomWithoutContext(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": "$ _name \"Haupthalle\"\nMain\n",
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("", "")
	mockIO.Output = nil
	e.interpret(": print $_room_name\n: print \"|\"\n: print $_name\n: print \"|\"\n: print $_object_name")
	got := strings.Join(mockIO.Output, "")
	if got != "Haupthalle||" {
		t.Fatalf("global context names = %q", got)
	}
}
