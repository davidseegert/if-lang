package ir

import (
	"fmt"
	"strings"
)

// MaxCommandOptionalWords bounds how many optional command words a single
// header may declare. Optional words expand into independent required/omitted
// pattern variants, so the limit keeps the variant count at most 256 (2^8).
const MaxCommandOptionalWords = 8

// AnonymousPlaceholderType reports whether tok is an anonymous command
// placeholder and returns its type. "_" is shorthand for the anonymous
// <text> remainder placeholder; the other command placeholder types are
// written as bare <object>, <word>, <number>, and <float>.
func AnonymousPlaceholderType(tok string) (string, bool) {
	low := strings.ToLower(tok)
	if low == "_" {
		return "text", true
	}
	switch low {
	case "<text>":
		return "text", true
	case "<word>":
		return "word", true
	case "<number>":
		return "number", true
	case "<float>":
		return "float", true
	case "<object>":
		return "object", true
	}
	return "", false
}

// SplitCommandPatternTokens splits the tokens following a '!' command marker
// into required and optional literal words. The first comma (even when
// attached to the preceding token, as in "<object$item>,") separates the
// required pattern from the optional trailing words, mirroring the object
// header syntax "@ name, optional adjectives".
func SplitCommandPatternTokens(tokens []string) (required, optional []string) {
	for i, raw := range tokens {
		comma := strings.Index(raw, ",")
		if comma < 0 {
			required = append(required, raw)
			continue
		}
		if head := raw[:comma]; head != "" {
			required = append(required, head)
		}
		if tail := raw[comma+1:]; tail != "" {
			optional = append(optional, tail)
		}
		for _, rest := range tokens[i+1:] {
			for _, part := range strings.Split(rest, ",") {
				if part != "" {
					optional = append(optional, part)
				}
			}
		}
		return required, optional
	}
	return required, optional
}

// ExpandCommandPatternTokens parses the tokens following a '!' command marker
// into every required/optional pattern variant. Optional words are individually
// optional, so "hang <object$item>, up" yields both "hang <object$item>" and
// "hang <object$item> up". Every token is lowercased.
func ExpandCommandPatternTokens(tokens []string) [][]string {
	required, optional := SplitCommandPatternTokens(tokens)
	if len(required) == 0 {
		return nil
	}
	if len(optional) > MaxCommandOptionalWords {
		optional = optional[:MaxCommandOptionalWords]
	}
	variants := [][]string{normalizeCommandTokens(required, 0)}
	for oi, word := range optional {
		word = normalizeCommandToken(word, len(required)+oi)
		if word == "" {
			continue
		}
		base := len(variants)
		for i := 0; i < base; i++ {
			next := make([]string, len(variants[i])+1)
			copy(next, variants[i])
			next[len(next)-1] = word
			variants = append(variants, next)
		}
	}
	return variants
}

// normalizeCommandTokens lowercases required command pattern tokens and maps
// anonymous placeholders to internal bound temporary placeholders. Each
// occurrence gets its own hidden variable name so multiple anonymous
// placeholders in one pattern do not overwrite each other.
func normalizeCommandTokens(tokens []string, offset int) []string {
	out := make([]string, len(tokens))
	for i, tok := range tokens {
		out[i] = normalizeCommandToken(tok, offset+i)
	}
	return out
}

func normalizeCommandToken(tok string, index int) string {
	if paramType, ok := AnonymousPlaceholderType(tok); ok {
		return fmt.Sprintf("<%s&__if_anon_%d>", paramType, index)
	}
	return strings.ToLower(tok)
}
