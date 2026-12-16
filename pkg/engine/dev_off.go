//go:build !dev

package engine

const DevMode = false

func (e *Engine) IsDebug() bool {
	return false
}

func (e *Engine) RegisterDevCommands() {
}

func (e *Engine) handleDevInput(input string) bool {
	return false
}
