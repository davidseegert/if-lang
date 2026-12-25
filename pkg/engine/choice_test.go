//go:build !js

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChoiceBlockDirectValidInput(t *testing.T) {
	script := `> What do you want to do?
  1 Nothing
    . You stand still.
  2 Run
    . You run away.
  3 Hide
    . You hide behind the curtain.`

	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.interpret(script)

	mockIO := e.IO.(*TestMockIO)
	if !e.hasPendingWait() {
		t.Fatalf("Expected pending choice after interpreting choice block")
	}

	e.RunTurn("2")
	output := strings.Join(mockIO.Output, "")

	if !strings.Contains(output, "What do you want to do?") {
		t.Errorf("Expected prompt in output, got:\n%s", output)
	}
	if !strings.Contains(output, "You run away.") {
		t.Errorf("Expected 'You run away.' in output, got:\n%s", output)
	}
	if strings.Contains(output, "You stand still.") || strings.Contains(output, "You hide behind the curtain.") {
		t.Errorf("Unselected option branches executed in output:\n%s", output)
	}
	if e.hasPendingWait() {
		t.Errorf("Expected pending choice to be cleared after valid selection")
	}
}

func TestChoiceBlockLoopRetry(t *testing.T) {
	script := `> Select an action:
  1 Attack
    . You swing your sword.
  2 Defend
    . You raise your shield.`

	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.interpret(script)

	// Invalid input "99" re-prompts and keeps choice pending
	e.RunTurn("99")
	if !e.hasPendingWait() {
		t.Fatalf("Expected choice to remain pending after invalid input")
	}

	// Valid input "1" resolves the choice
	e.RunTurn("1")

	mockIO := e.IO.(*TestMockIO)
	output := strings.Join(mockIO.Output, "")

	count := strings.Count(output, "Select an action:")
	if count != 2 {
		t.Errorf("Expected prompt to appear twice (initial + retry), got count %d in:\n%s", count, output)
	}
	if !strings.Contains(output, "You swing your sword.") {
		t.Errorf("Expected 'You swing your sword.' in output, got:\n%s", output)
	}
	if e.hasPendingWait() {
		t.Errorf("Expected choice to be cleared after valid input")
	}
}

func TestChoiceBlockOptionTextMatching(t *testing.T) {
	script := `> What do you want to do?
  1 Nothing
    . You stand still.
  2 Run
    . You run away.`

	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.interpret(script)
	e.RunTurn("Run")

	mockIO := e.IO.(*TestMockIO)
	output := strings.Join(mockIO.Output, "")

	if !strings.Contains(output, "You run away.") {
		t.Errorf("Expected matching by description 'Run' to execute option 2, got:\n%s", output)
	}
}

func TestChoiceBlockSetChoicesUI(t *testing.T) {
	script := `> What do you want to do?
  1 Nothing
    . You stand still.
  2 Run
    . You run away.`

	e := NewTestEngine("")
	e.BasePath = t.TempDir()
	e.interpret(script)

	mockIO := e.IO.(*TestMockIO)
	if len(mockIO.LastOptions) != 2 {
		t.Fatalf("Expected 2 options in SetChoices, got: %d", len(mockIO.LastOptions))
	}
	if mockIO.LastOptions[0].Key != "1" || mockIO.LastOptions[0].Text != "1 Nothing" {
		t.Errorf("Unexpected option 0: %+v", mockIO.LastOptions[0])
	}
	if mockIO.LastOptions[1].Key != "2" || mockIO.LastOptions[1].Text != "2 Run" {
		t.Errorf("Unexpected option 1: %+v", mockIO.LastOptions[1])
	}

	e.RunTurn("1")
	if len(mockIO.LastOptions) != 0 {
		t.Errorf("Expected SetChoices to be cleared after answer, got: %+v", mockIO.LastOptions)
	}

	output := strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "<# choice #>") ||
		!strings.Contains(output, "<# /choice #>") ||
		!strings.Contains(output, "<# choice_clear #>") {
		t.Errorf("Choice protocol tags should be present with default _tags=true, got:\n%s", output)
	}
}

