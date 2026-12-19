package cgen

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/pkg/engine"
)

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

func compileAndRunC(t *testing.T, cSrc, workDir, stdin string) string {
	t.Helper()
	return compileAndRunCEnv(t, cSrc, workDir, stdin, nil)
}

func compileAndRunCEnv(t *testing.T, cSrc, workDir, stdin string, extraEnv []string) string {
	t.Helper()
	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("cc compiler not found in PATH")
	}

	cFile := filepath.Join(workDir, "game.c")
	binFile := filepath.Join(workDir, "game_bin")
	if err := os.WriteFile(cFile, []byte(cSrc), 0644); err != nil {
		t.Fatalf("write C file: %v", err)
	}

	ccCmd := exec.Command(ccPath, "-std=c89", "-pedantic", "-Wall", "-Wextra", "-Werror", cFile, "-lm", "-o", binFile)
	if out, err := ccCmd.CombinedOutput(); err != nil {
		t.Fatalf("cc -std=c89 -pedantic -Wall -Wextra -Werror failed: %v\n%s", err, string(out))
	}

	runCmd := exec.Command(binFile)
	runCmd.Dir = workDir
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "NO_COLOR=") || strings.HasPrefix(kv, "IF_COLOR=") || strings.HasPrefix(kv, "IF_SEED=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "IF_SEED=42")
	env = append(env, extraEnv...)
	runCmd.Env = env
	runCmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	runCmd.Stdout = &stdout
	runCmd.Stderr = &stderr
	if err := runCmd.Run(); err != nil {
		t.Fatalf("compiled binary failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
	}
	if stderr.Len() > 0 {
		t.Fatalf("compiled binary emitted stderr:\n%s", stderr.String())
	}
	return stdout.String()
}

func TestCGenSyntheticFeatureSuite(t *testing.T) {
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
    : print and_all true true
    : print or_all false true
    : print and = 0 0 or_n 2 false true
    : print and_n 3 true true false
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
! north
    Going north!
    : goto #garden
! buy <number$qty> <word$color> potion
    Bought $qty $color potions!
! checktemp
    TempAfter: &local_temp
@ brass_lamp < BaseItem
    $ msg "It shines!"
    ! take
        : player_take @brass_lamp
        Took lamp.
`,
		"rooms/garden.if": `In Garden.
BubRead: $bub / $$bub
HasLamp: ..
? player_has @brass_lamp
    YES
~
    NO
`,
	})

	res, err := Compile(CompileOptions{GameDir: gameDir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	inputs := strings.Join([]string{
		"testmath",
		"mysave",
		"status",
		"testflow",
		"get brass lamp",
		"rub brass lamp",
		"inventory",
		"buy 4 emerald potion",
		"room",
		"checktemp",
		"n",
		"myload",
		"status",
		"testchoice",
		"Right",
		"testinput",
		"magic",
		"15",
		"1.75",
		"hello cgen",
		"testquit",
	}, "\n") + "\n"

	out := compileAndRunC(t, res.CSource, t.TempDir(), inputs)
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
		"brass lamp",
		"Bought 4 emerald potions!",
		"ROOM: #hall.",
		"TempAfter: ERROR",
		"Going north!",
		"HasLamp: YES",
		"LOADED",
		"RIGHT_CHOSEN",
		"IW: magic",
		"IN: 15",
		"IF: 1.75",
		"IT: hello cgen",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("C output missing %q\n--- full output ---\n%s", want, out)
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

func TestDifferentialEngineVsCGen(t *testing.T) {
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
	inputScript := "count\ngrab coin\ncount\nroom\nquit\n"

	mockIO := engine.NewTestMockIO(inputScript)
	e, err := engine.NewEngineWithStorage(mockIO, gameDir, false, false, nil, &memStorage{files: make(map[string][]byte)})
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
		t.Fatal(err)
	}
	cOut := compileAndRunC(t, res.CSource, t.TempDir(), inputScript)

	norm := func(s string) string {
		var lines []string
		for _, l := range strings.Split(s, "\n") {
			if t := strings.TrimSpace(l); t != "" {
				lines = append(lines, t)
			}
		}
		return strings.Join(lines, "\n")
	}
	if norm(goOut) != norm(cOut) {
		t.Fatalf("differential mismatch!\n=== Go ===\n%s\n=== C ===\n%s", norm(goOut), norm(cOut))
	}
}

func TestCGenSysInputCaseAndReadOnly(t *testing.T) {
	gameDir := writeTestProject(t, map[string]string{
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
	res, err := Compile(CompileOptions{GameDir: gameDir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out := compileAndRunC(t, res.CSource, t.TempDir(), "  Go North  \ntrywrite\nquit\n")
	for _, want := range []string{"Raw: Go North", "ERROR: System variable is read-only.", "After: trywrite"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output, got:\n%s", want, out)
		}
	}
}

func TestCGenTargetFlags(t *testing.T) {
	gameDir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Target room.
! flags
    GO= $_go JS= $_js C= $_c Z= $_z GLULX= $_glulx MUD= $_mud
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: gameDir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out := compileAndRunC(t, res.CSource, t.TempDir(), "flags\nquit\n")
	want := "GO= false JS= false C= true Z= false GLULX= false MUD= false"
	if !strings.Contains(out, want) {
		t.Fatalf("expected C target flags %q, got:\n%s", want, out)
	}
}

func TestCGenStyleTagsANSI(t *testing.T) {
	dir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n",
		"rooms/_main.if": `Hello <#red#>red<#/red#> <#bold#>bold<#/bold#>
! quit
    : quit
`,
	})
	res, err := Compile(CompileOptions{GameDir: dir})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	plain := compileAndRunCEnv(t, res.CSource, t.TempDir(), "quit\n", nil)
	if strings.Contains(plain, "\x1b[") {
		t.Errorf("piped C output should not contain ANSI escapes: %q", plain)
	}
	if !strings.Contains(plain, "Hello red bold") {
		t.Errorf("piped C output missing text: %q", plain)
	}
	colored := compileAndRunCEnv(t, res.CSource, t.TempDir(), "quit\n", []string{"IF_COLOR=1"})
	if !strings.Contains(colored, "\x1b[0;31;49m") {
		t.Errorf("expected red ANSI SGR with IF_COLOR=1, got %q", colored)
	}
	if !strings.Contains(colored, "\x1b[0;1;39;49m") {
		t.Errorf("expected bold ANSI SGR with IF_COLOR=1, got %q", colored)
	}
	noColor, err := Compile(CompileOptions{GameDir: dir, Tags: boolPtr(false)})
	if err != nil {
		t.Fatalf("Compile tags=false: %v", err)
	}
	if strings.Contains(noColor.CSource, "rt_style_fg_open(2);") {
		t.Errorf("tags=false should omit style calls from generated C")
	}
	out := compileAndRunCEnv(t, noColor.CSource, t.TempDir(), "quit\n", []string{"IF_COLOR=1"})
	if strings.Contains(out, "\x1b[") {
		t.Errorf("tags=false C output should stay plain even with IF_COLOR=1: %q", out)
	}
}

func boolPtr(b bool) *bool { return &b }
