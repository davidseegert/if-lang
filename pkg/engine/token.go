package engine

// Token represents a parsed word with its position information in the source file
type Token struct {
	Value         string
	StartPosition int // 1-indexed column position where token starts
	EndPosition   int // 1-indexed column position where token ends
}

// NewToken creates a token from a string with positions
func NewToken(value string, start, end int) Token {
	return Token{Value: value, StartPosition: start, EndPosition: end}
}

// EmptyToken creates a token with empty value and zero positions
func EmptyToken() Token {
	return Token{Value: "", StartPosition: 0, EndPosition: 0}
}
