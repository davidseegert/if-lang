package engine

import (
	"strings"
	"testing"
)

func TestObjectRefCommandExpansion(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"commands.if": `! polish @statue
	POLISHED_GLOBAL
`,
		"objects/lantern.if": `@ lantern
@ torch, brass
	A global lantern.
`,
		"objects/statue.if": `@ statue
@ idol
	A stone statue.
`,
		"rooms/attic.if": `Attic.

@ chest
	A chest.
`,
		"rooms/_main.if": `Main Room

! take @regenschirm
	TOOK_ALIAS

! light @lantern
	LIT_LOCAL

! open #attic@chest
	OPENED_CHEST

! grab @red_key
	GRABBED_RED_KEY

@ regenschirm
@ brolly, black
	A sturdy umbrella.

@ lantern
@ lamp, old
	A room lantern.

@ red_key
	A small red key.
`,
	})
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	tests := []struct {
		input   string
		want    string
		notWant string
	}{
		{input: "take brolly", want: "TOOK_ALIAS"},
		{input: "take black brolly", want: "TOOK_ALIAS"},
		{input: "take regenschirm", want: "TOOK_ALIAS"},
		{input: "light lamp", want: "LIT_LOCAL"},
		{input: "light torch", notWant: "LIT_LOCAL"},
		{input: "open chest", want: "OPENED_CHEST"},
		{input: "grab key red", want: "GRABBED_RED_KEY"},
		{input: "polish idol", want: "POLISHED_GLOBAL"},
	}
	for _, tt := range tests {
		mockIO.Output = nil
		e.parseInputAbstraction(tt.input, room)
		out := strings.Join(mockIO.Output, "")
		if tt.want != "" && !strings.Contains(out, tt.want) {
			t.Errorf("%q: expected %q, got %q", tt.input, tt.want, out)
		}
		if tt.notWant != "" && strings.Contains(out, tt.notWant) {
			t.Errorf("%q: did not expect %q, got %q", tt.input, tt.notWant, out)
		}
	}
}
