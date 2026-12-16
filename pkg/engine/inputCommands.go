package engine

import ()

// registerInputCommand registers an input command handler
func (e *Engine) registerInputCommand(name string, handler InputCommandHandler) {
	registerFunction(e.InputCommands, name, handler)
}

func (e *Engine) RegisterInputCommands() {
	e.RegisterDevCommands()
}
