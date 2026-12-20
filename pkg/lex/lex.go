// Package lex contains the shared line tokenizer for .if sources.
package lex

// Options controls how a line is split into tokens.
type Options struct {
	// StopAtComment treats a standalone apostrophe token (') as the start of a
	// trailing comment and stops scanning; the apostrophe token itself is not
	// emitted. Apostrophes inside quoted strings or attached to words (captain's)
	// are ordinary token text.
	StopAtComment bool

	// SplitParens emits '(' and ')' as standalone delimiter tokens. Quoted
	// strings and <#...#> protocol spans are never split, even when directly
	// adjacent to parentheses (for example `("a(b)")`).
	SplitParens bool
}

// Span is a half-open byte range [Start, End) within a line.
type Span struct {
	Start int
	End   int
}

// Scan splits s into token spans. Quoted strings (with backslash escapes),
// <#...#> protocol spans, and (optionally) parentheses are kept intact or
// emitted as standalone tokens according to opts. Offsets are byte positions.
func Scan(s string, opts Options) []Span {
	spans := make([]Span, 0, 8)
	i := 0
	n := len(s)
	for i < n {
		for i < n && isSpace(s[i]) {
			i++
		}
		if i >= n {
			break
		}
		start := i

		// Protocol tag <# ... #>. It is recognized at token start and also
		// terminates an in-progress plain token so inline tags split cleanly
		// in prose (e.g. Hello<#red#>world).
		if i+1 < n && s[i] == '<' && s[i+1] == '#' {
			rest := s[i+2:]
			j := indexProtocolEnd(rest)
			if j < 0 {
				spans = append(spans, Span{Start: start, End: n})
				break
			}
			i = i + 2 + j + 2
			spans = append(spans, Span{Start: start, End: i})
			continue
		}

		// Quoted string token. Escaped quotes/backslashes are skipped. An
		// unclosed quote consumes the remainder of the line as one token.
		if s[i] == '"' {
			i++
			for i < n {
				if s[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if s[i] == '"' {
					i++
					break
				}
				i++
			}
			spans = append(spans, Span{Start: start, End: i})
			continue
		}

		// Parentheses are standalone script-expression delimiters when enabled.
		if opts.SplitParens && (s[i] == '(' || s[i] == ')') {
			i++
			spans = append(spans, Span{Start: start, End: i})
			continue
		}

		// Plain token: consume until whitespace, a protocol tag boundary, or
		// (in SplitParens mode) a parenthesis delimiter.
		for i < n {
			c := s[i]
			if isSpace(c) {
				break
			}
			if c == '<' && i+1 < n && s[i+1] == '#' {
				break
			}
			if opts.SplitParens && (c == '(' || c == ')') {
				break
			}
			i++
		}
		val := s[start:i]
		if opts.StopAtComment && val == "'" {
			break
		}
		spans = append(spans, Span{Start: start, End: i})
	}
	return spans
}

// Split returns token strings from s. Comment stopping follows opts.
func Split(s string, opts Options) []string {
	spans := Scan(s, opts)
	out := make([]string, 0, len(spans))
	for _, sp := range spans {
		out = append(out, s[sp.Start:sp.End])
	}
	return out
}

// ParenError describes an unmatched script parenthesis token.
type ParenError struct {
	Index int    // index in the token slice
	Token string // "(" or ")"
}

// ValidateParens checks that '(' and ')' tokens are balanced. It scans in
// source order. For an unmatched closing paren the Index points at that ')';
// for leftover opening parens it points at the first unmatched '('.
func ValidateParens(tokens []string) *ParenError {
	depth := 0
	openStack := make([]int, 0, 4)
	for i, tok := range tokens {
		switch tok {
		case "(":
			openStack = append(openStack, i)
			depth++
		case ")":
			if depth == 0 {
				return &ParenError{Index: i, Token: ")"}
			}
			depth--
			openStack = openStack[:len(openStack)-1]
		}
	}
	if depth > 0 {
		idx := openStack[0]
		return &ParenError{Index: idx, Token: "("}
	}
	return nil
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f'
}

// indexProtocolEnd returns the byte offset of "#>" in s, or -1.
// Kept local so the scanner has no dependency on IR helpers.
func indexProtocolEnd(s string) int {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '#' && s[i+1] == '>' {
			return i
		}
	}
	return -1
}
