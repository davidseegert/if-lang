package zcode

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"seegert.org/interactive-fiction/internal/testvm"
	"seegert.org/interactive-fiction/pkg/engine"
	"seegert.org/interactive-fiction/pkg/ir"
)

func TestZSCIIEncoding(t *testing.T) {
	zt := NewZSCIITable()
	zt.RegisterString("Größe — Glück … äöüÄÖÜß»«")

	if len(zt.ExtraRunes) < 11 {
		t.Fatalf("expected extra Unicode runes registered, got %d", len(zt.ExtraRunes))
	}

	// Empty Z-string must encode as single word 0x94A5 (5,5,5 with end bit)
	empty := zt.EncodeZString("")
	if len(empty) != 2 || empty[0] != 0x94 || empty[1] != 0xA5 {
		t.Fatalf("EncodeZString(\"\") = %x, want 94a5", empty)
	}

	// Dictionary word must be 6 bytes with bit 15 set on final word
	dk := zt.EncodeDictWord("Rostschlüssel")
	if dk[4]&0x80 == 0 {
		t.Fatalf("EncodeDictWord end bit not set: %x", dk)
	}

	// NFD -> NFC normalization check
	nfd := "ku\u0308che"
	if ir.NormalizeNFC(nfd) != "küche" {
		t.Fatalf("ir.NormalizeNFC(%q) = %q, want %q", nfd, ir.NormalizeNFC(nfd), "küche")
	}
}

func TestAssemblerHeaderAndChecksum(t *testing.T) {
	for _, ver := range []int{5, 8} {
		zt := NewZSCIITable()
		sa, err := NewStoryAssembler(ver, zt)
		if err != nil {
			t.Fatalf("NewStoryAssembler(%d): %v", ver, err)
		}
		rb := NewRoutineBuilder("main", 0, zt)
		rb.PrintLiteral("Hello")
		rb.NewLine()
		rb.Quit()
		sa.AddRoutine(rb)

		story, err := sa.Build("main")
		if err != nil {
			t.Fatalf("Build(%d): %v", ver, err)
		}
		if int(story[0]) != ver {
			t.Fatalf("header version = %d, want %d", story[0], ver)
		}
		highBase := binary.BigEndian.Uint16(story[0x04:0x06])
		initPC := binary.BigEndian.Uint16(story[0x06:0x08])
		if highBase != initPC {
			t.Fatalf("highBase 0x%X != initPC 0x%X", highBase, initPC)
		}
		fileLen := int(binary.BigEndian.Uint16(story[0x1A:0x1C])) * sa.Divisor()
		if fileLen != len(story) {
			t.Fatalf("header length %d != actual %d", fileLen, len(story))
		}
		var sum uint32
		for _, b := range story[0x40:] {
			sum += uint32(b)
		}
		chk := binary.BigEndian.Uint16(story[0x1C:0x1E])
		if chk != uint16(sum&0xFFFF) {
			t.Fatalf("checksum 0x%04X != expected 0x%04X", chk, uint16(sum&0xFFFF))
		}
	}
}

