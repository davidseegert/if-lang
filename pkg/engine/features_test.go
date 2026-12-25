package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTempGame(t *testing.T, files map[string]string) (*Engine, *TestMockIO) {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, dir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	e.BasePath = dir
	e.GameDir = "."
	e.RegisterWords()
	e.RegisterInputCommands()
	e.RegisterUserCommands()
	e.RegisterMudCommands()
	return e, mockIO
}

func TestLogicMathStackStrings(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": "Start",
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	// and / or
	e.interpret(`
? and true true
	AND_TT
? and true false
	AND_TF
? or false true
	OR_FT
? or false false
	OR_FF
`)
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "AND_TT") || strings.Contains(out, "AND_TF") {
		t.Errorf("and failed: %s", out)
	}
	if !strings.Contains(out, "OR_FT") || strings.Contains(out, "OR_FF") {
		t.Errorf("or failed: %s", out)
	}

	// stack words: dup, drop, swap, over, stack_clear
	mockIO.Output = nil
	e.interpret(`
: 10 20
; dup
; print
; print
; print
`)
	if got := strings.Join(mockIO.Output, ""); got != "101020" {
		t.Errorf("dup failed: got %q", got)
	}

	mockIO.Output = nil
	e.interpret(`
: 1 2 3
; drop
; swap
; print
; print
`)
	if got := strings.Join(mockIO.Output, ""); got != "32" {
		t.Errorf("drop/swap failed: got %q", got)
	}

	mockIO.Output = nil
	e.interpret(`
: 5 9
; over
; print
; print
; print
`)
	if got := strings.Join(mockIO.Output, ""); got != "959" {
		t.Errorf("over failed: got %q", got)
	}

	e.interpret(": 1 2 3\n; stack_clear")
	if len(e.Stack) != 0 {
		t.Errorf("stack_clear failed: stack=%v", e.Stack)
	}

	// math: mod, min, max, floor, abs, pick
	mockIO.Output = nil
	e.interpret(`
: print mod 10 3
: print ","
: print min 7 2
: print ","
: print max 7 2
: print ","
: print floor 3.9
: print ","
: print abs -12
`)
	if got := strings.Join(mockIO.Output, ""); got != "1,2,7,3,12" {
		t.Errorf("math failed: got %q", got)
	}

	mockIO.Output = nil
	e.interpret(`
$ p ""
: set $p pick 3 "alpha" "beta" "gamma"
Result: $p
`)
	pOut := strings.Join(mockIO.Output, "")
	if !strings.Contains(pOut, "alpha") && !strings.Contains(pOut, "beta") && !strings.Contains(pOut, "gamma") {
		t.Errorf("pick failed: %q", pOut)
	}

	// strings: str_concat, str_contains, str_len, str_lower, str_upper
	mockIO.Output = nil
	e.interpret(`
$ s ""
: set $s str_concat "Hello " "Welt"
S: $s
L: str_len_is ..
: print str_len $s
? str_contains $s "Welt"
	CONTAINS_YES
? not str_contains $s "Mars"
	CONTAINS_NO
LO: ..
: print str_lower "ÄBC"
UP: ..
: print str_upper "äbc"
`)
	sOut := strings.Join(mockIO.Output, "")
	if !strings.Contains(sOut, "S: Hello Welt") ||
		!strings.Contains(sOut, "str_len_is 10") ||
		!strings.Contains(sOut, "CONTAINS_YES") ||
		!strings.Contains(sOut, "CONTAINS_NO") ||
		!strings.Contains(sOut, "LO: äbc") ||
		!strings.Contains(sOut, "UP: ÄBC") {
		t.Errorf("strings failed: %s", sOut)
	}
}

func TestFlowBreakContinueReturn(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": "Start",
		"words/helper.if": `^ helper
	; set &x 1
	? = 1 &x
		HELPER_EARLY
		: return
	HELPER_AFTER
`,
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	// Iterator loop with continue & break
	e.interpret(`
%i 1..6
	? = $i 2
		: continue
	? = $i 5
		: break
	Item: $i
AfterLoop
`)
	lines := getOutputLines(mockIO)
	want := []string{"Item: 1", "Item: 3", "Item: 4", "AfterLoop"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("iter break/continue got %v, want %v", lines, want)
	}

	// While loop with continue & break
	mockIO.Output = nil
	e.interpret(`
& n 0
% < &n 10
	: set &n + 1 &n
	? = &n 2
		: continue
	? = &n 4
		: break
	W: &n
WDone
`)
	lines = getOutputLines(mockIO)
	want = []string{"W: 1", "W: 3", "WDone"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("while break/continue got %v, want %v", lines, want)
	}

	// Custom word return only exits helper, not caller
	mockIO.Output = nil
	e.interpret(`
: helper
CallerAfter
`)
	lines = getOutputLines(mockIO)
	want = []string{"HELPER_EARLY", "CallerAfter"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("custom word return got %v, want %v", lines, want)
	}

	// Break out of choice inside loop
	mockIO.Output = nil
	e.interpret(`
%i 1..3
	Before: $i
	> Pick
		1 Stop
			: break
	After: $i
DoneChoice
`)
	e.flowSignal = flowNone
	e.RunTurn("1")
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "Before: 1") || strings.Contains(out, "After: 1") || strings.Contains(out, "Before: 2") || !strings.Contains(out, "DoneChoice") {
		t.Errorf("choice break propagation failed: %s", out)
	}
}