func TestChoiceContinuationSkipsElseAndSupportsNestedAndReturn(t *testing.T) {
	t.Run("inside if skips else and runs lines after", func(t *testing.T) {
		script := `? true
    > Outer:
        1 Pick
            > Inner:
                1 Deep
                    DEEP_OK
            AFTER_INNER
    AFTER_OUTER
~
    ELSE_SHOULD_NOT_RUN
AFTER_IF`

		e := NewTestEngine("")
		e.BasePath = t.TempDir()
		e.interpret(script)
		e.RunTurn("1") // Pick -> opens Inner
		if !e.hasPendingWait() {
			t.Fatalf("expected nested choice to be pending")
		}
		e.RunTurn("1") // Deep -> runs AFTER_INNER, AFTER_OUTER, AFTER_IF

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		for _, want := range []string{"DEEP_OK", "AFTER_INNER", "AFTER_OUTER", "AFTER_IF"} {
			if !strings.Contains(output, want) {
				t.Errorf("expected %q in output, got:\n%s", want, output)
			}
		}
		if strings.Contains(output, "ELSE_SHOULD_NOT_RUN") {
			t.Errorf("else branch should not have executed:\n%s", output)
		}
	})

	t.Run("return inside choice discards continuation", func(t *testing.T) {
		script := `> Menu:
    1 Exit early
        EARLY_OK
        : return
        NEVER_INNER
NEVER_AFTER`

		e := NewTestEngine("")
		e.BasePath = t.TempDir()
		e.interpret(script)
		e.RunTurn("1")

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, "EARLY_OK") {
			t.Errorf("expected EARLY_OK in output, got:\n%s", output)
		}
		for _, unwanted := range []string{"NEVER_INNER", "NEVER_AFTER"} {
			if strings.Contains(output, unwanted) {
				t.Errorf("unexpected %q after : return:\n%s", unwanted, output)
			}
		}
	})

	t.Run("persists pending choice across engine restarts", func(t *testing.T) {
		baseDir := t.TempDir()
		gameDir := filepath.Join(baseDir, "data")
		roomsDir := filepath.Join(gameDir, "rooms")
		if err := os.MkdirAll(roomsDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gameDir, "config.if"), []byte("$ _start_room \"#_main\"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gameDir, "variables.if"), []byte("$ found 0\n"), 0644); err != nil {
			t.Fatal(err)
		}
		mainIF := `Hallway.
! talk
    > Ask what?
        1 Secret
            : set $$found 1
            SECRET_ANSWER
    DONE_TALK
`
		if err := os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(mainIF), 0644); err != nil {
			t.Fatal(err)
		}

		// Process 1: init + open choice menu
		io1 := NewTestMockIO("")
		e1, err := NewEngine(io1, gameDir, false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		e1.BasePath = baseDir
		e1.GameDir = "data"
		e1.SessionID = "persist_choice"
		e1.ResumeSession("EN")
		e1.RunTurn("talk")
		if !e1.hasPendingWait() {
			t.Fatalf("expected pending wait after talk")
		}
		// Verify save file uses plain-text $_wait keys (no base64/JSON blob)
		saveBytes, err := os.ReadFile(e1.getCurrentFilePath())
		if err != nil {
			t.Fatalf("read save file: %v", err)
		}
		saveText := string(saveBytes)
		for _, want := range []string{"$_wait choice", "$_wait_file rooms/_main.if", "$_wait_line "} {
			if !strings.Contains(saveText, want) {
				t.Errorf("expected plain-text key %q in save file, got:\n%s", want, saveText)
			}
		}
		if strings.Contains(saveText, "$_choice") {
			t.Errorf("unexpected legacy $_choice blob in save file:\n%s", saveText)
		}

		// Process 2: brand new Engine resumes session and answers choice
		io2 := NewTestMockIO("")
		e2, err := NewEngine(io2, gameDir, false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		e2.BasePath = baseDir
		e2.GameDir = "data"
		e2.SessionID = "persist_choice"
		if !e2.ResumeSession("EN") {
			t.Fatalf("expected second engine to resume existing session")
		}
		if len(io2.LastOptions) != 1 {
			t.Fatalf("expected SetChoices synced on resume, got %d options", len(io2.LastOptions))
		}
		e2.RunTurn("1")

		out2 := strings.Join(io2.Output, "")
		if !strings.Contains(out2, "SECRET_ANSWER") || !strings.Contains(out2, "DONE_TALK") {
			t.Errorf("expected resumed choice branch and continuation, got:\n%s", out2)
		}
		if strings.Contains(out2, "Hallway.") {
			t.Errorf("resumed session should not re-print intro:\n%s", out2)
		}
		val, ok := e2.getVariable("$$found")
		if !ok || val != "1" {
			t.Errorf("expected $$found=1, got %q (ok=%v)", val, ok)
		}
	})
}

