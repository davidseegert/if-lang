package phpgen

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type phpResp struct {
	Output  string                   `json:"output"`
	Choices []map[string]interface{} `json:"choices"`
	Status  string                   `json:"status"`
	Waiting string                   `json:"waiting"`
	Running bool                     `json:"running"`
	Cursor  int                      `json:"cursor"`
	Sid     string                   `json:"sid"`
}

func runPHPLint(t *testing.T, phpFile string) {
	t.Helper()
	phpPath, err := exec.LookPath("php")
	if err != nil {
		t.Skip("php not found in PATH")
	}
	cmd := exec.Command(phpPath, "-l", phpFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("php -l failed: %v\n%s", err, string(out))
	}
}

func runPHPRequests(t *testing.T, phpFile string, reqs []map[string]interface{}) []phpResp {
	t.Helper()
	phpPath, err := exec.LookPath("php")
	if err != nil {
		t.Skip("php not found in PATH")
	}
	var stdin bytes.Buffer
	for _, r := range reqs {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		stdin.Write(b)
		stdin.WriteByte('\n')
	}
	cmd := exec.Command(phpPath, phpFile)
	cmd.Stdin = &stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("php execution failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
	}
	if stderr.Len() > 0 {
		t.Fatalf("php emitted stderr:\n%s", stderr.String())
	}
	var resps []phpResp
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r phpResp
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("invalid JSON response %q: %v", line, err)
		}
		resps = append(resps, r)
	}
	if len(resps) != len(reqs) {
		t.Fatalf("expected %d responses, got %d\nstdout:\n%s", len(reqs), len(resps), stdout.String())
	}
	return resps
}

func TestPHPGenSinglePlayerSuite(t *testing.T) {
	gameDir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _start_room \"#_main\"\n$ _language \"EN\"\n$ _status true\n",
		"variables.if": `$ coins 10
$ picked ""
`,
		"words/_status.if": "^ _status\n    COINS: $$coins\n",
		"rooms/_main.if": `Welcome solo!
! flags
    GO= $_go JS= $_js C= $_c Z= $_z GLULX= $_glulx PHP= $_php MUD= $_mud
! add <number$n>
    : set $$coins + $$coins $n
    Now: $$coins
! mysave
    : save "slot1"
    SAVED
! myload
    : load "slot1"
    LOADED
! testchoice
    > Pick path:
      1 Left
        : set $$picked "left"
        LEFT_OK
      2 Right
        : set $$picked "right"
        RIGHT_OK
! testloopinput
    %i 1..2
        > <word&w> Word:
        GOT $i &w
    LOOP_DONE
`,
	})

	workDir := t.TempDir()
	phpPath := filepath.Join(workDir, "game.php")
	htmlPath := filepath.Join(workDir, "index.html")
	saveDir := filepath.Join(workDir, "save")

	res, err := Compile(CompileOptions{
		GameDir:    gameDir,
		OutputPath: phpPath,
		HTMLPath:   htmlPath,
		MudMode:    false,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if !strings.Contains(res.PHPSource, "const IF_MUD_MODE = false;") {
		t.Fatalf("expected IF_MUD_MODE = false")
	}
	if !strings.Contains(res.HTMLSource, "IFShell.mount") || !strings.Contains(res.HTMLSource, "MUD_MODE = false") {
		t.Fatalf("expected vanilla IFShell mount with MUD_MODE = false in HTML")
	}
	runPHPLint(t, phpPath)

	sidA := "aaaaaaaaaaaaaaaa"
	sidB := "bbbbbbbbbbbbbbbb"
	reqs := []map[string]interface{}{
		{"action": "start", "sid": sidA, "save_dir": saveDir},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "flags"},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "add 5"},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "mysave"},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "add 20"},
		// Independent session B should still start at 10 coins
		{"action": "start", "sid": sidB, "save_dir": saveDir},
		{"action": "input", "sid": sidB, "save_dir": saveDir, "input": "add 1"},
		// Session A loads slot1 -> back to 15 coins
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "myload"},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "add 0"},
		// Multi-request choice
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "testchoice"},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "Right"},
		// Multi-request input inside loop!
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "testloopinput"},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "alpha"},
		{"action": "input", "sid": sidA, "save_dir": saveDir, "input": "beta"},
	}

	resps := runPHPRequests(t, phpPath, reqs)
	if !strings.Contains(resps[0].Output, "Welcome solo!") || resps[0].Status != "COINS: 10" {
		t.Fatalf("unexpected start response: %+v", resps[0])
	}
	wantFlags := "GO= false JS= false C= false Z= false GLULX= false PHP= true MUD= false"
	if !strings.Contains(resps[1].Output, wantFlags) {
		t.Fatalf("expected flags %q, got %q", wantFlags, resps[1].Output)
	}
	if !strings.Contains(resps[2].Output, "Now: 15") || resps[2].Status != "COINS: 15" {
		t.Fatalf("expected Now: 15, got %+v", resps[2])
	}
	if !strings.Contains(resps[6].Output, "Now: 11") {
		t.Fatalf("expected isolated sidB coins 11, got %q", resps[6].Output)
	}
	if !strings.Contains(resps[8].Output, "Now: 15") {
		t.Fatalf("expected sidA loaded coins 15, got %q", resps[8].Output)
	}
	if resps[9].Waiting != "choice" || len(resps[9].Choices) != 2 {
		t.Fatalf("expected choice pause with 2 options, got %+v", resps[9])
	}
	if !strings.Contains(resps[10].Output, "RIGHT_OK") || resps[10].Waiting != "cmd" {
		t.Fatalf("expected RIGHT_OK after choice, got %+v", resps[10])
	}
	if resps[11].Waiting != "input_word" {
		t.Fatalf("expected input_word pause in loop, got %+v", resps[11])
	}
	if !strings.Contains(resps[12].Output, "GOT 1 alpha") || resps[12].Waiting != "input_word" {
		t.Fatalf("expected GOT 1 alpha and second pause, got %+v", resps[12])
	}
	if !strings.Contains(resps[13].Output, "GOT 2 beta") || !strings.Contains(resps[13].Output, "LOOP_DONE") || resps[13].Waiting != "cmd" {
		t.Fatalf("expected loop completion, got %+v", resps[13])
	}

	// Verify plain-text .if save file (no JSON) and ephemeral _vm.state cleaned up
	slotBytes, err := os.ReadFile(filepath.Join(saveDir, sidA, "slot1.if"))
	if err != nil {
		t.Fatalf("missing slot1.if: %v", err)
	}
	slotStr := string(slotBytes)
	if !strings.Contains(slotStr, "$coins 15") || strings.Contains(slotStr, "{") {
		t.Fatalf("expected clean .if save file, got:\n%s", slotStr)
	}
	if _, err := os.Stat(filepath.Join(saveDir, sidA, "_vm.state")); !os.IsNotExist(err) {
		t.Fatalf("expected ephemeral _vm.state to be deleted after turn completed")
	}
}

