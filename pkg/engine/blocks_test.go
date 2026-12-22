package engine

import (
	"reflect"
	"strings"
	"testing"
)

func TestScriptBlocksBasicAndNested(t *testing.T) {
	e := NewTestEngine("")

	e.clearStack()
	if !e.interpretScriptLine(splitQuotedString(`+ (+ 1 1) (+ 7 4)`)) {
		t.Fatalf("balanced expression failed validation")
	}
	if got := e.stackPopNumber(); got != 13 {
		t.Fatalf("+ (+ 1 1) (+ 7 4) = %v, want 13", got)
	}

	e.clearStack()
	e.interpretScriptLine(splitQuotedString(`+ (+ 1 2) (+ 3 4)`))
	if got := e.stackPopNumber(); got != 10 {
		t.Fatalf("nested expression = %v, want 10", got)
	}

	// Multiple block results are spliced onto the parent stack.
	e.clearStack()
	e.interpretScriptLine(splitQuotedString(`+ (dup 5)`))
	if got := e.stackPopNumber(); got != 10 {
		t.Fatalf("multi-result block = %v, want 10", got)
	}

	// An empty own-stack block is a no-op.
	e.clearStack()
	e.stackPush("outer")
	e.interpretScriptLine(splitQuotedString(`()`))
	if len(e.Stack) != 1 || e.Stack[0] != "outer" {
		t.Fatalf("empty block stack = %#v, want [outer]", e.Stack)
	}
}

func TestScriptBlocksPreserveQuotedParensAndOuterStack(t *testing.T) {
	e := NewTestEngine("")

	e.clearStack()
	e.stackPush("outer")
	e.interpretScriptLine(splitQuotedString(`("a(b)")`))
	want := []string{"outer", `"a(b)"`}
	if !reflect.DeepEqual(e.Stack, want) {
		t.Fatalf("quoted string in block stack = %#v, want %#v", e.Stack, want)
	}

	// stack_clear inside an own-stack block must not clear the outer frame.
	e.clearStack()
	e.stackPush("outer")
	e.interpretScriptLine(splitQuotedString(`(5 stack_clear)`))
	want = []string{"outer", "5"}
	if !reflect.DeepEqual(e.Stack, want) {
		t.Fatalf("stack_clear inside block stack = %#v, want %#v", e.Stack, want)
	}
}

func TestScriptBlockValidationFailsBeforeSideEffects(t *testing.T) {
	e := NewTestEngine("")
	e.loadAndSetLanguage("en")
	mockIO := e.IO.(*TestMockIO)

	// Missing ')': validation must reject before "print" executes.
	e.clearStack()
	e.stackPush("keep")
	mockIO.Output = nil
	if e.interpretScriptLine(splitQuotedString(`print 1 (+ 2 3`)) {
		t.Fatalf("expected unmatched '(' to fail validation")
	}
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "Unmatched '('") {
		t.Fatalf("expected unmatched '(' error, got %q", out)
	}
	if len(e.Stack) != 1 || e.Stack[0] != "keep" {
		t.Fatalf("stack mutated on malformed line: %#v", e.Stack)
	}

	// Extra ')': unmatched closing delimiter.
	e.clearStack()
	mockIO.Output = nil
	if e.interpretScriptLine(splitQuotedString(`print 1 + 2)`)) {
		t.Fatalf("expected unmatched ')' to fail validation")
	}
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "Unmatched ')'") {
		t.Fatalf("expected unmatched ')' error, got %q", out)
	}
	if len(e.Stack) != 0 {
		t.Fatalf("stack mutated on malformed line: %#v", e.Stack)
	}
}

func TestScriptBlockReturnCleanup(t *testing.T) {
	e := NewTestEngine("")

	// return inside an open block unwinds the unfinished block frame.
	e.clearStack()
	e.stackPush("outer")
	e.flowSignal = flowNone
	e.interpretScriptLine(splitQuotedString(`(return 1 2)`))
	if e.flowSignal != flowReturn {
		t.Fatalf("flowSignal = %v, want flowReturn", e.flowSignal)
	}
	if !reflect.DeepEqual(e.Stack, []string{"outer"}) {
		t.Fatalf("stack after return in block = %#v, want [outer]", e.Stack)
	}
	e.flowSignal = flowNone

	// Nested open frames are unwound all the way back to the outer root.
	e.clearStack()
	e.stackPush("root")
	e.flowSignal = flowNone
	e.interpretScriptLine(splitQuotedString(`((return 7))`))
	if !reflect.DeepEqual(e.Stack, []string{"root"}) {
		t.Fatalf("stack after nested return = %#v, want [root]", e.Stack)
	}
	e.flowSignal = flowNone

	// A closed block before return keeps its result as the return value.
	e.clearStack()
	e.flowSignal = flowNone
	e.interpretScriptLine(splitQuotedString(`return (+ 1 1)`))
	if e.flowSignal != flowReturn {
		t.Fatalf("flowSignal = %v, want flowReturn", e.flowSignal)
	}
	if !reflect.DeepEqual(e.Stack, []string{"2"}) {
		t.Fatalf("stack after return of closed block = %#v, want [2]", e.Stack)
	}
	e.flowSignal = flowNone
}

func TestNormalizeScriptTokensSpans(t *testing.T) {
	toks := splitQuotedString(`(+ "a(b)" 2)`)
	norm := normalizeScriptTokens(toks)
	wantValues := []string{"(", "+", `"a(b)"`, "2", ")"}
	gotValues := make([]string, len(norm))
	for i, tok := range norm {
		gotValues[i] = tok.Value
	}
	if !reflect.DeepEqual(gotValues, wantValues) {
		t.Fatalf("normalized values = %#v, want %#v", gotValues, wantValues)
	}
	if norm[0].StartPosition != 1 || norm[0].EndPosition != 2 {
		t.Fatalf("'(' span = %d..%d, want 1..2", norm[0].StartPosition, norm[0].EndPosition)
	}
	if norm[1].StartPosition != 2 || norm[1].EndPosition != 3 {
		t.Fatalf("'+' span = %d..%d, want 2..3", norm[1].StartPosition, norm[1].EndPosition)
	}
}

func TestQuotedStringsImmediatelyAfterOpenParen(t *testing.T) {
	cases := []struct {
		line string
		want string
	}{
		{`: print ("hello world")`, "hello world"},
		{`: print ("a ' b")`, "a ' b"},
		{`: print ("a ) b")`, "a ) b"},
		{`: print (str_concat "hello world" "!")`, "hello world!"},
	}
	for _, tc := range cases {
		e, mockIO := setupTempGame(t, map[string]string{
			"rooms/_main.if": tc.line + "\n",
		})
		e.initNewGame()
		got := strings.Join(mockIO.Output, "")
		if got != tc.want {
			t.Errorf("%s => %q, want %q", tc.line, got, tc.want)
		}
	}
}
