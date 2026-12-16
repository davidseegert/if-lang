package engine

import (
	"strings"
	"testing"
)

func runParserTestInput(t *testing.T, e *Engine, mockIO *TestMockIO, room room, input string) string {
	t.Helper()
	mockIO.Output = nil
	e.parseInputAbstraction(input, room)
	return strings.Join(mockIO.Output, "")
}

func TestParserImprovements_IgnoreStrictAndPlaceholders(t *testing.T) {
	files := map[string]string{
		"config.if": "$ _message_unknown_command \"UNKNOWN\"\n$ _message_current_room \"ROOM: $_room .. .\"\n",
		"ignore.if": `' English & German filler words
the
a
an
to
at
with
in
der
die
das
mit
`,
		"ignore/extra.if": "please\n",
		"commands.if": `! look
	LOOK_SCENE

! put <object$item> in <object$box>
	PUT_IN $item $box

! greet <word$who>
	GREET: $who

! say <text$msg>
	SAY: $msg
`,
		"rooms/_main.if": `Shoreline
@ duck
	A small duck.
	! talk
		QUACK

@ red_key
	A bright red key.

@ box
	A wooden box.
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	cases := []struct {
		input string
		want  string
	}{
		{"look", "LOOK_SCENE"},
		{"look at sea", "UNKNOWN"},
		{"talk to the duck please", "QUACK"},
		{"kick duck", "UNKNOWN"},
		{"the duck", "A small duck."},
		{"red key", "A bright red key."},
		{"put red key in box", "PUT_IN @red_key @box"},
		{"greet to the stranger", "GREET: stranger"},
		{"say to the hello to the king", "SAY: hello to the king"},
		{"say the", "UNKNOWN"},
		{"the room", "ROOM: #_main."},
		{"room banana", "UNKNOWN"},
	}

	for _, tc := range cases {
		got := runParserTestInput(t, e, mockIO, room, tc.input)
		if !strings.Contains(got, tc.want) {
			t.Errorf("input %q: got %q, want substring %q", tc.input, got, tc.want)
		}
	}
}

func TestParserImprovements_EmptyIgnoreStrictMode(t *testing.T) {
	files := map[string]string{
		"config.if":      "$ _message_unknown_command \"UNKNOWN\"\n",
		"ignore.if":      "' empty ignore file enables strict leftover rejection\n",
		"commands.if":    "! look\n\tLOOK_SCENE\n",
		"rooms/_main.if": "Room\n@ duck\n\tA duck.\n\t! talk\n\t\tQUACK\n",
	}

	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	if got := runParserTestInput(t, e, mockIO, room, "look"); !strings.Contains(got, "LOOK_SCENE") {
		t.Fatalf("look: got %q", got)
	}
	if got := runParserTestInput(t, e, mockIO, room, "look at sea"); !strings.Contains(got, "UNKNOWN") {
		t.Fatalf("look at sea with empty ignore.if: got %q, want UNKNOWN", got)
	}
	if got := runParserTestInput(t, e, mockIO, room, "talk duck"); !strings.Contains(got, "QUACK") {
		t.Fatalf("talk duck: got %q", got)
	}
	if got := runParserTestInput(t, e, mockIO, room, "talk to duck"); !strings.Contains(got, "UNKNOWN") {
		t.Fatalf("talk to duck with empty ignore.if: got %q, want UNKNOWN", got)
	}
}

func TestParserImprovements_LegacyWithoutIgnoreFile(t *testing.T) {
	files := map[string]string{
		"commands.if":    "! look\n\tLOOK_SCENE\n",
		"rooms/_main.if": "Room\n",
	}
	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}
	if got := runParserTestInput(t, e, mockIO, room, "look at sea"); !strings.Contains(got, "LOOK_SCENE") {
		t.Fatalf("without ignore.if expected legacy subset match, got %q", got)
	}
}

func TestParserImprovements_Sanitization(t *testing.T) {
	files := map[string]string{
		"config.if": "$ _message_unknown_command \"UNKNOWN\"\n",
		"ignore.if": "at\nthe\n",
		"commands.if": `! measure <number$val>
	MEASURED: $val

! read <word$w>
	WORD: $w

! say <text$msg>
	SAY: $msg
`,
		"rooms/_main.if": "Room\n",
	}
	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	if got := runParserTestInput(t, e, mockIO, room, "measure 3.14!"); !strings.Contains(got, "MEASURED: 3.14") {
		t.Fatalf("decimal number sanitization: got %q", got)
	}
	if got := runParserTestInput(t, e, mockIO, room, "read captain's?"); !strings.Contains(got, "WORD: captain's") {
		t.Fatalf("apostrophe not treated as comment: got %q", got)
	}
	if got := runParserTestInput(t, e, mockIO, room, `say "hello, world!"`); !strings.Contains(got, `SAY: "hello, world!"`) {
		t.Fatalf("quoted punctuation preserved: got %q", got)
	}
	if got := runParserTestInput(t, e, mockIO, room, "read foo,"); !strings.Contains(got, "WORD: foo") {
		t.Fatalf("trailing comma stripped: got %q", got)
	}
}

func TestParserImprovements_RoomScoringAndPhraseSplitAliases(t *testing.T) {
	files := map[string]string{
		"config.if": "$ _message_unknown_command \"UNKNOWN\"\n",
		"ignore.if": "die\nthe\n",
		"aliases.if": `inspect
look at closely

examine
look at
schau ... an

oeffne
mach ... auf
`,
		"commands.if": `! oeffne
	OPEN_WHAT
`,
		"rooms/_main.if": `Hall
! go
	GO_WHERE

! go north
	GO_NORTH

@ duck
	! examine
		EXAMINE_DUCK
	! inspect
		INSPECT_DUCK

@ tuer
	! oeffne
		OPEN_TUER
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	cases := []struct {
		input string
		want  string
	}{
		{"go", "GO_WHERE"},
		{"go north", "GO_NORTH"},
		{"look at the duck.", "EXAMINE_DUCK"},
		{"look at closely duck!", "INSPECT_DUCK"},
		{"schau duck an", "EXAMINE_DUCK"},
		{"mach die tuer auf!", "OPEN_TUER"},
		{"mach auf", "OPEN_WHAT"},
	}

	for _, tc := range cases {
		got := runParserTestInput(t, e, mockIO, room, tc.input)
		if !strings.Contains(got, tc.want) {
			t.Errorf("input %q: got %q, want %q", tc.input, got, tc.want)
		}
	}
}
