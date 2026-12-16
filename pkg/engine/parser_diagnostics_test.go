package engine

import (
	"strings"
	"testing"
)

// Game A: inline executable _message_* values with &temp substitution.
func TestParserDiagnostics_NearMissAndAmbiguity(t *testing.T) {
	files := map[string]string{
		"config.if": `$ _message_unknown_command "UNKNOWN"
$ _message_object_not_found "NOT_FOUND: &_command &_object .. ."
$ _message_cant_do_that "CANT: &_command with &_object .. ."
$ _message_missing_object "MISSING: &_command .. ."
$ _message_ambiguous "AMBIG: &_objects .. ."
$ _message_current_room "ROOM: $_room .. ."
`,
		"commands.if": `! inv
    : player_inventory_print
`,
		"rooms/_main.if": `Hall
! look at <object$target>
    LOOK_AT $target

! at look <object$target>
    AT_LOOK $target

@ duck
    A duck.
    ! talk
        QUACK
    ! take
        TOOK_DUCK

@ red_key
@ key
    A red key.
    ! take
        TOOK_RED

@ blue_key
@ key
    A blue key.
    ! take
        TOOK_BLUE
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
		{"room", "ROOM: #_main."},
		{"kick duck", "CANT: kick with duck."},
		{"take dragon", "NOT_FOUND: take dragon."},
		{"take", "MISSING: take."},
		{"quit sea", "UNKNOWN"},
		{"key", "AMBIG: red key, blue key."},
		{"take key", "AMBIG: red key, blue key."},
		{"talk duck", "QUACK"},
		{"look at duck", "LOOK_AT @duck"},
		{"at look duck", "AT_LOOK @duck"},
		{"duck", "A duck."},
	}
	for _, tc := range cases {
		got := runParserTestInput(t, e, mockIO, room, tc.input)
		if !strings.Contains(got, tc.want) {
			t.Errorf("input %q: got %q, want substring %q", tc.input, got, tc.want)
		}
	}
	// Inventory is silent in this game (no inventory messages configured).
	if got := runParserTestInput(t, e, mockIO, room, "inv"); got != "" {
		t.Errorf("silent inventory_empty: got %q, want empty", got)
	}
}

// Game B: !_hook message values, ambiguous_objects word, and internal
// commands not being player-triggerable.
func TestParserDiagnostics_AmbiguousHookAndWord(t *testing.T) {
	files := map[string]string{
		"config.if": `$ _message_unknown_command "UNKNOWN"
$ _message_ambiguous ~on_ambiguous
`,
		"words.if": `^ on_ambiguous
    AMBIG_HOOK
    CMD: &_command
    OBJS: &_objects
    %cand ambiguous_objects
        CAND: $cand
`,
		"rooms/_main.if": `Hall
@ red_key
@ key
    A red key.
    ! take
        TOOK_RED

@ blue_key
@ key
    A blue key.
    ! take
        TOOK_BLUE
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	got := runParserTestInput(t, e, mockIO, room, "take key")
	for _, want := range []string{"AMBIG_HOOK", "CMD: take", "OBJS: red key, blue key", "CAND: @red_key", "CAND: @blue_key"} {
		if !strings.Contains(got, want) {
			t.Errorf("take key (hook): got %q, want substring %q", got, want)
		}
	}
	if strings.Contains(got, "TOOK_RED") || strings.Contains(got, "TOOK_BLUE") {
		t.Errorf("ambiguous take key must not execute a tied object, got %q", got)
	}

	got = runParserTestInput(t, e, mockIO, room, "key")
	for _, want := range []string{"AMBIG_HOOK", "OBJS: red key, blue key"} {
		if !strings.Contains(got, want) {
			t.Errorf("bare key (hook): got %q, want substring %q", got, want)
		}
	}

	// Players cannot trigger the internal hook directly.
	got = runParserTestInput(t, e, mockIO, room, "_on_ambiguous")
	if strings.Contains(got, "AMBIG_HOOK") {
		t.Errorf("player input _on_ambiguous triggered internal hook, got %q", got)
	}
	if !strings.Contains(got, "UNKNOWN") {
		t.Errorf("player input _on_ambiguous: got %q, want UNKNOWN", got)
	}
}

// Game C: exact surface match beats alias match at equal specificity.
func TestParserDiagnostics_ExactBeatsAlias(t *testing.T) {
	files := map[string]string{
		"config.if": `$ _message_unknown_command "UNKNOWN"
`,
		"aliases.if": `examine
look
`,
		"rooms/_main.if": `Hall
! examine
    EXAMINE_EXACT

! look
    LOOK_EXACT
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	if got := runParserTestInput(t, e, mockIO, room, "examine"); !strings.Contains(got, "EXAMINE_EXACT") {
		t.Errorf("examine: got %q, want EXAMINE_EXACT", got)
	}
	if got := runParserTestInput(t, e, mockIO, room, "look"); !strings.Contains(got, "LOOK_EXACT") {
		t.Errorf("look: got %q, want LOOK_EXACT", got)
	}
}

// Silent defaults: with no _message_* config at all the engine prints
// nothing for unknown input, the room command, and empty inventory.
func TestParserDiagnostics_SilentDefaults(t *testing.T) {
	files := map[string]string{
		"commands.if": `! inv
    : player_inventory_print
`,
		"rooms/_main.if": `Hall
@ duck
    A duck.
    ! talk
        QUACK
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	for _, input := range []string{"room", "xyzzy nonsense", "inv", "kick duck"} {
		if got := runParserTestInput(t, e, mockIO, room, input); got != "" {
			t.Errorf("silent default input %q: got %q, want empty", input, got)
		}
	}
	if got := runParserTestInput(t, e, mockIO, room, "talk duck"); !strings.Contains(got, "QUACK") {
		t.Errorf("talk duck sanity: got %q, want QUACK", got)
	}
}

// Fallthrough: near-miss messages unset fall back to _message_unknown_command.
func TestParserDiagnostics_NearMissFallthroughToUnknown(t *testing.T) {
	files := map[string]string{
		"config.if": `$ _message_unknown_command "UNKNOWN"
`,
		"rooms/_main.if": `Hall
@ duck
    A duck.
    ! take
        TOOK_DUCK
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.loadAndSetLanguage("en")
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	for _, input := range []string{"kick duck", "take dragon", "take"} {
		if got := runParserTestInput(t, e, mockIO, room, input); !strings.Contains(got, "UNKNOWN") {
			t.Errorf("fallthrough input %q: got %q, want UNKNOWN", input, got)
		}
	}
}
