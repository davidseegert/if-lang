package glulx

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/internal/testvm"
	"github.com/davidseegert/if-lang/pkg/engine"
)

func writeTestProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return dir
}

func TestGlulxAssemblerHeaderAndChecksum(t *testing.T) {
	sa := NewStoryAssembler()
	fb := NewFuncBuilder("main", 1)
	fb.SetIOSys(Imm(2), Zero())
	fb.CallGlk(0x0023, []Operand{Zero(), Zero(), Zero(), Imm(3), Zero()}, Local(0))
	fb.CallGlk(0x002F, []Operand{Local(0)}, Discard())
	sa.EmitPrintLit(fb, "Hello Glulx — Größe!")
	fb.StreamChar(Imm('\n'))
	fb.Quit()
	sa.AddFunc(fb)

	story, err := sa.Build("main")
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(story) < 36 || string(story[0:4]) != "Glul" {
		t.Fatalf("invalid Glulx header magic: %q", story[:4])
	}
	ramStart := binary.BigEndian.Uint32(story[0x08:0x0C])
	extStart := binary.BigEndian.Uint32(story[0x0C:0x10])
	endMem := binary.BigEndian.Uint32(story[0x10:0x14])
	if ramStart%256 != 0 || extStart%256 != 0 || endMem%256 != 0 {
		t.Fatalf("header addresses not 256-aligned: ram=0x%X ext=0x%X end=0x%X", ramStart, extStart, endMem)
	}

	out := runTestGlulxVM(t, story, nil)
	if !strings.Contains(out, "Hello Glulx — Größe!") {
		t.Fatalf("unexpected VM output: %q", out)
	}
}

