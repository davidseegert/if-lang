package engine

import (
	"strings"
	"testing"
)

func TestCustomWordsScopesAndDispatch(t *testing.T) {
	files := map[string]string{
		"variables.if": `$ hp 10
$ stored_cb ""
`,
		"words.if": `^ heal
	; set $hp + $hp
	HEALED: $hp
^ greet
	GLOBAL_GREET
^ run_cb
	; set &fn
	? exists &fn
		; call &fn
	~
		NO_CB
`,
		"words/math.if": `^ double
	; * 2
`,
		"words/_callbacks.if": `^ _load
	CB_ON_LOAD
^ _after_input
	: set &tk word_of $_room ~on_tick
	? exists &tk
		: call &tk
`,
		"objects/door.if": `@ door
	$ locked true
	^ is_locked
		; get $locked
	^ on_open
		DEFAULT_DOOR_OPEN
	! open
		? is_locked
			DOOR_LOCKED
		~
			: on_open
`,
		"objects/npc.if": `@ npc
	^ on_ask
		; set &topic
		DEFAULT_NPC: &topic
`,
		"rooms/_main.if": `MainRoom
^ _enter
	ENTER_MAIN
^ greet
	ROOM_GREET
^ on_tick
	MAIN_TICK
@ iron_door < door
	$ locked false
	^ on_open
		IRON_DOOR_OPEN
@ innkeeper < npc
	$ mood 7
	^ on_ask
		; set &topic
		INNKEEPER: &topic $mood
@ silent_rock
	Just a rock.
! ask <object$who> <word$topic>
	: set &fn word_of $who ~on_ask
	? exists &fn
		: call &fn $topic
	~
		SILENT
! test_calls
	: heal 5
	: print double 6
	: greet
	: ^greet
	: ^^greet
	: #other^ping
	: @innkeeper^on_ask "beer"
	? @iron_door^is_locked
		LOCKED_YES
	~
		LOCKED_NO
! test_refs
	: set &f ~heal
	? exists &f
		EXISTS_HEAL
	? exists ~nope
		BAD_EXISTS
	~
		NOPE_MISSING
	: run_cb ~#other^ping
	: set $stored_cb ~@innkeeper^on_ask
	: call $stored_cb "ale"
	? = $stored_cb word_of @innkeeper ~on_ask
		REF_EQ
`,
		"rooms/other.if": `OtherRoom
$ tag 99
^ ping
	OTHER_PING: $tag
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.initNewGame()
	initOut := strings.Join(mockIO.Output, "")
	for _, want := range []string{"CB_ON_LOAD", "ENTER_MAIN", "MainRoom"} {
		if !strings.Contains(initOut, want) {
			t.Errorf("init output missing %q: %s", want, initOut)
		}
	}

	// Test direct calls, shadowing, ^^global, #room^word, @obj^word
	mockIO.Output = nil
	e.RunTurn("test_calls")
	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{
		"HEALED: 15",
		"12",
		"ROOM_GREET",
		"GLOBAL_GREET",
		"OTHER_PING: 99",
		"INNKEEPER: beer 7",
		"LOCKED_NO",
		"MAIN_TICK",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("test_calls missing %q in:\n%s", want, out)
		}
	}

	// Test template inheritance + override on @iron_door
	mockIO.Output = nil
	e.RunTurn("open iron door")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "IRON_DOOR_OPEN") {
		t.Errorf("open iron door expected IRON_DOOR_OPEN, got:\n%s", out)
	}

	// Test dynamic dispatch with word_of on @innkeeper and @silent_rock
	mockIO.Output = nil
	e.RunTurn("ask innkeeper keys")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "INNKEEPER: keys 7") {
		t.Errorf("ask innkeeper expected INNKEEPER: keys 7, got:\n%s", out)
	}

	mockIO.Output = nil
	e.RunTurn("ask silent rock keys")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "SILENT") {
		t.Errorf("ask silent rock expected SILENT, got:\n%s", out)
	}

	// Test ~ refs, exists, call, pass as callback, store in $var, equality
	mockIO.Output = nil
	e.RunTurn("test_refs")
	out = strings.Join(mockIO.Output, "")
	for _, want := range []string{
		"EXISTS_HEAL",
		"NOPE_MISSING",
		"OTHER_PING: 99",
		"INNKEEPER: ale 7",
		"REF_EQ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("test_refs missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "BAD_EXISTS") {
		t.Errorf("test_refs should not print BAD_EXISTS:\n%s", out)
	}

	// Lifecycle callbacks (^ _load, ^ _enter) must NOT be callable from scripts
	if _, found := e.resolveBubbleWord("_load"); found {
		t.Errorf("expected _load callback not to be callable as a custom word")
	}
	if _, found := e.resolveBubbleWord("_enter"); found {
		t.Errorf("expected _enter room hook not to be callable as a custom word")
	}
	if e.wordRefExists("~_load") {
		t.Errorf("expected ~_load not to resolve as a callable word ref")
	}
}

func TestCustomWordsValidationErrors(t *testing.T) {
	files := map[string]string{
		"words.if": `^ drop
	BAD_BUILTIN
^ dup_word
	FIRST
^ dup_word
	SECOND
`,
		"rooms/_main.if": `Main
^ set
	BAD_ROOM_BUILTIN
^ rdup
	A
^ rdup
	B
`,
	}

	e, mockIO := setupTempGame(t, files)
	e.loadGlobalWords()
	_, _ = e.loadRoomAbstraction("#_main", false)
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "drop") {
		t.Errorf("expected builtin override error for 'drop', got:\n%s", out)
	}
	if !strings.Contains(out, "dup_word") {
		t.Errorf("expected duplicate word error for 'dup_word', got:\n%s", out)
	}
	if !strings.Contains(out, "set") {
		t.Errorf("expected builtin override error for 'set', got:\n%s", out)
	}
	if !strings.Contains(out, "rdup") {
		t.Errorf("expected duplicate word error for 'rdup', got:\n%s", out)
	}
}
