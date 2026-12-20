package lex

import (
	"reflect"
	"testing"
)

func spanValues(s string, opts Options) []string {
	spans := Scan(s, opts)
	out := make([]string, len(spans))
	for i, sp := range spans {
		out[i] = s[sp.Start:sp.End]
	}
	return out
}

func TestSplitBasicWhitespace(t *testing.T) {
	got := Split("a b\tc", Options{})
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Split = %#v, want %#v", got, want)
	}
}

func TestScanSpanOffsets(t *testing.T) {
	s := `a "b c" d`
	spans := Scan(s, Options{})
	want := []Span{
		{Start: 0, End: 1},
		{Start: 2, End: 7},
		{Start: 8, End: 9},
	}
	if !reflect.DeepEqual(spans, want) {
		t.Fatalf("Scan spans = %#v, want %#v", spans, want)
	}
}

func TestSplitQuotedStrings(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"simple", `a "b c" d`, []string{"a", `"b c"`, "d"}},
		{"escaped quote", `"hello \" world" x`, []string{`"hello \" world"`, "x"}},
		{"escaped backslash before quote", `"a\\" b`, []string{`"a\\"`, "b"}},
		{"empty string", `a "" b`, []string{"a", `""`, "b"}},
		{"unclosed quote consumes rest", `a "b c`, []string{"a", `"b c`}},
		{"parens inside string preserved", `("a(b)")`, []string{`("a(b)")`}},
		{"quote with parens and spaces", `x "a (b) c" y`, []string{"x", `"a (b) c"`, "y"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Split(tt.in, Options{}); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Split(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSplitParens(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"attached open", `(+ 1 2)`, []string{"(", "+", "1", "2", ")"}},
		{"nested", `(()())`, []string{"(", "(", ")", "(", ")", ")"}},
		{"expression", `+ (+ 1 1) (+ 7 4)`, []string{"+", "(", "+", "1", "1", ")", "(", "+", "7", "4", ")"}},
		{"adjacent word parens", `a(b)c`, []string{"a", "(", "b", ")", "c"}},
		{"empty", `()`, []string{"(", ")"}},
		{"quoted adjacent to parens", `("a(b)")`, []string{"(", `"a(b)"`, ")"}},
		{"quoted adjacent after operator", `(+ "a(b)" 2)`, []string{"(", "+", `"a(b)"`, "2", ")"}},
		{"quoted string with spaces adjacent", `("a (b) c")`, []string{"(", `"a (b) c"`, ")"}},
		{"escaped quote in parens", `("a\"(b)")`, []string{"(", `"a\"(b)"`, ")"}},
		{"unclosed quote keeps parens", `("a(b)`, []string{"(", `"a(b)`}},
		{"tag parens preserved", `(<# a(b) #>)`, []string{"(", "<# a(b) #>", ")"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Split(tt.in, Options{SplitParens: true}); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Split(%q, SplitParens) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSplitParensDisabled(t *testing.T) {
	got := Split(`(+ 1 2) ("a(b)")`, Options{})
	want := []string{`(+`, "1", "2)", `("a(b)")`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Split = %#v, want %#v", got, want)
	}
}

func TestCommentHandling(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		stop   bool
		parens bool
		want   []string
	}{
		{"standalone comment stops", "a b ' c d", true, false, []string{"a", "b"}},
		{"standalone at start", "' comment", true, false, []string{}},
		{"attached apostrophe not comment", "a 'comment b", true, false, []string{"a", "'comment", "b"}},
		{"apostrophe in word", "captain's crew", true, false, []string{"captain's", "crew"}},
		{"quoted apostrophe", `say "a ' b" c`, true, false, []string{"say", `"a ' b"`, "c"}},
		{"quoted lone apostrophe", `say "'"`, true, false, []string{"say", `"'"`}},
		{"comments ignored when disabled", "a ' b", false, false, []string{"a", "'", "b"}},
		{"comment before parens", "a ' (+ 1 2)", true, true, []string{"a"}},
		{"parens before comment", "(+ 1 2) ' trailing", true, true, []string{"(", "+", "1", "2", ")"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Split(tt.in, Options{StopAtComment: tt.stop, SplitParens: tt.parens})
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Split(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestProtocolTagScanning(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"standalone tag", `<# red #>`, []string{"<# red #>"}},
		{"inline tag splits word", `Hello<#red#>world`, []string{"Hello", "<#red#>", "world"}},
		{"multiple inline tags", `a<# x #>b<# /x #>c`, []string{"a", "<# x #>", "b", "<# /x #>", "c"}},
		{"tag contains spaces", `a <# state $cash $day #> b`, []string{"a", "<# state $cash $day #>", "b"}},
		{"unclosed tag consumes rest", `a <# red b`, []string{"a", "<# red b"}},
		{"tag inside quoted string untouched", `"a<#red#>b" c`, []string{`"a<#red#>b"`, "c"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Split(tt.in, Options{}); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Split(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestUnicodeByteOffsets(t *testing.T) {
	s := `ä (+ 1)`
	spans := Scan(s, Options{SplitParens: true})
	got := make([]string, len(spans))
	for i, sp := range spans {
		got[i] = s[sp.Start:sp.End]
	}
	want := []string{"ä", "(", "+", "1", ")"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens = %#v, want %#v", got, want)
	}
	if spans[1].Start != len("ä ") {
		t.Fatalf("expected byte offset %d for '(', got %d", len("ä "), spans[1].Start)
	}
}

func TestValidateParens(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		bad  *ParenError
	}{
		{"empty", nil, nil},
		{"no parens", []string{"1", "+", "2"}, nil},
		{"empty pair", []string{"(", ")"}, nil},
		{"nested balanced", []string{"(", "(", ")", "(", ")", ")"}, nil},
		{"adjacent balanced", []string{"(", ")", "(", ")"}, nil},
		{"unmatched close", []string{"1", "+", "2", ")"}, &ParenError{Index: 3, Token: ")"}},
		{"close before open", []string{")", "("}, &ParenError{Index: 0, Token: ")"}},
		{"unmatched open", []string{"(", "1"}, &ParenError{Index: 0, Token: "("}},
		{"extra close nested", []string{"(", "(", ")", ")", ")"}, &ParenError{Index: 4, Token: ")"}},
		{"first unmatched open reported", []string{"(", "1", "(", "2", ")"}, &ParenError{Index: 0, Token: "("}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateParens(tt.in)
			if (got == nil) != (tt.bad == nil) || (got != nil && *got != *tt.bad) {
				t.Fatalf("ValidateParens(%#v) = %#v, want %#v", tt.in, got, tt.bad)
			}
		})
	}
}