func TestGlulxSyntheticFeatureSuite(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": `$ _prompt "> "
$ _start_room "#_main"
$ _language "EN"
$ _message_unknown_command "UNKNOWN"
$ _message_current_room "ROOM: $_room .. ."
`,
		"variables.if": `$ coins 10
$ flag 0
$ shadow 99
$ bub 1
$ ratio 1.5
`,
		"aliases.if": `take
get

examine
x

north
n
`,
		"objects/BaseItem.if": `@ BaseItem
    ! rub
        You rub: $msg
`,
		"words/greet.if": `^ greet
    Custom: $$coins
`,
		"words/_load.if": `^ _load
    ONLOAD_OK
`,
		"words/_after_input.if": `^ _after_input
    : set $$flag + 1 $$flag
`,
		"commands.if": `! status
    : greet
    Coins: $$coins Flag: $$flag Ratio: $$ratio

! testmath
    : set $$coins - $$coins 3
    : set $$coins + 5 $$coins
    : set $$coins * 2 $$coins
    : set $$coins / $$coins 3
    : set $$ratio * $$ratio 2
    : set &tmp 7
    CoinsAfter: $$coins RatioAfter: $$ratio Tmp: &tmp
    : set &d / 10 0
    DivZero: &d

! testflow
    ? > $$coins 5
        GT5=yes
    ~
        ELSE=yes
    : set &w 3
    % > &w 0
        W: &w
        : set &w - &w 1
    %shadow 1..3
        S: $shadow
    AfterShadow: $shadow

! testinput
    > <word&iw> Enter word:
    IW: &iw
    > <number&in:10..20> Enter num:
    IN: &in
    > <float&ifv:1.0..2.5> Enter float:
    IF: &ifv
    > <text&it> Enter text:
    IT: &it

! testchoice
    > Pick path:
      1 Left
        LEFT_CHOSEN
      2 Right
        RIGHT_CHOSEN

! mysave
    : save slot1
    SAVED

! myload
    : load slot1
    LOADED

! inventory
    : player_inventory_print

! testnew
    : print and true true
    : print or false true
    : print and true false
    : print and_all true true true
    : print or_all false true false
    : print and = 0 0 or_n 2 false true
    : print and_n 3 true true false
    : stack_clear
    : print drop swap 10 20
    : print + over 3 4
    : stack_clear
    : print dup 3
    ; print
    : print mod 17 5
    : print min 9 4
    : print max 9 4
    : print floor 3.9
    : print abs -12
    : print str_concat "Hi " "ÄÖ"
    : print str_contains "Alpen" "lp"
    : print str_len "ÄÖÜ!"
    : print str_lower "ÄÖÜABC"
    : print str_upper "äöüabc"
    : set &sum 0
    %i 1..6
        ? = $i 2
            : continue
        ? = $i 5
            : break
        : set &sum + &sum $i
    LoopSum: &sum

! testquit
    : quit
`,
		"rooms/_main.if": `Welcome!
Hello .. World
Line1 \n\n Line2
& local_temp 42
TempInit: &local_temp
: goto #hall
`,
		"rooms/hall.if": `In Hall.
$ shadow 0
: set $shadow 77
: set $bub 42
HallShadow: $shadow GlobalShadow: $$shadow
^ _enter
    ENTER_HALL
^ _exit
    EXIT_HALL
! _secret
    SECRET_SHOULD_NOT_RUN
! north
    Going north!
    : goto #garden
! buy <number$qty> <word$color> potion
    Bought $qty $color potions!
! talk <object$target> <text$msg>
    Talk to $target - $msg
! condchoice
    : set &show_opt 1
    > Choose:
      0 Hidden ? = 0 1
        HIDDEN_CHOSEN
      0 VisibleFirst ? = &show_opt 1
        VIS1_CHOSEN
      0 Always ? = 1 1
        VIS2_CHOSEN
! checktemp
    TempAfter: &local_temp
@ brass_lamp < BaseItem
    $ msg "It shines!"
    ! take
        : player_take @brass_lamp
        Took lamp.
`,
		"rooms/garden.if": `In Garden.
^ _enter
    ENTER_GARDEN
BubRead: $bub / $$bub
HasLamp: ..
? player_has @brass_lamp
    YES
~
    NO
! hidelamp
    : object_hide @brass_lamp
    Hid lamp.
! movelamp
    : object_move @brass_lamp #hall
    Moved lamp.
`,
	})

	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	inputs := []string{
		"testmath",
		"mysave",
		"status",
		"testflow",
		"testnew",
		"_secret",
		"talk brass lamp hello glulx world",
		"condchoice",
		"1",
		"get brass lamp",
		"rub brass lamp",
		"inventory",
		"buy 4 emerald potion",
		"room",
		"checktemp",
		"n",
		"hidelamp",
		"movelamp",
		"myload",
		"status",
		"testchoice",
		"Right",
		"testinput",
		"magic",
		"15",
		"1.75",
		"hello glulx",
		"testquit",
	}

	out := runTestGlulxVM(t, res.StoryBytes, inputs)

	checks := []string{
		"HelloWorld",
		"HallShadow: 77 GlobalShadow: 99",
		"BubRead: 42 / 42",
		"truetruetruefalse",
		"Line1 \n\nLine2",
		"TempInit: 42",
		"ONLOAD_OK",
		"CoinsAfter: 8 RatioAfter: 3 Tmp: 7",
		"DivZero: ERROR",
		"SAVED",
		"Custom: 8",
		"W: 3", "W: 2", "W: 1",
		"S: 1", "S: 2", "S: 3",
		"AfterShadow: 77",
		"Took lamp.",
		"You rub: It shines!",
		"brass lamp\n",
		"Bought 4 emerald potions!",
		"ROOM: #hall.",
		"TempAfter: ERROR",
		"Going north!",
		"HasLamp: YES",
		"Coins: 8 Flag: 3 Ratio: 3", // after load restored snapshot from save!
		"RIGHT_CHOSEN",
		"IW: magic",
		"IN: 15",
		"IF: 1.75",
		"IT: hello glulx",
		"ENTER_HALL",
		"EXIT_HALL",
		"ENTER_GARDEN",
		"Hi ÄÖ",
		"äöüabc",
		"ÄÖÜABC",
		"LoopSum: 8",
		"Talk to @brass_lamp - hello glulx world",
		"1 VisibleFirst",
		"2 Always",
		"VIS1_CHOSEN",
		"Hid lamp.",
		"Moved lamp.",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("Glulx output missing %q\n--- full output ---\n%s", want, out)
		}
	}
	if strings.Contains(out, "SECRET_SHOULD_NOT_RUN") || strings.Contains(out, "Hidden") {
		t.Errorf("Glulx ran forbidden _secret or showed hidden choice\n--- full output ---\n%s", out)
	}
}

type memMemStorage struct {
	files map[string][]byte
}

func (m *memMemStorage) Read(path string) ([]byte, error) {
	d, ok := m.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), d...), nil
}
func (m *memMemStorage) Write(path string, data []byte) error {
	m.files[path] = append([]byte(nil), data...)
	return nil
}
func (m *memMemStorage) Delete(path string) error {
	delete(m.files, path)
	return nil
}
func (m *memMemStorage) Exists(path string) bool {
	_, ok := m.files[path]
	return ok
}
func (m *memMemStorage) Rename(oldPath, newPath string) error {
	m.files[newPath] = m.files[oldPath]
	delete(m.files, oldPath)
	return nil
}

func TestDifferentialEngineVsGlulx(t *testing.T) {
	gameDir := writeTestProject(t, map[string]string{
		"config.if": `$ _prompt "> "
$ _start_room "#_main"
$ _language "EN"
`,
		"variables.if": `$ gold 10
$ score 0
`,
		"aliases.if": `take
grab
`,
		"rooms/_main.if": `Start Room
%i 1..3
    Step $i
: goto #cave
`,
		"rooms/cave.if": `Dark Cave
! count
    : set $$gold - $$gold 4
    : set $$score + 5 $$score
    Gold: $$gold Score: $$score
! quit
    Bye!
    : quit
@ coin
    A shiny coin.
    ! take
        ? not player_has @coin
            : player_take @coin
            Got coin!
`,
	})
	inputs := []string{"count", "grab coin", "count", "room", "quit"}
	inputScript := strings.Join(inputs, "\n") + "\n"

	mockIO := engine.NewTestMockIO(inputScript)
	e, err := engine.NewEngineWithStorage(mockIO, gameDir, false, false, nil, &memMemStorage{files: make(map[string][]byte)})
	if err != nil {
		t.Fatal(err)
	}
	e.BasePath = filepath.Dir(gameDir)
	e.GameDir = filepath.Base(gameDir)
	e.SaveDir = t.TempDir()
	e.Run("EN")
	goOut := strings.Join(mockIO.Output, "")

	res, err := Compile(CompileOptions{GameDir: gameDir})
	if err != nil {
		t.Fatalf("glulx Compile: %v", err)
	}
	glxOut := runTestGlulxVM(t, res.StoryBytes, inputs)

	norm := func(s string) string {
		var lines []string
		for _, l := range strings.Split(s, "\n") {
			if tr := strings.TrimSpace(l); tr != "" {
				lines = append(lines, tr)
			}
		}
		return strings.Join(lines, "\n")
	}
	if norm(goOut) != norm(glxOut) {
		t.Fatalf("differential mismatch!\n=== Go ===\n%s\n=== Glulx ===\n%s", norm(goOut), norm(glxOut))
	}
}

func TestInventoryPrintFormat(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if": "Start room.\n! inv\n    : player_inventory_print\n! quit\n    : quit\n@ brass_lamp\n    ! take\n        : player_take @brass_lamp\n        Took lamp.\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	out := runTestGlulxVM(t, res.StoryBytes, []string{"take brass lamp", "take brass lamp", "inv", "quit"})
	if !strings.Contains(out, "brass lamp (x2)") {
		t.Fatalf("inventory should print 'brass lamp (x2)', got:\n%s", out)
	}
	if strings.Contains(out, "brass_lamp") || strings.Contains(out, "brass lamp:") {
		t.Fatalf("inventory display should not contain underscores or colon amounts, got:\n%s", out)
	}
}

func TestGlulxSysInputCaseAndReadOnly(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Init: $_input
! Go <word$dir>
    Raw: $_input
! trywrite
    : set $_input "hack"
    After: $_input
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out := runTestGlulxVM(t, res.StoryBytes, []string{"  Go North  ", "trywrite", "quit"})
	for _, want := range []string{"Raw: Go North", "ERROR: System variable is read-only.", "After: trywrite"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output, got:\n%s", want, out)
		}
	}
}

func TestGlulxTargetFlags(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Target room.
! flags
    GO= $_go JS= $_js C= $_c Z= $_z GLULX= $_glulx MUD= $_mud
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out := runTestGlulxVM(t, res.StoryBytes, []string{"flags", "quit"})
	want := "GO= false JS= false C= false Z= false GLULX= true MUD= false"
	if !strings.Contains(out, want) {
		t.Fatalf("expected Glulx target flags %q, got:\n%s", want, out)
	}
}

func TestStyleTagsGlkEvents(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Hello <#red#>red<#/red#> <#bg_blue#><#white#>bg<#/white#><#/bg_blue#> <#bold#>bold<#/bold#> <#red#>x<#style_reset#>end
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out, events, err := testvm.RunGlulxWithStyleEvents(res.StoryBytes, []string{"quit"})
	if err != nil {
		t.Fatalf("RunGlulxWithStyleEvents: %v", err)
	}
	if strings.Contains(out, "<#") {
		t.Fatalf("raw tags leaked into Glulx output: %q", out)
	}
	if !strings.Contains(out, "Hello red bg bold xend") {
		t.Fatalf("unexpected text output: %q", out)
	}
	joined := strings.Join(events, "\n")
	if !strings.Contains(joined, "set_style:7") {
		t.Errorf("expected custom User1 style while styled; events:\n%s", joined)
	}
	if !strings.Contains(joined, "hint_set:7=") {
		t.Errorf("expected TextColor style hint; events:\n%s", joined)
	}
	if !strings.HasSuffix(strings.TrimSpace(joined), "set_style:0") {
		t.Errorf("expected style_reset to restore Normal style; events:\n%s", joined)
	}
}
