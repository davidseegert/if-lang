//go:build !js

package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestProject(t *testing.T, testContent string) string {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	testDir := filepath.Join(root, "test")
	if err := os.MkdirAll(filepath.Join(dataDir, "rooms"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"config.if": `$ _prompt "> "
$ _start_room "#_main"
$ _language "EN"
`,
		"variables.if": `$ score 0
`,
		"commands.if": `! buy <word$item>
    & inroom 0
    ? = #_main $_room
        : set &inroom 1
    ? str_contains $item "bread"
        Buy bread branch.
    ~ str_contains $item "rum"
        Buy rum branch.
    ~ str_contains $item "oil"
        Buy oil branch.
    ~
        Fallback branch.
`,
		"rooms/_main.if": "Test room.\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(dataDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(testDir, "shop.iftest"), []byte(testContent), 0o644); err != nil {
		t.Fatal(err)
	}
	return dataDir
}

func TestRunTestCLI_Passes(t *testing.T) {
	dataDir := writeTestProject(t, `TEST oil_branch
    INPUT buy oil
    OUTPUT Buy oil branch.

TEST conditional_arrange
    ? = 1 1
        : set $$score 5
    ~
        : set $$score 9
    EXPECT = 5 $$score
    INPUT buy rum
    OUTPUT Buy rum branch.
`)
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d\noutput:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "PASS") || !strings.Contains(out.String(), "2 passed, 0 failed") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}

func TestRunTestCLI_FailsWithDiagnostics(t *testing.T) {
	dataDir := writeTestProject(t, `TEST should_fail
    INPUT buy oil
    OUTPUT Buy rum branch.
`)
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d\noutput:\n%s", code, out.String())
	}
	for _, want := range []string{"FAIL", "should_fail", "OUTPUT not found", "Buy oil branch."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report missing %q:\n%s", want, out.String())
		}
	}
}