func splitTestInputs(inputs string) []string {
	trimmed := strings.TrimSuffix(inputs, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func runZVM(t *testing.T, storyBytes []byte, inputs string) string {
	t.Helper()
	out, err := testvm.RunZMachine(storyBytes, splitTestInputs(inputs))
	if err != nil {
		t.Fatalf("pure-Go ZVM error: %v\nOutput so far:\n%s", err, out)
	}
	return out
}

func runDfrotzUTF8(t *testing.T, storyBytes []byte, inputs string, allowEOT bool) string {
	t.Helper()
	dfrotzPath, err := exec.LookPath("dfrotz")
	if err != nil {
		t.Skip("dfrotz not found in PATH; skipping Z-machine execution test")
	}

	tmpDir := t.TempDir()
	ext := ".z5"
	if len(storyBytes) > 0 && storyBytes[0] == 8 {
		ext = ".z8"
	}
	storyPath := filepath.Join(tmpDir, "test"+ext)
	if err := os.WriteFile(storyPath, storyBytes, 0644); err != nil {
		t.Fatalf("write story: %v", err)
	}

	cmd := exec.Command(dfrotzPath, "-q", "-m", "-w", "1000", "-h", "999", "-Z", "3", "-s", "42", storyPath)
	cmd.Dir = tmpDir
	cmd.Stdin = strings.NewReader(inputs)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("dfrotz failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
	}
	errStr := strings.TrimSpace(stderr.String())
	if errStr != "" && !(allowEOT && errStr == "EOT") {
		t.Fatalf("dfrotz emitted stderr:\n%s\nstdout:\n%s", stderr.String(), stdout.String())
	}
	return stdout.String()
}

func writeTestProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestInventoryPrintFormat(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"rooms/_main.if": "Start room.\n! inv\n    : player_inventory_print\n! quit\n    : quit\n@ brass_lamp\n    ! take\n        : player_take @brass_lamp\n        Took lamp.\n",
	})
	res, err := Compile(CompileOptions{GameDir: dir, Version: 5})
	if err != nil {
		t.Fatal(err)
	}
	out := runZVM(t, res.StoryBytes, "take brass lamp\ntake brass lamp\ninv\nquit\n")
	if !strings.Contains(out, "brass lamp (x2)") {
		t.Fatalf("inventory should print 'brass lamp (x2)', got:\n%s", out)
	}
	if strings.Contains(out, "brass_lamp") || strings.Contains(out, "brass lamp:") {
		t.Fatalf("inventory display should not contain underscores or colon amounts, got:\n%s", out)
	}
}

