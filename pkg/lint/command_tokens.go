package lint

import "strings"

// commandTokenParts splits a command header token at comma separators while
// preserving useful column spans. Optional command words are introduced by a
// comma (possibly attached to the previous token, e.g. "<object$item>,").
func commandTokenParts(tok Token) []Token {
	if !strings.Contains(tok.Value, ",") {
		return []Token{tok}
	}
	var parts []Token
	start := 0
	for i := 0; i <= len(tok.Value); i++ {
		if i < len(tok.Value) && tok.Value[i] != ',' {
			continue
		}
		if i > start {
			parts = append(parts, Token{
				Value:    tok.Value[start:i],
				StartCol: tok.StartCol + start,
				EndCol:   tok.StartCol + i,
			})
		}
		start = i + 1
	}
	return parts
}
