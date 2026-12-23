package engine

import (
	"strings"
	"testing"
)

func TestObjectDescribeAndMovedWords(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"objects/coin.if": `@ coin
    A small gold coin.
`,
		"rooms/_main.if": `Main room.
@ bag
    A leather bag.
@ key
    A small brass key.
    ! examine
        Key command text.
`,
	})
	e.initNewGame()

	// object_describe prints the full section like bare-name display.
	mockIO.Output = nil
	e.interpret(`: object_describe @key`)
	if got := strings.Join(mockIO.Output, ""); !strings.Contains(got, "A small brass key.") {
		t.Fatalf("object_describe @key output = %q", got)
	}
	if strings.Contains(strings.Join(mockIO.Output, ""), "Key command text.") {
		t.Fatalf("object_describe should skip nested ! command bodies, got %q", strings.Join(mockIO.Output, ""))
	}

	// object_describe resolves global objects and errors on missing refs.
	mockIO.Output = nil
	e.interpret(`: object_describe @coin`)
	if got := strings.Join(mockIO.Output, ""); !strings.Contains(got, "A small gold coin.") {
		t.Fatalf("object_describe @coin output = %q", got)
	}
	mockIO.Output = nil
	e.interpret(`: object_describe @missing`)
	if got := strings.Join(mockIO.Output, ""); !strings.Contains(strings.ToLower(got), "error") {
		t.Fatalf("object_describe @missing should error, got %q", got)
	}

	// object_moved: authored objects are at home; moving a container does
	// not move its contents; moving the content itself marks it moved.
	e.interpret(`: object_move @key @bag`)
	e.interpret(`: object_moved @key`)
	if got := e.Stack[len(e.Stack)-1]; got != "true" {
		t.Fatalf("key in bag should be moved from its home, got %q", got)
	}
	e.interpret(`: object_move @bag #_main`)
	e.interpret(`: object_moved @bag`)
	if got := e.Stack[len(e.Stack)-1]; got != "false" {
		t.Fatalf("bag back in home room should not be moved, got %q", got)
	}
	e.interpret(`: object_moved @key`)
	if got := e.Stack[len(e.Stack)-1]; got != "true" {
		t.Fatalf("key still inside bag should remain moved, got %q", got)
	}
	e.interpret(`: object_moved @coin`)
	if got := e.Stack[len(e.Stack)-1]; got != "false" {
		t.Fatalf("global hidden coin should not be moved, got %q", got)
	}
	e.interpret(`: object_move @coin #_main`)
	e.interpret(`: object_moved @coin`)
	if got := e.Stack[len(e.Stack)-1]; got != "true" {
		t.Fatalf("coin moved to room should be moved, got %q", got)
	}
	e.interpret(`: object_moved @missing`)
	if got := strings.Join(mockIO.Output, ""); !strings.Contains(strings.ToLower(got), "error") {
		t.Fatalf("object_moved @missing should error, got %q", got)
	}
}

func TestDescribeObjectsConfigFlags(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"config.if": `$ _describe_room_objects false
$ _describe_dropped_objects true
`,
		"rooms/_main.if": `Main room.
@ bag
    A leather bag.
@ key
    A small brass key.
@ rock
    ! look
        A rock command.
`,
		"rooms/hall.if": `Hall.
`,
	})
	e.initNewGame()
	if got := strings.Join(mockIO.Output, ""); strings.Contains(got, "A small brass key.") || strings.Contains(got, "A leather bag.") {
		t.Fatalf("no objects should be auto-described initially, got %q", got)
	}

	// Drop the key into the hall: dropped-only listing prints it with a
	// blank line before the block.
	e.interpret(`: player_take @key`)
	e.interpret(`: goto #hall`)
	e.interpret(`: player_drop @key`)
	mockIO.Output = nil
	e.interpret(`: look`)
	want := "Hall.\n\nA small brass key.\n"
	if got := strings.Join(mockIO.Output, ""); got != want {
		t.Fatalf("dropped-object look output = %q, want %q", got, want)
	}

	// Room-objects mode lists authored objects too and falls back to the
	// display name when the description renders nothing.
	e2, io2 := setupTempGame(t, map[string]string{
		"config.if": `$ _describe_room_objects true
`,
		"rooms/_main.if": `Main room.
@ rock
    ! look
        A rock command.
`,
	})
	e2.initNewGame()
	io2.Output = nil
	e2.interpret(`: look`)
	want2 := "Main room.\n\nrock\n"
	if got := strings.Join(io2.Output, ""); got != want2 {
		t.Fatalf("room-object fallback output = %q, want %q", got, want2)
	}

	// No blank line when there are no objects to describe.
	e3, io3 := setupTempGame(t, map[string]string{
		"config.if": `$ _describe_room_objects true
$ _describe_dropped_objects true
`,
		"rooms/_main.if": `Empty room.
`,
	})
	e3.initNewGame()
	if got := strings.Join(io3.Output, ""); got != "Empty room.\n" {
		t.Fatalf("empty room output = %q", got)
	}
}

func TestLookCallbacksAndNestedGotoFlush(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"words.if": `^ _before_look
    BL $_room
^ _after_look
    AL $_room
`,
		"rooms/_main.if": `Main body.
: goto #hall
`,
		"rooms/hall.if": `Hall body.
@ key
    A small brass key.
`,
	})
	e.initNewGame()
	got := strings.Join(mockIO.Output, "")
	want := "BL #_main\nMain body.\nAL #_main\nBL #hall\nHall body.\n\nA small brass key.\nAL #hall\n"
	if got != want {
		t.Fatalf("look callbacks nested goto output = %q, want %q", got, want)
	}

	mockIO.Output = nil
	if roomRef, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room"); ok {
		e.SetScriptContext(roomRef, "")
	}
	e.interpret(`: look`)
	wantLook := "BL #hall\nHall body.\n\nA small brass key.\nAL #hall\n"
	if got := strings.Join(mockIO.Output, ""); got != wantLook {
		t.Fatalf("explicit look callback output = %q, want %q", got, wantLook)
	}
}

func TestLookCallbackOrderWithAutoDescriptions(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"config.if": `$ _describe_room_objects true
`,
		"words.if": `^ _after_look
    AFTER_LOOK
`,
		"rooms/_main.if": `Room body.
@ key
    A small brass key.
`,
	})
	e.initNewGame()
	got := strings.Join(mockIO.Output, "")
	want := "Room body.\n\nA small brass key.\nAFTER_LOOK\n"
	if got != want {
		t.Fatalf("auto description callback order = %q, want %q", got, want)
	}
}