func TestSyntheticFeatureSuite(t *testing.T) {
	gameDir := writeTestProject(t, map[string]string{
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
`,
		"aliases.if": `take
get
grab

examine
x

north
n
`,
		"objects/BaseItem.if": `@ BaseItem
    ! rub
        You rub the item: $msg
`,
		"words/greet_all.if": `^ greet_all
    Custom word: $$coins
`,
		"words/_load.if": `^ _load
    ONLOAD_OK
`,
		"words/_after_input.if": `^ _after_input
    : set $$flag + 1 $$flag
`,
		"commands.if": `! status
    : greet_all
    Coins: $$coins Flag: $$flag

! testmath
    : set $$coins - $$coins 3
    : set $$coins + 5 $$coins
    : set $$coins * 2 $$coins
    : set $$coins / $$coins 3
    : set &tmp 7
    CoinsAfter: $$coins Tmp: &tmp
    : set &d / 10 0
    DivZero: &d

! testflow
    ? > $$coins 5
        GT5=yes
    ~ = $$coins 5
        EQ5=yes
    ~
        ELSE=yes
    ? not false
        NOTFALSE=yes
    : set &w 3
    % > &w 0
        W: &w
        : set &w - &w 1
    %shadow 1..3
        S: $shadow
    AfterShadow: $shadow
    %x 3..1
        R: $x

! testinput
    > <word&iw> Enter word:
    IW: &iw
    > <number&in:10..20> Enter num:
    IN: &in
    > <text&it> Enter text:
    IT: &it

! testchoice
    > Pick path:
      1 Left
        LEFT_CHOSEN
      2 Right
        RIGHT_CHOSEN

! inventory
    : player_inventory_print

! testnew
    : print and true true
    : print or false true
    : print and true false
    : print and_all true true true
    : print and_all true false true
    : print or_all false false true
    : print or_all false false false
    : print and = 0 0 or_n 2 false true
    : print and_n 3 true true false
    : print or_n 3 false true false
    : stack_clear
    : print drop swap 10 20
    : print + over 3 4
    : stack_clear
    : print dup 3
    : print
    : print mod 17 5
    : print min 9 4
    : print max 9 4
    : print floor 7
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
$ local_val 5
$ shadow 0
LocalVal: $local_val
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

@ key, red
    A red key.
    ! examine
        Red key details.

@ key, blue
    A blue key.
    ! examine
        Blue key details.

@ brass_lamp < BaseItem
    $ msg "It shines!"
    ? player_has @brass_lamp
        ! drop
            : player_drop @brass_lamp
            Dropped lamp.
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
! use lamp
    ? player_has @brass_lamp
        : player_use @brass_lamp
        Used lamp.
! hidelamp
    : object_hide @brass_lamp
    Hid lamp.
! movelamp
    : object_move @brass_lamp #hall
    Moved lamp.
`,
	})

	inputs := strings.Join([]string{
		"testmath",
		"status",
		"testflow",
		"testnew",
		"_secret",
		"talk red key hello there friend",
		"condchoice",
		"1",
		"x key red",
		"x key blue",
		"get brass lamp",
		"rub brass lamp",
		"inventory",
		"buy 4 emerald potion",
		"room",
		"checktemp",
		"n",
		"use lamp",
		"hidelamp",
		"movelamp",
		"inventory",
		"testchoice",
		"99",
		"Right",
		"testinput",
		"magic",
		"99",
		"15",
		"hello zcode",
		"testquit",
	}, "\n") + "\n"

	for _, ver := range []int{5, 8} {
		res, err := Compile(CompileOptions{
			GameDir: gameDir,
			Version: ver,
		})
		if err != nil {
			t.Fatalf("Compile(v%d): %v", ver, err)
		}
		out := runZVM(t, res.StoryBytes, inputs)
		if _, err := exec.LookPath("dfrotz"); err == nil {
			_ = runDfrotzUTF8(t, res.StoryBytes, inputs, false)
		}

		checks := []string{
			"HelloWorld",
			"Line1 \n\nLine2",
			"TempInit: 42",
			"ONLOAD_OK",
			"HallShadow: 77 GlobalShadow: 99",
			// coins: 10 - 3 = 7, +5 = 12, *2 = 24, /3 = 8
			"CoinsAfter: 8 Tmp: 7",
			"DivZero: ERROR",
			"Custom word: 8",
			"Coins: 8 Flag: 2",
			"GT5=yes",
			"NOTFALSE=yes",
			"W: 3", "W: 2", "W: 1",
			"S: 1", "S: 2", "S: 3",
			"AfterShadow: 77",
			"R: 3", "R: 2", "R: 1",
			"Red key details.",
			"Blue key details.",
			"Took lamp.",
			"You rub the item: It shines!",
			"brass lamp\n",
			"Bought 4 emerald potions!",
			"ROOM: #hall.",
			"TempAfter: ERROR",
			"Going north!",
			"In Garden.",
			"HasLamp: YES",
			"Used lamp.",
			"RIGHT_CHOSEN",
			"IW: magic",
			"IN: 15",
			"IT: hello zcode",
			"ENTER_HALL",
			"EXIT_HALL",
			"ENTER_GARDEN",
			"Hi ÄÖ",
			"äöüabc",
			"ÄÖÜABC",
			"LoopSum: 8",
			"truetruefalsetruefalsetruefalsetruefalsetrue",
			"BubRead: 42 / 42",
			"Talk to @key - hello there friend",
			"VIS1_CHOSEN",
			"Hid lamp.",
			"Moved lamp.",
		}
		for _, want := range checks {
			if !strings.Contains(out, want) {
				t.Errorf("v%d output missing %q\n--- full output ---\n%s", ver, want, out)
			}
		}
		if strings.Contains(out, "SECRET_SHOULD_NOT_RUN") || strings.Contains(out, "Hidden") {
			t.Errorf("v%d ran forbidden _secret or showed hidden choice\n--- full output ---\n%s", ver, out)
		}
	}
}

type memStorage struct {
	files map[string][]byte
}

func (m *memStorage) Read(path string) ([]byte, error) {
	d, ok := m.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), d...), nil
}
func (m *memStorage) Write(path string, data []byte) error {
	m.files[path] = append([]byte(nil), data...)
	return nil
}
func (m *memStorage) Delete(path string) error {
	delete(m.files, path)
	return nil
}
func (m *memStorage) Exists(path string) bool {
	_, ok := m.files[path]
	return ok
}
func (m *memStorage) Rename(oldPath, newPath string) error {
	m.files[newPath] = m.files[oldPath]
	delete(m.files, oldPath)
	return nil
}

func TestDifferentialEngineVsZCode(t *testing.T) {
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

quit
q
`,
		"rooms/_main.if": `Start Room
%i 1..3
    Step $i
: goto #cave
`,
		"rooms/cave.if": `Dark Cave
! look
    : look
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
        ~
            Already got it!
`,
	})

	inputScript := "count\ngrab coin\ni\ncount\nroom\nquit\n"

	// 1. Run Go engine
	mockIO := engine.NewTestMockIO(inputScript)
	st := &memStorage{files: make(map[string][]byte)}
	e, err := engine.NewEngineWithStorage(mockIO, gameDir, false, false, nil, st)
	if err != nil {
		t.Fatalf("NewEngineWithStorage: %v", err)
	}
	e.BasePath = filepath.Dir(gameDir)
	e.GameDir = filepath.Base(gameDir)
	e.SaveDir = t.TempDir()
	e.Run("EN")
	goOut := strings.Join(mockIO.Output, "")

	// 2. Run compiled Z-machine .z5
	res, err := Compile(CompileOptions{GameDir: gameDir, Version: 5})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	zOut := runZVM(t, res.StoryBytes, inputScript)

	norm := func(s string) string {
		var lines []string
		for _, l := range strings.Split(s, "\n") {
			t := strings.TrimSpace(l)
			if t != "" {
				lines = append(lines, t)
			}
		}
		return strings.Join(lines, "\n")
	}

	if norm(goOut) != norm(zOut) {
		t.Fatalf("differential mismatch!\n=== Go Engine ===\n%s\n=== Z-Machine ===\n%s", norm(goOut), norm(zOut))
	}
}