func TestRunTestCLI_ShorthandRejected(t *testing.T) {
	dataDir := writeTestProject(t, "TEST old_style\n    > buy oil\n    < Buy oil branch.\n")
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 1 {
		t.Fatalf("expected exit 1 for removed >/< shorthand, got %d\noutput:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "use INPUT/OUTPUT instead") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}

// Lines at the same indentation as a ?/~ line are outside the
// conditional chain, just like in .if files. Previously they stayed
// gated by the last branch, so assertions and directives after an
// else block were silently skipped.
func TestRunTestCLI_ConditionalScoping(t *testing.T) {
	t.Run("unconditional_after_else_branch", func(t *testing.T) {
		dataDir := writeTestProject(t, `TEST same_indent_after_else
    ? = 1 1
        : set $$score 5
    ~
        : set $$score 9
    : set $$score 3
    ? = 1 1
        EXPECT = 3 $$score
`)
		var out bytes.Buffer
		code := RunTestCLI([]string{"-game", dataDir}, &out)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d\noutput:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "1 passed, 0 failed") {
			t.Fatalf("unexpected report:\n%s", out.String())
		}
	})

	t.Run("unconditional_after_false_if", func(t *testing.T) {
		dataDir := writeTestProject(t, `TEST same_indent_after_false_if
    ? = 1 0
        : set $$score 9
    : set $$score 4
    ? = 1 1
        EXPECT = 4 $$score
`)
		var out bytes.Buffer
		code := RunTestCLI([]string{"-game", dataDir}, &out)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d\noutput:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "1 passed, 0 failed") {
			t.Fatalf("unexpected report:\n%s", out.String())
		}
	})

	t.Run("nested_chains_restore_outer_branch", func(t *testing.T) {
		dataDir := writeTestProject(t, `TEST nested_chains
    ? = 1 1
        : set $$score 10
        ? = 1 0
            : set $$score 99
        : set $$score + 5 $$score
        ? = 1 1
            : set $$score + 1 $$score
    ~
        : set $$score 50
    EXPECT = 16 $$score
`)
		var out bytes.Buffer
		code := RunTestCLI([]string{"-game", dataDir}, &out)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d\noutput:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "1 passed, 0 failed") {
			t.Fatalf("unexpected report:\n%s", out.String())
		}
	})

	t.Run("shorthand_after_else_is_not_skipped", func(t *testing.T) {
		dataDir := writeTestProject(t, `TEST shorthand_after_else
    ? = 1 1
        : set $$score 5
    ~
        : set $$score 9
    > buy rum
`)
		var out bytes.Buffer
		code := RunTestCLI([]string{"-game", dataDir}, &out)
		if code != 1 {
			t.Fatalf("expected exit 1 for shorthand after conditional, got %d\noutput:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "use INPUT/OUTPUT instead") {
			t.Fatalf("unexpected report:\n%s", out.String())
		}
	})
}

func TestRunTestCLI_NoTestFolder(t *testing.T) {
	dataDir := writeTestProject(t, "TEST only\n    EXPECT = 1 1\n")
	if err := os.RemoveAll(filepath.Join(filepath.Dir(dataDir), "test")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 1 {
		t.Fatalf("expected exit 1 for missing test folder, got %d\noutput:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "no .iftest files found") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}

func writeChoiceProject(t *testing.T, testContent string) string {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	testDir := filepath.Join(root, "test")
	if err := os.MkdirAll(filepath.Join(dataDir, "rooms"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"config.if": `$ _prompt "> "
$ _start_room "#_main"
$ _language "EN"
`,
		"variables.if": `$ score 0
`,
		"commands.if": `! gamble
    > Pick a side:
        1 Heads
            : set $$score 11
            Heads branch.
        2 Tails
            : set $$score 22
            Tails branch.

! ping
    Bare ping.

! ping <word$what>
    Specific ping $what

! nested
    > Outer question:
        0 Go inner
            > Inner question:
                1 Deep
                    : set $$score 33
                    Deep branch.
        0 Stay here
            Stayed branch.
`,
		"rooms/_main.if": "Test room.\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(dataDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(testDir, "choice.iftest"), []byte(testContent), 0o644); err != nil {
		t.Fatal(err)
	}
	return dataDir
}

// A choice menu blocking inside a turn must be answered by the next
// INPUT line (number, label, or retry after an invalid answer),
// mirroring stdin lines in the CLI.
func TestRunTestCLI_ChoiceAnsweredByNextInput(t *testing.T) {
	dataDir := writeChoiceProject(t, `TEST menu_retry_then_number
    INPUT gamble
    OUTPUT Pick a side:
    INPUT 99
    INPUT 1
    OUTPUT Heads branch.
    EXPECT = 11 $$score

TEST menu_nested
    INPUT nested
    INPUT 1
    INPUT 1
    OUTPUT Deep branch.
    EXPECT = 33 $$score

TEST menu_without_answer_aborts
    INPUT gamble
    OUTPUT Pick a side:
    EXPECT = 0 $$score

TEST menu_with_comment_between_trigger_and_answer
    INPUT gamble
    ' parser drops comment lines entirely, so this cannot abort the menu
    INPUT 2
    OUTPUT Tails branch.
    EXPECT = 22 $$score
`)
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d\noutput:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "4 passed, 0 failed") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}

// Global commands are scored by specificity (most name tokens
// wins, earliest definition breaks ties), not by file order.
func TestRunTestCLI_GlobalScoringPrefersSpecificCommand(t *testing.T) {
	dataDir := writeChoiceProject(t, `TEST specific_beats_bare_despite_order
    INPUT ping pong
    OUTPUT Specific ping pong
    INPUT ping
    OUTPUT Bare ping.
`)
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d\noutput:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "1 passed, 0 failed") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}

func writeIntroProject(t *testing.T, testContent string) string {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	testDir := filepath.Join(root, "test")
	if err := os.MkdirAll(filepath.Join(dataDir, "rooms"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"config.if": `$ _prompt "> "
$ _start_room "#_main"
$ _language "EN"
`,
		"variables.if": `$ score 0
`,
		"rooms/_main.if": `Intro start room.
> Begin how?
    1 Quick
        : set $$score 5
        QUICK_START
    2 Slow
        SLOW_START
: goto #second
`,
		"rooms/second.if": "Second room.\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(dataDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(testDir, "intro.iftest"), []byte(testContent), 0o644); err != nil {
		t.Fatal(err)
	}
	return dataDir
}

// Output produced during engine init (intro / start room) is not
// discarded: OUTPUT before the first INPUT asserts against it,
// and a choice menu in the start room consumes its answer from
// the first INPUT line like any other menu.
func TestRunTestCLI_IntroOutputBeforeFirstInput(t *testing.T) {
	dataDir := writeIntroProject(t, `TEST intro_choice_by_number
    OUTPUT Intro start room.
    OUTPUT Begin how?
    INPUT 1
    OUTPUT QUICK_START
    EXPECT = 5 $$score
    EXPECT = "#second" $_room

TEST intro_choice_by_label_text
    OUTPUT Intro start room.
    INPUT Slow
    OUTPUT SLOW_START
    EXPECT = 0 $$score
`)
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d\noutput:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "2 passed, 0 failed") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}

// Unlike .if, plain text has no meaning at test level: only special
// lines are allowed. Text inside an OUTPUT payload block or a %
// arrange block is consumed by its handler and stays legal.
func TestRunTestCLI_PlainTextFailsButBlocksAllowText(t *testing.T) {
	dataDir := writeTestProject(t, `TEST plain_text_fails
    INPUT buy oil
    Jetzt kauft Lukas Oel.
    EXPECT = 0 $$score

TEST bare_output_payload_is_not_plain_text
    INPUT buy oil
    OUTPUT
        Buy oil branch.

TEST arrange_block_may_contain_text
    %x 1..2
        loop text $x
        : set $$score + $x $$score
    EXPECT = 3 $$score
`)
	var out bytes.Buffer
	code := RunTestCLI([]string{"-game", dataDir}, &out)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d\noutput:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "plain text is not allowed") ||
		!strings.Contains(out.String(), "2 passed, 1 failed") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}
