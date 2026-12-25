//go:build dev

package engine

import (
	"path/filepath"
	"sort"
	"strings"
)

const DevMode = true

func (e *Engine) IsDebug() bool {
	return e != nil && e.Debug
}

func (e *Engine) RegisterDevCommands() {
	e.registerInputCommand("_save", func(e *Engine, inputWords []string, inputTokens []Token) bool {
		if !e.IsDebug() {
			return false
		}
		if len(inputWords) > 1 {
			e.stackPush(inputWords[1])
		}
		if handler, ok := e.Words["save"]; ok {
			handler(e)
		}
		return true
	})

	e.registerInputCommand("_load", func(e *Engine, inputWords []string, inputTokens []Token) bool {
		if !e.IsDebug() {
			return false
		}
		if len(inputWords) > 1 {
			e.stackPush(inputWords[1])
		}
		if handler, ok := e.Words["load"]; ok {
			handler(e)
		} else {
			e.i18nError(ErrorMissingArgument)
		}
		return true
	})

	e.registerInputCommand("_reset", func(e *Engine, inputWords []string, inputTokens []Token) bool {
		if !e.IsDebug() {
			return false
		}
		if handler, ok := e.Words["reset"]; ok {
			handler(e)
		}
		return true
	})

	e.registerInputCommand("_inventory", func(e *Engine, inputWords []string, inputTokens []Token) bool {
		if !e.IsDebug() {
			return false
		}
		if handler, ok := e.Words["player_inventory_print"]; ok {
			handler(e)
		}
		return true
	})

	e.registerInputCommand("_stack", func(e *Engine, inputWords []string, inputTokens []Token) bool {
		if !e.IsDebug() {
			return false
		}
		if handler, ok := e.Words["stack"]; ok {
			handler(e)
		} else {
			e.i18n(Stack, e.Stack)
		}
		return true
	})

	e.registerInputCommand("_log", func(e *Engine, inputWords []string, inputTokens []Token) bool {
		if !e.IsDebug() {
			return false
		}
		e.execLogCommand(inputWords[1:])
		return true
	})

	e.registerInputCommand("_note", func(e *Engine, inputWords []string, inputTokens []Token) bool {
		if !e.IsDebug() {
			return false
		}
		e.execNoteCommand(strings.Join(inputWords[1:], " "))
		return true
	})
}

func (e *Engine) execLogCommand(args []string) {
	e.logSkipCurrentTurn()
	e.logPauseOutput(true)
	defer e.logPauseOutput(false)

	if len(args) == 0 {
		mode, path := e.LogStatus()
		if mode == LogModeOff {
			e.printlnOut("Logging: off")
		} else {
			e.printfOut("Logging: %s -> %s\n", mode, path)
		}
		return
	}

	mode, err := ParseLogMode(args[0])
	if err != nil {
		e.printlnOut("Usage: _log [full|misses|inputs|off] [name]")
		return
	}
	if mode == LogModeOff {
		e.CloseLogger()
		e.printlnOut("Logging stopped.")
		return
	}

	name := ""
	if len(args) > 1 {
		name = strings.Join(args[1:], "_")
	}
	if err := e.SetLogConfig(LogConfig{Mode: mode, Name: name}); err != nil {
		e.printfOut("Error starting log: %v\n", err)
		return
	}
	_, path := e.LogStatus()
	e.printfOut("Logging (%s) -> %s\n", mode, path)
}

func (e *Engine) execNoteCommand(text string) {
	e.logSkipCurrentTurn()
	e.logPauseOutput(true)
	defer e.logPauseOutput(false)

	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		e.printlnOut("Usage: _note <text>")
		return
	}
	if err := e.LogNote(trimmed); err != nil {
		e.printlnOut("Logging is not active. Start logging with: _log [full|misses|inputs]")
		return
	}
	e.printlnOut("Note logged.")
}