func TestZCodeTargetFlags(t *testing.T) {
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
	out := runZVM(t, res.StoryBytes, "flags\nquit\n")
	want := "GO= false JS= false C= false Z= true GLULX= false MUD= false"
	if !strings.Contains(out, want) {
		t.Fatalf("expected Z-code target flags %q, got:\n%s", want, out)
	}
}

func TestStyleTagsNativeEvents(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Hello <#red#>red<#/red#> <#bg_blue#>bg<#/bg_blue#> <#bold#>bold<#/bold#> <#italic#>i<#/italic#> <#reverse#>r<#/reverse#> <#fixed#>f<#/fixed#> <#red#>x<#color_default#>host<#/color_default#>y<#/red#>
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir, Version: 5})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out, events, err := testvm.RunZMachineWithStyleEvents(res.StoryBytes, []string{"quit"})
	if err != nil {
		t.Fatalf("RunZMachineWithStyleEvents: %v", err)
	}
	if strings.Contains(out, "<#") {
		t.Fatalf("raw tags leaked into Z output: %q", out)
	}
	if !strings.Contains(out, "Hello red bg bold i r f xhosty") {
		t.Fatalf("unexpected text output: %q", out)
	}
	joined := strings.Join(events, "\n")
	for _, want := range []string{
		"set_colour:3,1", // red foreground, default background
		"set_colour:1,6", // default foreground, blue background
		"text_style:2",   // bold
		"text_style:4",   // italic
		"text_style:1",   // reverse
		"text_style:8",   // fixed pitch
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("style events missing %q; events:\n%s", want, joined)
		}
	}
}
