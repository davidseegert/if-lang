package engine

import (
	"strings"
	"testing"
)

func focusTestGame() map[string]string {
	return map[string]string{
		"aliases.if": `ask
talk

examine
look
`,
		"commands.if": `! talk <word$what>
	NO_ANSWER
! hello <word$what>
	HELLO_FALLBACK
`,
		"rooms/_main.if": `Main Room

! north
	: goto #other

@ mara, woman
	Mara stands here.
	! examine
		EXAMINE_MARA
	! ask name
		NAME_REPLY
	! ask treasure
		TREASURE_REPLY
	! ask chart
		CHART_REPLY
	! talk
		TALK_REPLY
	! hello
		HELLO_MARA

@ chart, map
	A sea chart.

@ water
	Cold water.

@ bread, loaf
	A loaf of bread.
	! take
		: player_take $_object
		TAKE_BREAD
`,
		"rooms/other.if": `Other Room
`,
	}
}

func runFocusInput(t *testing.T, e *Engine, mockIO *TestMockIO, room room, input string) string {
	t.Helper()
	mockIO.Output = nil
	e.parseInputAbstraction(input, room)
	return strings.Join(mockIO.Output, "")
}

func TestFocusFollowUpAndSingleWordObjectCommand(t *testing.T) {
	e, mockIO := setupTempGame(t, focusTestGame())
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	if out := runFocusInput(t, e, mockIO, room, "ask mara about name"); !strings.Contains(out, "NAME_REPLY") {
		t.Fatalf("ask mara about name: %q", out)
	}
	focus, ok := e.readKeyValue(e.getCurrentFilePath(), "$_focus")
	if !ok || focus != "@mara" {
		t.Fatalf("expected $_focus @mara after asking, got %q (ok=%v)", focus, ok)
	}

	if out := runFocusInput(t, e, mockIO, room, "ask treasure"); !strings.Contains(out, "TREASURE_REPLY") {
		t.Fatalf("ask treasure should use focus: %q", out)
	}

	// A topic word may also be a visible object (here: a chart). Focus must
	// still reach Mara because the chart is not the focused object's type.
	if out := runFocusInput(t, e, mockIO, room, "ask chart"); !strings.Contains(out, "CHART_REPLY") {
		t.Fatalf("ask chart should use focus despite a visible chart object: %q", out)
	}

	// A one-word object command still references the actual object. Focus
	// must follow the object, not the number of words in the command.
	if out := runFocusInput(t, e, mockIO, room, "look mara"); !strings.Contains(out, "EXAMINE_MARA") {
		t.Fatalf("look mara: %q", out)
	}
	focus, ok = e.readKeyValue(e.getCurrentFilePath(), "$_focus")
	if !ok || focus != "@mara" {
		t.Fatalf("expected $_focus @mara after look mara, got %q (ok=%v)", focus, ok)
	}
}

func TestFocusSetByBareVerbObjectCommand(t *testing.T) {
	e, mockIO := setupTempGame(t, focusTestGame())
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	// Focus is set by the referenced object even when its command is a bare
	// verb. Only the follow-up command needs a topic/argument.
	if out := runFocusInput(t, e, mockIO, room, "talk to mara"); !strings.Contains(out, "TALK_REPLY") {
		t.Fatalf("talk to mara: %q", out)
	}
	focus, ok := e.readKeyValue(e.getCurrentFilePath(), "$_focus")
	if !ok || focus != "@mara" {
		t.Fatalf("expected $_focus @mara after talk to mara, got %q (ok=%v)", focus, ok)
	}
	if out := runFocusInput(t, e, mockIO, room, "ask treasure"); !strings.Contains(out, "TREASURE_REPLY") {
		t.Fatalf("ask treasure after greeting should use focus: %q", out)
	}

	// A bare verb aimed at another object must not be served by the focus
	// object's bare handler.
	if out := runFocusInput(t, e, mockIO, room, "hello water"); !strings.Contains(out, "HELLO_FALLBACK") || strings.Contains(out, "HELLO_MARA") {
		t.Fatalf("hello water should not use focus: %q", out)
	}
}

func TestFocusClearedOnRoomChange(t *testing.T) {
	e, mockIO := setupTempGame(t, focusTestGame())
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	if out := runFocusInput(t, e, mockIO, room, "ask mara about name"); !strings.Contains(out, "NAME_REPLY") {
		t.Fatalf("ask mara about name: %q", out)
	}

	e.interpret(": goto #other")
	if focus, ok := e.readKeyValue(e.getCurrentFilePath(), "$_focus"); ok && focus != "" {
		t.Fatalf("focus should be cleared on goto, got %q", focus)
	}

	other, ok := e.loadRoomAbstraction("#other", true)
	if !ok {
		t.Fatal("failed to load #other")
	}
	if out := runFocusInput(t, e, mockIO, other, "ask treasure"); !strings.Contains(out, "NO_ANSWER") {
		t.Fatalf("ask treasure after room change should fall through, got %q", out)
	}
}

func TestFocusExplicitObjectReplacesPreviousFocus(t *testing.T) {
	e, mockIO := setupTempGame(t, focusTestGame())
	e.initNewGame()
	room, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("failed to load _main")
	}

	if out := runFocusInput(t, e, mockIO, room, "ask mara about name"); !strings.Contains(out, "NAME_REPLY") {
		t.Fatalf("ask mara about name: %q", out)
	}
	if out := runFocusInput(t, e, mockIO, room, "take bread"); !strings.Contains(out, "TAKE_BREAD") {
		t.Fatalf("take bread: %q", out)
	}
	focus, ok := e.readKeyValue(e.getCurrentFilePath(), "$_focus")
	if !ok || focus != "@bread" {
		t.Fatalf("expected $_focus @bread after take bread, got %q (ok=%v)", focus, ok)
	}
	if out := runFocusInput(t, e, mockIO, room, "ask treasure"); !strings.Contains(out, "NO_ANSWER") {
		t.Fatalf("ask treasure after focus moved to bread should fall through, got %q", out)
	}
}

func TestFocusSystemVariableIsReadOnly(t *testing.T) {
	e, mockIO := setupTempGame(t, focusTestGame())
	e.initNewGame()

	val, ok := e.getVariable("$_focus")
	if !ok || val != `""` {
		t.Fatalf("expected empty $_focus, got %q (ok=%v)", val, ok)
	}

	e.writeKeyValue(e.getCurrentFilePath(), "$_focus", "@mara")
	if val, ok := e.getVariable("$_focus"); !ok || val != "@mara" {
		t.Fatalf("expected $_focus @mara, got %q (ok=%v)", val, ok)
	}

	mockIO.Output = nil
	e.interpret(": set $_focus @bread")
	if out := strings.Join(mockIO.Output, ""); !strings.Contains(out, "read-only") {
		t.Fatalf("expected read-only error, got %q", out)
	}
	if val, _ := e.getVariable("$_focus"); val != "@mara" {
		t.Fatalf("read-only $_focus changed to %q", val)
	}
}