func TestConditionalChoicesAndAutoNumbering(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"variables.if":   "$ has_pass false\n$ can_bribe false\n",
		"rooms/_main.if": "Start",
	})
	e.writeKeyValue(e.getCurrentFilePath(), "$_room", "#_main")
	e.SetScriptContext("#_main", "")

	e.interpret(`
: set $$has_pass false
: set $$can_bribe true
> What do you do?
	0 Show pass ? $$has_pass
		PASS_SHOWN
	0 Bribe guard ? $$can_bribe
		BRIBED
	0 Why?
		ASKED
`)
	e.flowSignal = flowNone
	e.RunTurn("1")
	out := strings.Join(mockIO.Output, "")
	if strings.Contains(out, "Show pass") {
		t.Errorf("hidden option should not appear: %s", out)
	}
	if !strings.Contains(out, "1 Bribe guard") || !strings.Contains(out, "2 Why?") {
		t.Errorf("expected auto-numbered options 1 and 2: %s", out)
	}
	if !strings.Contains(out, "BRIBED") {
		t.Errorf("expected option 1 to trigger BRIBED: %s", out)
	}

	// All options hidden -> skip prompt completely
	mockIO.Output = nil
	e.interpret(`
> Empty menu?
	0 Hidden ? false
		NEVER
AfterEmpty
`)
	out = strings.Join(mockIO.Output, "")
	if strings.Contains(out, "Empty menu?") || !strings.Contains(out, "AfterEmpty") {
		t.Errorf("empty conditional choice should skip: %s", out)
	}
}

