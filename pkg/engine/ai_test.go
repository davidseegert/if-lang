package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type stubAIResolver struct {
	calls   int
	lastReq AIRequest
	fn      func(req AIRequest) (AIResult, error)
}

func (s *stubAIResolver) Resolve(ctx context.Context, req AIRequest) (AIResult, error) {
	s.calls++
	s.lastReq = req
	if s.fn != nil {
		return s.fn(req)
	}
	return AIResult{}, nil
}

type aiCaptureIO struct {
	*TestMockIO
}

func (c *aiCaptureIO) GetOutput() string {
	return strings.Join(c.Output, "")
}

func (c *aiCaptureIO) Reset() {
	c.Output = nil
}

func setupAIGame(t *testing.T, files map[string]string) (*Engine, *aiCaptureIO) {
	t.Helper()
	tmpDir := t.TempDir()
	gameDir := filepath.Join(tmpDir, "data")
	saveDir := filepath.Join(tmpDir, "save")
	for rel, content := range files {
		full := filepath.Join(gameDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	capIO := &aiCaptureIO{TestMockIO: NewTestMockIO("")}
	e, err := NewEngine(capIO, gameDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.SaveDir = saveDir
	e.bootstrapRuntime("EN")
	e.initNewGame()
	capIO.Reset()
	return e, capIO
}

func TestAIFallbackResolvesObjectAndPlaceholders(t *testing.T) {
	e, capIO := setupAIGame(t, map[string]string{
		"config.if": strings.Join([]string{
			`$ _message_unknown_command "Unknown command."`,
			`$ _message_cant_do_that "Cannot do that."`,
			`$ _message_ai_resolved "(interpreted as: &_command .. )"`,
		}, "\n"),
		"commands.if": strings.Join([]string{
			"! look",
			"    You look around.",
			"! quit",
			"    Goodbye.",
			"! login <password&pw>",
			"    Logged in.",
		}, "\n"),
		"ai/prompt.if": strings.Join([]string{
			"' Game-specific AI hint",
			"Prefer room objects over globals.",
		}, "\n"),
		"rooms/_main.if": strings.Join([]string{
			"You are in a shop.",
			"@ lamp",
			"    A warm brass lamp.",
			"    ! take",
			"        You take the lamp.",
			"@ merchant",
			"    ! sell <number$amount:1..99> <object$item> for <number$price>",
			"        Sold $amount of $item for $price gold.",
			"@ apple",
			"    A crisp red apple.",
			"@ secret",
			"    $ _location #_hidden",
			"    ! pull",
			"        Secret pulled!",
		}, "\n"),
	})

	stub := &stubAIResolver{}
	e.SetAIResolver(stub, AIModeFallback, 4000)

	// 1. Deterministic match must NOT call AI
	e.RunTurn("take lamp")
	if stub.calls != 0 {
		t.Fatalf("expected 0 AI calls on deterministic match, got %d", stub.calls)
	}
	if !strings.Contains(capIO.GetOutput(), "You take the lamp.") {
		t.Fatalf("expected normal take output, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// 2. Fallback on unknown command resolves @lamp!take & verifies catalog exclusions
	stub.fn = func(req AIRequest) (AIResult, error) {
		return AIResult{Command: "@lamp!take"}, nil
	}
	e.RunTurn("grab the lantern")
	if stub.calls != 1 {
		t.Fatalf("expected 1 AI call, got %d", stub.calls)
	}
	if strings.Contains(stub.lastReq.Catalog, "@secret") {
		t.Errorf("hidden object @secret leaked into catalog:\n%s", stub.lastReq.Catalog)
	}
	if strings.Contains(stub.lastReq.Catalog, "!quit") {
		t.Errorf("meta command !quit leaked into catalog:\n%s", stub.lastReq.Catalog)
	}
	if strings.Contains(stub.lastReq.Catalog, "login") {
		t.Errorf("password command leaked into catalog:\n%s", stub.lastReq.Catalog)
	}
	if stub.lastReq.Prompt != "Prefer room objects over globals." {
		t.Errorf("unexpected game prompt: %q", stub.lastReq.Prompt)
	}
	out := capIO.GetOutput()
	if !strings.Contains(out, "(interpreted as: @lamp!take)") || !strings.Contains(out, "You take the lamp.") {
		t.Errorf("unexpected fallback output: %q", out)
	}
	if strings.Contains(out, "Unknown command.") {
		t.Errorf("unknown command message should be suppressed on AI success: %q", out)
	}
	capIO.Reset()

	// 3. Complex multi-placeholder command with range validation
	stub.fn = func(req AIRequest) (AIResult, error) {
		return AIResult{Command: "@merchant!sell 3 apple for 50"}, nil
	}
	e.RunTurn("offer the shopkeep three apples for fifty coins")
	out = capIO.GetOutput()
	if !strings.Contains(out, "Sold 3 of @apple for 50 gold.") {
		t.Errorf("expected placeholder dispatch, got %q", out)
	}
	capIO.Reset()

	// 4. Out-of-bounds placeholder from AI must be rejected (fail-open)
	stub.fn = func(req AIRequest) (AIResult, error) {
		return AIResult{Command: "@merchant!sell 500 apple for 50"}, nil
	}
	e.RunTurn("offer way too many apples")
	if !strings.Contains(capIO.GetOutput(), "Unknown command.") {
		t.Errorf("expected out-of-range AI guess to fail open, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// 5. Hallucinated hidden object or meta command rejected by allowlist
	stub.fn = func(req AIRequest) (AIResult, error) {
		return AIResult{Command: "@secret!pull"}, nil
	}
	e.RunTurn("frob hidden thing")
	out = capIO.GetOutput()
	if strings.Contains(out, "Secret pulled!") || !strings.Contains(out, "Unknown command.") {
		t.Errorf("hidden object must not execute via AI: %q", out)
	}
	capIO.Reset()

	// 6. Bare object inspection via @apple
	stub.fn = func(req AIRequest) (AIResult, error) {
		return AIResult{Command: "@apple"}, nil
	}
	e.RunTurn("inspect the red fruit")
	if !strings.Contains(capIO.GetOutput(), "A crisp red apple.") {
		t.Errorf("expected bare object inspection, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// 7. Resolver error fails open cleanly
	stub.fn = func(req AIRequest) (AIResult, error) {
		return AIResult{Stderr: "boom"}, errors.New("provider down")
	}
	e.RunTurn("nonsense verb")
	if !strings.Contains(capIO.GetOutput(), "Unknown command.") {
		t.Errorf("expected unknown command on resolver error, got %q", capIO.GetOutput())
	}
}

func TestAIAmbiguityDoesNotTriggerFallback(t *testing.T) {
	e, capIO := setupAIGame(t, map[string]string{
		"config.if": `$ _message_ambiguous "Which one: &_objects .. ?"`,
		"rooms/_main.if": strings.Join([]string{
			"@ red_key",
			"@ key",
			"    ! take",
			"        Took red key.",
			"@ blue_key",
			"@ key",
			"    ! take",
			"        Took blue key.",
		}, "\n"),
	})

	stub := &stubAIResolver{
		fn: func(req AIRequest) (AIResult, error) {
			return AIResult{Command: "@red key!take"}, nil
		},
	}
	e.SetAIResolver(stub, AIModeFallback, 4000)

	e.RunTurn("take key")
	if stub.calls != 0 {
		t.Fatalf("AI fallback must not run on ambiguous input, got %d calls", stub.calls)
	}
	if !strings.Contains(capIO.GetOutput(), "Which one:") {
		t.Errorf("expected ambiguity prompt, got %q", capIO.GetOutput())
	}
}

func TestAIAlwaysModeAndMetaBypass(t *testing.T) {
	e, capIO := setupAIGame(t, map[string]string{
		"config.if": `$ _message_unknown_command "Unknown."`,
		"commands.if": strings.Join([]string{
			"! quit",
			"    Quitting cleanly.",
		}, "\n"),
		"rooms/_main.if": strings.Join([]string{
			"@ lamp",
			"    ! take",
			"        Took lamp.",
			"    ! rub",
			"        Rubbed lamp.",
		}, "\n"),
	})

	// In always mode, AI runs BEFORE deterministic parser
	stub := &stubAIResolver{
		fn: func(req AIRequest) (AIResult, error) {
			return AIResult{Command: "@lamp!rub"}, nil
		},
	}
	e.SetAIResolver(stub, AIModeAlways, 4000)

	e.RunTurn("take lamp")
	if stub.calls != 1 {
		t.Fatalf("expected AI to run first in always mode, calls=%d", stub.calls)
	}
	if !strings.Contains(capIO.GetOutput(), "Rubbed lamp.") {
		t.Errorf("expected AI result in always mode, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// Fail open to deterministic parser when AI returns no match
	stub.fn = func(req AIRequest) (AIResult, error) {
		return AIResult{Command: ""}, nil
	}
	e.RunTurn("take lamp")
	if !strings.Contains(capIO.GetOutput(), "Took lamp.") {
		t.Errorf("expected deterministic fallback when AI returns empty in always mode, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// Meta command (quit) bypasses AI even in always mode
	callsBefore := stub.calls
	e.RunTurn("quit")
	if stub.calls != callsBefore {
		t.Errorf("meta command quit must bypass AI in always mode")
	}
	if !strings.Contains(capIO.GetOutput(), "Quitting cleanly.") {
		t.Errorf("expected quit to run deterministically, got %q", capIO.GetOutput())
	}
}

func TestAIWordAndSystemVariable(t *testing.T) {
	e, capIO := setupAIGame(t, map[string]string{
		"config.if": `$ _message_unknown_command "Unknown."`,
		"rooms/_main.if": strings.Join([]string{
			"! show mode",
			"    Mode: $$_ai_mode",
			"! enable fallback",
			"    : ai \"fallback\"",
			"! enable always",
			"    : ai \"always\"",
			"! disable ai",
			"    : ai \"off\"",
			"! bad mode",
			"    : ai \"invalid\"",
			"! try set",
			"    : set $$_ai_mode \"always\"",
		}, "\n"),
	})

	// Without a resolver attached, $$_ai_mode is always "off" even after : ai always
	e.RunTurn("enable always")
	capIO.Reset()
	e.RunTurn("show mode")
	if !strings.Contains(capIO.GetOutput(), "Mode: off") {
		t.Errorf("without resolver, expected Mode: off, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// Attach resolver with default "off"; saved game override ("always") takes effect
	stub := &stubAIResolver{}
	e.SetAIResolver(stub, AIModeOff, 4000)
	e.RunTurn("show mode")
	if !strings.Contains(capIO.GetOutput(), "Mode: always") {
		t.Errorf("expected Mode: always from game state, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// Switch to fallback via : ai word
	e.RunTurn("enable fallback")
	capIO.Reset()
	e.RunTurn("show mode")
	if !strings.Contains(capIO.GetOutput(), "Mode: fallback") {
		t.Errorf("expected Mode: fallback, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// Invalid mode rejected
	e.RunTurn("bad mode")
	if !strings.Contains(capIO.GetOutput(), "ERROR: Invalid AI mode") {
		t.Errorf("expected invalid AI mode error, got %q", capIO.GetOutput())
	}
	capIO.Reset()

	// Direct : set on $$_ai_mode remains read-only
	e.RunTurn("try set")
	if !strings.Contains(capIO.GetOutput(), "read-only") {
		t.Errorf("expected read-only error for set $$_ai_mode, got %q", capIO.GetOutput())
	}
}