func TestChoiceAutoNumberDotValues(t *testing.T) {
	script := `> What do you do?
  0.secret Hidden option ? false
    SECRET
  0.open_door "Open" the door ? true
    OPENED
  0.go-away Walk away
    WALKED
  0 Stay put
    STAYED
  0.5 Half step
    HALF`

	t.Run("display, UI payload, and matching by hidden value", func(t *testing.T) {
		e := NewTestEngine("")
		e.BasePath = t.TempDir()
		e.interpret(script)

		mockIO := e.IO.(*TestMockIO)
		if len(mockIO.LastOptions) != 4 {
			t.Fatalf("expected 4 visible options, got %d: %+v", len(mockIO.LastOptions), mockIO.LastOptions)
		}
		wantUI := []ChoiceOption{
			{Key: "1", Value: "open_door", Text: `1 "Open" the door`, Label: `1 "Open" the door`, Description: `"Open" the door`},
			{Key: "2", Value: "go-away", Text: "2 Walk away", Label: "2 Walk away", Description: "Walk away"},
			{Key: "3", Value: "3", Text: "3 Stay put", Label: "3 Stay put", Description: "Stay put"},
			{Key: "0.5", Value: "0.5", Text: "0.5 Half step", Label: "0.5 Half step", Description: "Half step"},
		}
		for i, want := range wantUI {
			got := mockIO.LastOptions[i]
			if got != want {
				t.Errorf("option %d = %+v, want %+v", i, got, want)
			}
		}

		// Hidden option value and raw authored tokens must not match
		for _, bad := range []string{"secret", "0", "0.open_door"} {
			e.RunTurn(bad)
			if !e.hasPendingWait() {
				t.Fatalf("expected %q to be rejected and keep choice pending", bad)
			}
		}

		// Case-insensitive match on hidden value
		e.RunTurn("OPEN_DOOR")
		if e.hasPendingWait() {
			t.Fatalf("expected OPEN_DOOR to resolve choice")
		}
		out := strings.Join(mockIO.Output, "")
		if !strings.Contains(out, "OPENED") {
			t.Errorf("expected OPENED in output, got:\n%s", out)
		}
		if strings.Contains(out, "0.open_door") || strings.Contains(out, "open_door") {
			t.Errorf("hidden value leaked into output:\n%s", out)
		}
	})

	t.Run("match by effective number, fulltext, description, and float literal key", func(t *testing.T) {
		cases := []struct {
			input string
			want  string
		}{
			{"2", "WALKED"},
			{"2 walk away", "WALKED"},
			{"walk away", "WALKED"},
			{"go-away", "WALKED"},
			{"3", "STAYED"},
			{"0.5", "HALF"},
		}
		for _, tc := range cases {
			e := NewTestEngine("")
			e.BasePath = t.TempDir()
			e.interpret(script)
			e.RunTurn(tc.input)
			if e.hasPendingWait() {
				t.Fatalf("input %q did not resolve choice", tc.input)
			}
			out := strings.Join(e.IO.(*TestMockIO).Output, "")
			if !strings.Contains(out, tc.want) {
				t.Errorf("input %q: expected %q in output, got:\n%s", tc.input, tc.want, out)
			}
		}
	})
}