func TestObjectMoveHideShowAndPlaceholders(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": `Main Room
! go_vault
	: goto #vault
! hide_gem
	: object_hide @gem
! show_gem
	: object_show @gem
! move_orb
	: object_move @orb #_main
! use <object$item> on <object$target>
	Used $item on $target
! say_loud <text$msg>
	Loud: $msg
	? = $msg "hello world"
		EXACT_TEXT_MATCH
@ altar, stone
	A stone altar.
`,
		"rooms/vault.if": `Vault Room
@ gem, ruby
	A glowing ruby gem.
	! inspect
		Shiny ruby!
@ orb, crystal
	A crystal orb.
`,
	})
	e.initNewGame()
	room, _ := e.loadRoomAbstraction("#_main", true)

	// Cannot goto #_hidden
	e.interpret(": goto #_hidden")
	if e.CurrentRoomName() != "#_main" {
		t.Errorf("goto #_hidden should fail, room is %s", e.CurrentRoomName())
	}

	// Move orb from vault to _main, interact and use <object$x>
	mockIO.Output = nil
	e.parseInputAbstraction("move_orb", room)
	e.parseInputAbstraction("use crystal orb on stone altar", room)
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "Used @orb on @altar") {
		t.Errorf("<object$x> failed: %s", out)
	}

	// <text$msg>
	mockIO.Output = nil
	e.parseInputAbstraction("say_loud hello world", room)
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "Loud: hello world") || !strings.Contains(out, "EXACT_TEXT_MATCH") {
		t.Errorf("<text$x> failed: %s", out)
	}

	// Hide gem in vault -> inaccessible in vault; then show in _main -> accessible in _main
	e.parseInputAbstraction("hide_gem", room)
	e.parseInputAbstraction("go_vault", room)
	vaultRoom, _ := e.loadRoomAbstraction("#vault", true)
	mockIO.Output = nil
	e.parseInputAbstraction("inspect gem", vaultRoom)
	if strings.Contains(strings.Join(mockIO.Output, ""), "Shiny ruby!") {
		t.Errorf("hidden gem should not be accessible in vault")
	}

	e.interpret(": goto #_main")
	e.parseInputAbstraction("show_gem", room)
	mockIO.Output = nil
	e.parseInputAbstraction("inspect gem", room)
	if !strings.Contains(strings.Join(mockIO.Output, ""), "Shiny ruby!") {
		t.Errorf("shown gem should be accessible in _main: %s", strings.Join(mockIO.Output, ""))
	}
}

func TestRoomLifecycleEnterExit(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": `MainDesc
^ _enter
	MainEnter
^ _exit
	MainExit
! go_next
	: goto #next
! look_cmd
	: look
`,
		"rooms/next.if": `NextDesc
^ _enter
	NextEnter
^ _exit
	NextExit
`,
	})
	e.initNewGame()
	initOut := strings.Join(mockIO.Output, "")
	if !strings.Contains(initOut, "MainEnter") || !strings.Contains(initOut, "MainDesc") {
		t.Errorf("initNewGame should run _enter and body: %s", initOut)
	}

	// Player cannot invoke _enter or _exit directly
	room, _ := e.loadRoomAbstraction("#_main", true)
	mockIO.Output = nil
	e.parseInputAbstraction("_enter", room)
	if strings.Contains(strings.Join(mockIO.Output, ""), "MainEnter") {
		t.Errorf("player should not be able to run _enter command")
	}

	// look should NOT re-run _enter
	mockIO.Output = nil
	e.parseInputAbstraction("look_cmd", room)
	lookOut := strings.Join(mockIO.Output, "")
	if strings.Contains(lookOut, "MainEnter") || !strings.Contains(lookOut, "MainDesc") {
		t.Errorf("look should run body only, got: %s", lookOut)
	}

	// goto runs old._exit, new._enter, new body
	mockIO.Output = nil
	e.parseInputAbstraction("go_next", room)
	gotoOut := strings.Join(mockIO.Output, "")
	idxExit := strings.Index(gotoOut, "MainExit")
	idxEnter := strings.Index(gotoOut, "NextEnter")
	idxDesc := strings.Index(gotoOut, "NextDesc")
	if idxExit == -1 || idxEnter == -1 || idxDesc == -1 || !(idxExit < idxEnter && idxEnter < idxDesc) {
		t.Errorf("goto lifecycle order wrong: %s", gotoOut)
	}
}

func TestBoolAggregateWordsAndBubbleUpWrite(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"variables.if": `$ g_flag 1
$ g_shadow 100
`,
		"rooms/_main.if": `Main
$ g_shadow 10
! set_both
	: set $g_flag 42
	: set $g_shadow 20
! check_agg
	: print and_all true true true
	: print and_all true false true
	: print or_all false false true
	: print or_all false false false
	: print and = 0 0 or_n 2 false true
	: print and_n 3 true true false
	: print or_n 3 false false true
	: print and_all
! go_other
	: goto #other
`,
		"rooms/other.if": `Other
OtherVals: $g_flag / $$g_flag / $g_shadow / $$g_shadow
`,
	})
	e.initNewGame()
	room, _ := e.loadRoomAbstraction("#_main", true)

	mockIO.Output = nil
	e.parseInputAbstraction("check_agg", room)
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "truefalsetruefalsetruefalsetrue") {
		t.Errorf("unexpected bool aggregate output: %q", out)
	}
	if !strings.Contains(out, "ErrorStackEmpty") {
		t.Errorf("expected empty-stack error for bare and_all: %q", out)
	}

	mockIO.Output = nil
	e.parseInputAbstraction("set_both", room)
	e.parseInputAbstraction("go_other", room)
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "OtherVals: 42 / 42 / 100 / 100") {
		t.Errorf("unexpected bubble-up write result: %q", out)
	}
}

func TestConditionsEvaluateOnFreshStack(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": `Main
! run
    : 99
    ? = 0 stack_size
        IF_FRESH
    : 77
    ? = 1 2 5
        BAD_BRANCH
    ~ = 0 stack_size
        ELSEIF_FRESH
    & n 0
    : 55
    % and < &n 1 = 0 stack_size
        : set &n + &n 1
    LOOP: &n
    & cnt 0
    : 44
    %item 1..2
        : set &cnt + &cnt 1
    ITER: &cnt
    : 123
    ; print
`,
	})
	e.initNewGame()
	room, _ := e.loadRoomAbstraction("#_main", true)

	mockIO.Output = nil
	e.parseInputAbstraction("run", room)
	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{"IF_FRESH", "ELSEIF_FRESH", "LOOP: 1", "ITER: 2", "123"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output, got: %q", want, out)
		}
	}
	if strings.Contains(out, "BAD_BRANCH") {
		t.Errorf("false branch should not run, got: %q", out)
	}
}

func TestInlineProtocolSpacing(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": "<# b #>Hello World<# /b #>\n",
	})
	e.initNewGame()
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "<# b #>Hello World<# /b #>\n") {
		t.Errorf("expected exact inline protocol markup without extra spaces, got %q", out)
	}
	if filtered := FilterProtocol(strings.TrimSpace(out)); filtered != "Hello World" {
		t.Errorf("FilterProtocol = %q, want %q", filtered, "Hello World")
	}
	// Spaced tags are canonical; the unspaced form is accepted as a fallback.
	if filtered := FilterProtocol("<# /choice #>Pick one<# choice #>"); filtered != "Pick one" {
		t.Errorf("FilterProtocol with spaced tags = %q, want %q", filtered, "Pick one")
	}
	if filtered := FilterProtocol("<#/choice#>Pick one<#choice#>"); filtered != "Pick one" {
		t.Errorf("FilterProtocol with unspaced tags = %q, want %q", filtered, "Pick one")
	}
}