func (e *Engine) dumpVariables(globalOnly bool) {
	vars := make(map[string]string)

	// 1. Saved state keys
	if stateVars, err := e.readKeyValueFile(e.getCurrentFilePath()); err == nil {
		for k, v := range stateVars {
			if globalOnly {
				if strings.HasPrefix(k, "$$") {
					vars[k] = v
				}
			} else {
				vars[k] = v
			}
		}
	}

	// 2. Temp variables
	if !globalOnly {
		for k, v := range e.TempVariables {
			vars["&"+k] = v
		}
	}

	// 3. Current room variables
	if !globalOnly && e.CurrentRoomName() != "" {
		if room, ok := e.loadRoomAbstraction(e.CurrentRoomName(), false); ok {
			for k, v := range room.Variables {
				keyName := "$" + k
				if _, exists := vars[keyName]; !exists {
					vars[keyName] = v
				}
			}
		}
	}

	// 4. Global definitions from variables.if
	varPath := filepath.Join(e.getGameFolderPath(), "variables.if")
	if data, err := e.ReadGameFile(varPath); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "'") {
				continue
			}
			tokens := splitQuotedString(line)
			if len(tokens) >= 3 && tokens[0].Value == "$" {
				keyName := tokens[1].Value
				prefix := "$"
				if globalOnly {
					prefix = "$$"
				}
				fullKey := prefix + keyName
				if _, exists := vars[fullKey]; !exists {
					vars[fullKey] = tokens[2].Value
				}
			}
		}
	}

	if len(vars) == 0 {
		return
	}

	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		e.printfOut("%s: %s\n", k, vars[k])
	}
}

func (e *Engine) handleDevInput(input string) bool {
	if !e.IsDebug() {
		return false
	}
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return false
	}

	// 1. Interactive stack inspection (_stack)
	if trimmed == "_stack" {
		if handler, ok := e.Words["stack"]; ok {
			handler(e)
		} else {
			e.i18n(Stack, e.Stack)
		}
		return true
	}

	// 1b. Session logging controls (_log, _note)
	if trimmed == "_log" || strings.HasPrefix(trimmed, "_log ") {
		rest := strings.TrimSpace(trimmed[len("_log"):])
		e.execLogCommand(strings.Fields(rest))
		return true
	}
	if trimmed == "_note" || strings.HasPrefix(trimmed, "_note ") {
		rest := strings.TrimSpace(trimmed[len("_note"):])
		e.execNoteCommand(rest)
		return true
	}

	// 2. Room teleportation (#room_name)
	if isRoom(trimmed) && len(trimmed) > 1 {
		if gotoHandler, ok := e.Words["goto"]; ok {
			e.stackPush(trimmed)
			gotoHandler(e)
			return true
		}
	}

	// 3. Variable scope dump ($ or $$)
	if trimmed == "$" || trimmed == "$$" {
		e.dumpVariables(trimmed == "$$")
		return true
	}

	// 4. Live variable mutation ($health 50, &counter 10)
	parts := strings.Fields(trimmed)
	if len(parts) == 0 {
		return false
	}

	var targetVar string
	var val string
	isAssignment := false

	if (parts[0] == "$" || parts[0] == "&") && len(parts) >= 3 {
		targetVar = parts[0] + parts[1]
		val = strings.TrimSpace(trimmed[len(parts[0]):])
		val = strings.TrimSpace(val[len(parts[1]):])
		val = strings.TrimPrefix(val, "=")
		val = strings.TrimSpace(val)
		isAssignment = true
	} else if len(parts) >= 2 && (isVariableReference(parts[0]) || isTempVariableReference(parts[0])) {
		targetVar = parts[0]
		val = strings.TrimSpace(trimmed[len(parts[0]):])
		val = strings.TrimPrefix(val, "=")
		val = strings.TrimSpace(val)
		isAssignment = true
	}

	if isAssignment {
		if isTempVariableReference(targetVar) {
			varName := strings.TrimPrefix(targetVar, "&")
			e.TempVariables[varName] = val
			e.printlnOut(val)
			return true
		}
		if isVariableReference(targetVar) {
			if strings.Contains(targetVar, "$_") {
				e.printfOut("ERROR: System variable [%s] is read-only.\n", targetVar)
				return true
			}
			resolvedKey, ok := e.ResolveVariableWritePath(targetVar)
			if !ok {
				e.i18nError(ErrorVariableDoesNotExist, targetVar)
				return true
			}
			e.writeKeyValue(e.getCurrentFilePath(), resolvedKey, val)
			e.printlnOut(val)
			return true
		}
	}

	// 5. Live variable inspection ($health, &counter)
	if len(parts) == 1 {
		if isVariableReference(trimmed) {
			val, _ := e.getVariable(trimmed)
			e.printlnOut(val)
			return true
		}
		if isTempVariableReference(trimmed) {
			varName := strings.TrimPrefix(trimmed, "&")
			val := ""
			if tval, ok := e.TempVariables[varName]; ok {
				val = tval
			}
			e.printlnOut(val)
			return true
		}
	}

	return false
}