func TestPHPGenMUDSharedWorldAndMultiPlayer(t *testing.T) {
	gameDir := writeTestProject(t, map[string]string{
		"config.if": "$ _prompt \"> \"\n$ _mud_shared_drop_on_logout true\n",
		"variables.if": `$* lever_pulled false
$ personal_note "none"
`,
		"rooms/_login.if": `Login Room.
! register
    > <word&u> Username:
    > <word&p> Password:
    : mud_create_user &u &p
! login <word$u> <word$p>
    : mud_login $u $p
`,
		"rooms/_main.if": `Town Square.
$* fountain_coins 3
@* crown
    $* shine 10
    A golden crown.
    ! take
        : player_take @crown
        Holder: ..
        : print object_holder @crown
    ! drop
        : player_drop @crown
        Dropped crown.
! flags
    PHP= $_php MUD= $_mud PLAYER= $_player USER= $_mud_user NAME= $_player_name
! pull
    : set $$lever_pulled true
    Lever: $$lever_pulled
! checkworld
    Lever: $$lever_pulled Coins: $fountain_coins Shine: @crown$shine Holder: ..
    : print object_holder @crown
! say <text$msg>
    : mud_say $msg
! whisper <word$who> <text$msg>
    : mud_whisper $who $msg
! give <word$who>
    : mud_give $who @crown 1
! who
    : mud_online
! logout
    : mud_logout
`,
	})

	workDir := t.TempDir()
	phpPath := filepath.Join(workDir, "game.php")
	htmlPath := filepath.Join(workDir, "index.html")
	saveDir := filepath.Join(workDir, "save")

	res, err := Compile(CompileOptions{
		GameDir:    gameDir,
		OutputPath: phpPath,
		HTMLPath:   htmlPath,
		MudMode:    true,
	})
	if err != nil {
		t.Fatalf("Compile MUD: %v", err)
	}
	if !strings.Contains(res.PHPSource, "const IF_MUD_MODE = true;") {
		t.Fatalf("expected IF_MUD_MODE = true")
	}
	if !strings.Contains(res.HTMLSource, "MUD_MODE = true") {
		t.Fatalf("expected MUD_MODE = true in HTML")
	}
	runPHPLint(t, phpPath)

	sidAlice := "1111111111111111"
	sidBob := "2222222222222222"

	// Step 1: Register (via prompts to preserve display name casing) and log in Alice & Bob
	resps := runPHPRequests(t, phpPath, []map[string]interface{}{
		{"action": "start", "sid": sidAlice, "save_dir": saveDir},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "register"},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "Alice"},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "secret1"},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "login Alice secret1"},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "flags"},
		{"action": "start", "sid": sidBob, "save_dir": saveDir},
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "register"},
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "Bob"},
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "secret2"},
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "login Bob secret2"},
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "who"},
		// Alice pulls shared lever and takes unique @* crown
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "pull"},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "take crown"},
		// Bob checks world: sees lever=true and crown holder=alice
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "checkworld"},
		// Alice says hello & whispers to Bob, then gives crown to Bob
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "say hello world"},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "whisper Bob psst"},
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "give Bob"},
		// Bob polls events from cursor 0
		{"action": "poll", "sid": sidBob, "save_dir": saveDir, "cursor": 0},
		// Bob checks world -> holder is now bob; then Bob logs out -> crown drops!
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "checkworld"},
		{"action": "input", "sid": sidBob, "save_dir": saveDir, "input": "logout"},
		// Alice checks world -> crown holder is now empty!
		{"action": "input", "sid": sidAlice, "save_dir": saveDir, "input": "checkworld"},
	})

	if !strings.Contains(resps[4].Output, "Logged in as Alice.") || !strings.Contains(resps[4].Output, "Town Square.") {
		t.Fatalf("Alice login failed: %q", resps[4].Output)
	}
	if !strings.Contains(resps[5].Output, "PHP= false MUD= true PLAYER= @_player USER= alice NAME= Alice") {
		t.Fatalf("unexpected MUD flags: %q", resps[5].Output)
	}
	if !strings.Contains(resps[11].Output, "Alice") || !strings.Contains(resps[11].Output, "Bob") {
		t.Fatalf("expected Alice and Bob online: %q", resps[11].Output)
	}
	if !strings.Contains(resps[13].Output, "Holder: alice") {
		t.Fatalf("expected Alice holding crown: %q", resps[13].Output)
	}
	if !strings.Contains(resps[14].Output, "Lever: true") || !strings.Contains(resps[14].Output, "Holder: alice") {
		t.Fatalf("expected Bob to see shared lever and Alice's crown: %q", resps[14].Output)
	}
	if !strings.Contains(resps[17].Output, "You gave @crown to Bob.") {
		t.Fatalf("expected give confirmation: %q", resps[17].Output)
	}
	if !strings.Contains(resps[18].Output, "Alice says: hello world") || !strings.Contains(resps[18].Output, "Alice whispers: psst") {
		t.Fatalf("expected Bob poll to receive Alice's say and whisper: %q", resps[18].Output)
	}
	if !strings.Contains(resps[19].Output, "Holder: bob") {
		t.Fatalf("expected Bob holding crown after give: %q", resps[19].Output)
	}
	if strings.Contains(resps[21].Output, "Holder: bob") || strings.Contains(resps[21].Output, "Holder: alice") {
		t.Fatalf("expected crown dropped after Bob logout, got: %q", resps[21].Output)
	}

	// Verify sharded plain-text _world/ files
	worldVars, err := os.ReadFile(filepath.Join(saveDir, "_world", "variables.if"))
	if err != nil {
		t.Fatalf("expected _world/variables.if: %v", err)
	}
	if !strings.Contains(string(worldVars), "$* lever_pulled true") {
		t.Fatalf("unexpected _world/variables.if:\n%s", string(worldVars))
	}
	crownWorld, err := os.ReadFile(filepath.Join(saveDir, "_world", "objects", "crown.if"))
	if err != nil {
		t.Fatalf("expected _world/objects/crown.if: %v", err)
	}
	if !strings.Contains(string(crownWorld), "$* shine 10") {
		t.Fatalf("unexpected _world/objects/crown.if:\n%s", string(crownWorld))
	}
}
