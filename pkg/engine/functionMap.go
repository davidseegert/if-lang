package engine

// WordHandler is a function that handles a script word
type WordHandler func(e *Engine)

// InputCommandHandler is a function that handles an input command
// Returns true if the command was handled, false otherwise
type InputCommandHandler func(e *Engine, inputWords []string, inputTokens []Token) bool

// registerFunction is a generic function to register handlers in a map
func registerFunction[T any](functionMap map[string]T, name string, handler T) {
	functionMap[name] = handler
}
