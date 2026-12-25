package engine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var backslashOnlyRegex = regexp.MustCompile(`^(?:\\n)+$`)

func leadingWhitespaceCount(s string) int {
	count := 0
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			count++
		} else {
			break
		}
	}
	return count
}

// Get words from user input
func tokenizeInput(line string) []string {
	words := strings.Fields(line)
	return words
}

type LoopType int

const (
	LoopTypeConditional LoopType = iota
	LoopTypeIterator
)

type loopInfo struct {
	lineIndex   int
	indentation int
	loopType    LoopType
}

// ifState tracks the state of an if/else chain at a specific indentation level
type ifState struct {
	indentation int
	executed    bool // true if any branch in this if/else chain has executed
}

func (e *Engine) interpret(data string) {
	e.interpretDepth++
	defer func() {
		e.interpretDepth--
		if e.interpretDepth == 0 {
			e.flushPreBlock()
		}
	}()

	lines := strings.Split(data, "\n")
	// Dedent-or-EOF: loop advance is triggered by encountering a
	// line at <= loop indentation, so a loop at the very end of a
	// section would otherwise run a single iteration. This
	// virtual dedented comment line makes EOF count as dedent:
	// it is a no-op when reached as a normal line and re-triggers
	// loop-end handling on every iteration jump-back.
	lines = append(lines, "' __if_eof_sentinel")
	currentIndentation := leadingWhitespaceCount(lines[0])
	extendIndentation := false

	loopStack := []loopInfo{}
	ifStack := []ifState{} // Stack to track nested if/else chains

	startLine := e.getParseFileLine()

	unwindLoops := func() {
		for len(loopStack) > 0 {
			top := loopStack[len(loopStack)-1]
			loopStack = loopStack[:len(loopStack)-1]
			if top.loopType == LoopTypeIterator && len(e.LoopStateStack) > 0 {
				e.LoopStateStack = e.LoopStateStack[:len(e.LoopStateStack)-1]
			}
		}
	}

	handleFlow := func(curIdx int, skip int) (nextIdx int, doContinue bool, doReturn bool) {
		switch e.flowSignal {
		case flowReturn, flowYield:
			unwindLoops()
			return curIdx, false, true
		case flowBreak:
			if len(loopStack) == 0 {
				return curIdx, false, true
			}
			top := loopStack[len(loopStack)-1]
			loopStack = loopStack[:len(loopStack)-1]
			if top.loopType == LoopTypeIterator && len(e.LoopStateStack) > 0 {
				e.LoopStateStack = e.LoopStateStack[:len(e.LoopStateStack)-1]
			}
			e.flowSignal = flowNone
			for len(ifStack) > 0 && ifStack[len(ifStack)-1].indentation > top.indentation {
				ifStack = ifStack[:len(ifStack)-1]
			}
			extendIndentation = false
			currentIndentation = top.indentation
			j := curIdx + 1 + skip
			for j < len(lines) {
				if strings.TrimSpace(lines[j]) != "" && leadingWhitespaceCount(lines[j]) <= top.indentation {
					break
				}
				j++
			}
			return j - 1, true, false
		case flowContinue:
			if len(loopStack) == 0 {
				return curIdx, false, true
			}
			top := loopStack[len(loopStack)-1]
			e.flowSignal = flowNone
			for len(ifStack) > 0 && ifStack[len(ifStack)-1].indentation > top.indentation {
				ifStack = ifStack[:len(ifStack)-1]
			}
			if top.loopType == LoopTypeConditional {
				loopStack = loopStack[:len(loopStack)-1]
				extendIndentation = false
				currentIndentation = top.indentation
				return top.lineIndex - 1, true, false
			}
			if len(e.LoopStateStack) > 0 {
				state := &e.LoopStateStack[len(e.LoopStateStack)-1]
				state.Index++
				if state.Index < len(state.Values) {
					extendIndentation = true
					return top.lineIndex, true, false
				}
				e.LoopStateStack = e.LoopStateStack[:len(e.LoopStateStack)-1]
			}
			loopStack = loopStack[:len(loopStack)-1]
			extendIndentation = false
			currentIndentation = top.indentation
			j := curIdx + 1 + skip
			for j < len(lines) {
				if strings.TrimSpace(lines[j]) != "" && leadingWhitespaceCount(lines[j]) <= top.indentation {
					break
				}
				j++
			}
			return j - 1, true, false
		}
		return curIdx, false, false
	}

	for i := 0; i < len(lines); i++ {
		// Update context line
		e.setParseFileLine(startLine + i)

		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue
		}

		lineIndent := leadingWhitespaceCount(line)

		// Pop if states that are no longer in scope (current line is BEFORE their indentation)
		// Use < not <= so that ~ (else) at same level as ? (if) can still access the if state
		for len(ifStack) > 0 && lineIndent < ifStack[len(ifStack)-1].indentation {
			ifStack = ifStack[:len(ifStack)-1]
		}

		// Check if we are inside a loop and if the loop block has ended
		if len(loopStack) > 0 {
			top := loopStack[len(loopStack)-1]
			// If current line is less or equal indented than the loop statement, the loop block is over
			if lineIndent <= top.indentation {
				// Loop finished
				if top.loopType == LoopTypeConditional {
					// Conditional loop: always jump back to check condition again
					i = top.lineIndex - 1
					loopStack = loopStack[:len(loopStack)-1] // Pop
				} else {
					// Iterator loop
					// Check if we have more items to iterate
					if len(e.LoopStateStack) > 0 {
						// Peek current loop state
						state := &e.LoopStateStack[len(e.LoopStateStack)-1]
						state.Index++
						if state.Index < len(state.Values) {
							// Continue iteration
							// Jump back to loop start line (definition line)
							// Next loop iter will process line i (which is top.lineIndex)
							i = top.lineIndex

							// But we need to ensure we don't re-enter the loop initialization block in interpretLine.
							// interpretLine handles this by checking if it should extendIndentation.
							// But more importantly, interpretLine parses the line again.
							// If interpretLine parses the loop definition again, it will push a NEW loop state!
							// We need to prevent this.

							// Solution: interpretLine should NOT be called for the loop definition line when iterating?
							// But the loop definition line might have side effects?
							// Actually, for iterator loops, the side effects (pushing values) are used to INIT the loop.
							// We DON'T want to re-push values.
							// So we should jump to top.lineIndex + 1?
							// Wait, the body starts at top.lineIndex + 1 (or wherever indentation starts).
							// The `interpret` loop increments `i` at the end.
							// If we set `i = top.lineIndex`, next `interpret` iter processes `lines[top.lineIndex]`.
							// We want to skip `lines[top.lineIndex]`.
							// So we should set `i = top.lineIndex`.
							// Wait?
							// If I set `i = top.lineIndex`, `interpret` loop does `line := lines[i]`.
							// It processes the loop def line again.

							// I want to process the FIRST line of the body.
							// The first line of the body is ... unknown? It's the line after loop def that has correct indentation.
							// But in the `interpret` loop, we just need to set `i` such that the next iteration processes the body.

							// If I set `i = top.lineIndex`. The loop finishes `continue`. `i` increments?
							// No, `continue` jumps to `i++`.
							// So next iter `i` becomes `top.lineIndex + 1`.
							// This effectively skips the loop definition line (`top.lineIndex`).
							// So `interpretLine` won't be called for the loop definition.
							// So no new loop state is pushed.
							// Correct!

							i = top.lineIndex
						} else {
							// Finished iteration
							e.LoopStateStack = e.LoopStateStack[:len(e.LoopStateStack)-1]
							loopStack = loopStack[:len(loopStack)-1]
							i--
						}
					} else {
						// Error state
						loopStack = loopStack[:len(loopStack)-1]
					}
				}
				continue
			}
		}

		if extendIndentation {
			currentIndentation = 2147483647
		}
		if lineIndent <= currentIndentation {
			// Get current if state for this level (if any)
			var lastIfExecuted bool
			var lastIfIndentation int = -1
			if len(ifStack) > 0 {
				top := ifStack[len(ifStack)-1]
				if top.indentation == lineIndent {
					lastIfExecuted = top.executed
					lastIfIndentation = top.indentation
				}
			}

			// Preformatted (|) line: print the content after the '|'
			// marker verbatim ('$' variables still resolve per token;
			// ".." glue and "\n" escapes do not apply). Reaching this
			// gate means any enclosing '?' branch is executing, so a
			// '|' line inside a false branch is skipped like any other
			// line; its content lives on the same line, at the
			// marker's structural indentation.
			if content, isRaw := rawLineContent(line); isRaw {
				e.printRawLine(content)
				if lineIndent <= currentIndentation {
					currentIndentation = lineIndent
				}
				continue
			}

			// Check for line continuation: if next line starts with .., continue this line
			mergedLine := line
			linesToSkip := 0
			if i+1 < len(lines) {
				trimmedNext := strings.TrimSpace(lines[i+1])
				if strings.HasPrefix(trimmedNext, "..") {
					// Merge the lines - remove leading .. from next
					trimmedCurrent := strings.TrimSpace(line)
					nextWithoutDots := strings.TrimPrefix(trimmedNext, "..")
					mergedLine = strings.TrimRight(trimmedCurrent, " ") + " " + strings.TrimLeft(nextWithoutDots, " ")
					// Preserve the indentation of the current line
					indent := line[:lineIndent]
					mergedLine = indent + mergedLine
					linesToSkip = 1
				}
			}

			trimmedLine := strings.TrimSpace(line)

			// Check for choice block or typed input line: line starts with >
			if strings.HasPrefix(trimmedLine, ">") {
				if spec, promptText, isTyped := parseTypedInputHeader(line); isTyped {
					e.handleTypedInputLine(lines, startLine, i, lineIndent, loopStack, spec, promptText)
				} else {
					i = e.handleChoiceBlock(lines, startLine, i, lineIndent, loopStack)
				}
				if e.flowSignal != flowNone {
					nextIdx, doCont, doRet := handleFlow(i, 0)
					if doRet {
						return
					}
					if doCont {
						i = nextIdx
						continue
					}
				}
				continue
			}

			var ifExecuted bool
			var isIf bool
			var isLoop bool
			var loopType LoopType
			extendIndentation, ifExecuted, isIf, isLoop, loopType = e.interpretLine(mergedLine, lineIndent, lastIfIndentation, lastIfExecuted)

			if e.flowSignal != flowNone {
				if e.flowSignal == flowYield {
					relFile, curLine, endLine, baseOffset := e.resolveSourceSpan(lines, startLine, i+linesToSkip)
					var extra []resumeRange
					var outerLoops []waitLoopState
					if len(loopStack) > 0 {
						outerLoops = e.buildWaitLoops(lines, relFile, baseOffset, loopStack, endLine)
						afterEnd := endLine
						inner := outerLoops[len(outerLoops)-1]
						if inner.End < afterEnd {
							afterEnd = inner.End
						}
						if curLine+1 <= afterEnd {
							extra = append(extra, resumeRange{File: relFile, Start: curLine + 1, End: afterEnd, Indent: lineIndent})
						}
					} else if curLine+1 <= endLine {
						extra = append(extra, resumeRange{File: relFile, Start: curLine + 1, End: endLine, Indent: lineIndent})
					}
					e.attachOuterContinuations(extra, outerLoops)
				}
				nextIdx, doCont, doRet := handleFlow(i, linesToSkip)
				if doRet {
					return
				}
				if doCont {
					i = nextIdx
					continue
				}
			}

			// Skip merged lines
			i += linesToSkip

			if isLoop && extendIndentation {
				loopStack = append(loopStack, loopInfo{lineIndex: i, indentation: lineIndent, loopType: loopType})
			}

			if isIf {
				// A '~' continues the current chain at this level (OR-accumulate).
				// A '?' starts a NEW chain: reset the executed flag instead of
				// inheriting it from an earlier unrelated '?' at the same indent.
				isElseBranch := strings.HasPrefix(strings.TrimSpace(mergedLine), "~")
				if len(ifStack) > 0 && ifStack[len(ifStack)-1].indentation == lineIndent {
					if isElseBranch {
						ifStack[len(ifStack)-1].executed = ifStack[len(ifStack)-1].executed || ifExecuted
					} else {
						ifStack[len(ifStack)-1].executed = ifExecuted
					}
				} else {
					// Push new if state
					ifStack = append(ifStack, ifState{indentation: lineIndent, executed: ifExecuted})
				}
			}
		}
		if lineIndent <= currentIndentation {
			currentIndentation = lineIndent
		}
	}
}

func (e *Engine) interpretLine(line string, lineIndent int, lastIfIndent int, lastIfExecuted bool) (extendIndentation bool, ifExecuted bool, isIf bool, isLoop bool, loopType LoopType) {
	extendIndentation = false
	ifExecuted = false
	isIf = false
	isLoop = false
	loopType = LoopTypeConditional
	tokens := splitQuotedString(line)
	if len(tokens) == 0 {
		return extendIndentation, ifExecuted, isIf, isLoop, loopType
	}
	// Check first token value
	tokenVal := tokens[0].Value
	if len(tokenVal) == 0 {
		return extendIndentation, ifExecuted, isIf, isLoop, loopType
	}

	switch tokenVal[0] {
	case ';':
		stoks := splitScriptString(line)
		if len(stoks) > 1 {
			e.interpretScriptLine(stoks[1:])
		}
	case ':':
		e.clearStack()
		stoks := splitScriptString(line)
		if len(stoks) > 1 {
			e.interpretScriptLine(stoks[1:])
		}
	case '?':
		isIf = true
		e.clearStack()
		stoks := splitScriptString(line)
		if len(stoks) > 1 && e.interpretScriptLine(stoks[1:]) {
			returnValue := e.stackPopBoolean()
			if returnValue {
				extendIndentation = true
				ifExecuted = true
			}
		}
	case '%':
		isLoop = true

		if tokenVal == "%" {
			// Conditional Loop
			loopType = LoopTypeConditional
			e.clearStack()
			stoks := splitScriptString(line)
			if len(stoks) > 1 && e.interpretScriptLine(stoks[1:]) {
				returnValue := e.stackPopBoolean()
				if returnValue {
					extendIndentation = true
				}
			}
		} else if len(tokenVal) > 1 {
			// Iterator Loop: %varName
			loopType = LoopTypeIterator
			varName := tokenVal[1:] // Remove %

			// Execute rest of line to get values
			e.clearStack()
			stoks := splitScriptString(line)
			if len(stoks) > 1 {
				_ = e.interpretScriptLine(stoks[1:])
			}

			// Pop ALL values from stack into slice
			values := []string{}

			for len(e.Stack) > 0 {
				val := e.stackPopRaw()
				values = append(values, val) // Append logic
			}

			// Only enter loop if we have values
			if len(values) > 0 {
				extendIndentation = true
				// Push Loop State
				state := LoopState{
					VariableName: varName,
					Values:       values,
					Index:        0,
				}
				e.LoopStateStack = append(e.LoopStateStack, state)
			}
		}
	case '~':
		// Else/elseif statement - must be at exactly the same indentation as the last if
		if lastIfIndent == -1 || lineIndent != lastIfIndent {
			e.i18nError(ErrorElseWithoutIf)
			return extendIndentation, ifExecuted, isIf, isLoop, loopType
		}
		// Mark as part of the if chain to continue tracking
		isIf = true

		// Only evaluate if no previous condition in the chain has executed
		if !lastIfExecuted {
			// Check if this is a conditional elseif (has words after ~) or final else (bare ~)
			if len(tokens) > 1 {
				// Elseif with condition - evaluate the condition
				e.clearStack()
				stoks := splitScriptString(line)
				if len(stoks) > 1 && e.interpretScriptLine(stoks[1:]) {
					returnValue := e.stackPopBoolean()
					if returnValue {
						extendIndentation = true
						ifExecuted = true
					}
				}
			} else {
				// Bare ~ - always execute (final else)
				extendIndentation = true
				ifExecuted = true
			}
		}
	case '#':
	case '!':
	case '@':
	case '^':
	case '&':
		// Temporary variable: & name value or &variable reference
		if tokenVal == "&" {
			if len(tokens) >= 3 {
				// Definition: & name value
				e.handleTempVariableDefinition(tokens)
			} else {
				// Just "&" or "& name" - treat as text
				e.printFormattedText(line)
			}
		} else {
			// Variable reference at start of line: &var ...
			// Treat as text
			e.printFormattedText(line)
		}
	case '$':
		// Check if it is a definition ($ name value / $* name value) or a print statement ($variable)
		if tokenVal == "$*" {
			// Shared variable declaration: defaults are loaded statically by
			// abstraction parsing and must never overwrite live state on re-render.
			if len(tokens) < 3 {
				e.printFormattedText(line)
			}
		} else if tokenVal == "$" {
			if len(tokens) >= 3 {
				// Definition: $ name value
				e.handleVariableDefinition(tokens)
			} else {
				// Just "$" or "$ name" - treat as text
				e.printFormattedText(line)
			}
		} else {
			// Variable reference at start of line: $var ...
			// Treat as text
			e.printFormattedText(line)
		}
	default:
		e.printFormattedText(line)
	}
	return extendIndentation, ifExecuted, isIf, isLoop, loopType
}

func (e *Engine) printFormattedText(line string) {
	e.printFormattedLine(line, true)
}

func (e *Engine) printFormattedMessage(line string) {
	e.printFormattedLine(line, false)
}

func (e *Engine) printFormattedLine(line string, stopOnComment bool) {
	line = strings.Trim(line, "\t\n\r ")

	if line != "" && FilterProtocol(line) == "" {
		e.printlnOut(e.resolveProtocolTokens(line))
		return
	}

	var tokens []Token
	if stopOnComment {
		tokens = splitString(line)
	} else {
		tokens = splitStringNoComment(line)
	}

	// Check for trailing ".." to suppress newline
	suppressNewline := false
	if len(tokens) > 0 && tokens[len(tokens)-1].Value == ".." {
		suppressNewline = true
		tokens = tokens[:len(tokens)-1]
	}

	for i, token := range tokens {
		// Skip ".." used for whitespace suppression
		if token.Value == ".." {
			continue
		}

		linebreaksOnly := backslashOnlyRegex.MatchString(token.Value)
		if linebreaksOnly {
			linebreaks := len(token.Value) / 2
			for j := 0; j < linebreaks; j++ {
				e.printlnOut()
			}
			continue
		}

		resolved := e.resolveTextToken(token.Value)
		if resolved != token.Value && isString(resolved) {
			if unquoted, err := strconv.Unquote(resolved); err == nil {
				resolved = unquoted
			}
		}
		e.printOut(resolved)

		// Determine if a space should be printed
		// Print space if it's not the last word AND the next word is not ".."
		// AND tokens are not directly adjacent with a <# ... #> protocol tag.
		isProtoTok := func(v string) bool {
			return strings.HasPrefix(v, ProtocolStart) && strings.HasSuffix(v, ProtocolEnd)
		}
		isAdjacentProto := (isProtoTok(token.Value) || (i < len(tokens)-1 && isProtoTok(tokens[i+1].Value))) &&
			i < len(tokens)-1 && token.EndPosition == tokens[i+1].StartPosition
		if i < len(tokens)-1 && tokens[i+1].Value != ".." && !isAdjacentProto {
			e.printOut(" ")
		}
	}

	if !suppressNewline {
		e.printlnOut()
	} else {
		e.printOut(" ")
	}
}

func parseMessageHookRef(val string) (parsedWordTarget, bool) {
	trimmed := strings.TrimSpace(val)
	return parseWordRefTarget(trimmed)
}

func (e *Engine) hasConfigMessage(key string) bool {
	val, ok := e.GetConfigOk(key)
	return ok && strings.TrimSpace(val) != ""
}

func (e *Engine) runConfigMessage(key string) bool {
	e.logRecordConfigMessage(key)
	val, ok := e.GetConfigOk(key)
	if !ok || strings.TrimSpace(val) == "" {
		return false
	}
	if pt, isHook := parseMessageHookRef(val); isHook {
		if res, found := e.resolveParsedWordTarget(pt); found {
			e.executeResolvedCustomWord(res)
		}
		return true
	}
	e.printFormattedMessage(val)
	return true
}

func (e *Engine) executeCallback(name string) {
	e.loadCallbacks()
	low := strings.ToLower(name)
	e.mu.RLock()
	entry, found := e.callbacksCache[low]
	e.mu.RUnlock()
	if !found {
		return
	}
	e.pushParseFile(entry.path, entry.line+1)
	e.interpret(entry.section)
	e.flowSignal = flowNone
	e.popParseFile()
}

func (e *Engine) pushParseFile(file string, line int) {
	e.ParseFileStack = append(e.ParseFileStack, ParseFileStackItem{File: e.CurrentParseFile, Line: e.CurrentLine})
	e.CurrentParseFile = file
	e.CurrentLine = line
}

func (e *Engine) popParseFile() {
	if len(e.ParseFileStack) > 0 {
		last := e.ParseFileStack[len(e.ParseFileStack)-1]
		e.ParseFileStack = e.ParseFileStack[:len(e.ParseFileStack)-1]
		e.CurrentParseFile = last.File
		e.CurrentLine = last.Line
	} else {
		e.CurrentParseFile = ""
		e.CurrentLine = 0
	}
}

func (e *Engine) getParseFileLine() int {
	return e.CurrentLine
}

func (e *Engine) setParseFileLine(line int) {
	e.CurrentLine = line
}

func (e *Engine) getParseFileContext() string {
	if e.CurrentParseFile == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", e.CurrentParseFile, e.CurrentLine)
}

func (e *Engine) handleVariableDefinition(tokens []Token) {
	if len(tokens) < 3 {
		return
	}
	// Definition: $ name value
	key := tokens[1].Value
	value := tokens[2].Value

	// _name is display-name metadata authored in room/object definitions,
	// not runtime state; never persist it into the save file.
	if strings.EqualFold(key, "_name") {
		return
	}

	// Resolve the value if it is a variable reference, matching compiled
	// VarDefNode execution (which resolves the pushed value before set).
	value = e.resolveValue(value)

	// Resolve the variable path based on usage (bubble-up) logic
	// We prepend $ to ensure it's treated as a variable reference for resolution
	resolvedKey := e.resolveVariablePath("$" + key)

	// Shared variables ($* or $ inside a @* object) are static defaults read
	// from the definition; never overwrite live world state on room/object render.
	if e.isSharedStateKey(resolvedKey) {
		return
	}

	// Persist changes
	e.writeKeyValue(e.getCurrentFilePath(), resolvedKey, value)
}

func (e *Engine) handleTempVariableDefinition(tokens []Token) {
	if len(tokens) < 3 {
		return
	}
	// Definition: & name value
	key := tokens[1].Value
	value := tokens[2].Value

	// Resolve value if it's a variable reference
	value = e.resolveValue(value)

	// Store in memory only, no file persistence
	e.TempVariables[key] = value
}

type choiceOption struct {
	header      string
	key         string
	value       string
	autoNum     bool
	fullText    string
	description string
	condTokens  []Token
	bodyLines   []string
	bodyStart   int
}

func (e *Engine) handleChoiceBlock(lines []string, startLine int, startIndex int, choiceIndent int, loopStack []loopInfo) int {
	promptText, options, endIndex := e.parseChoiceBlockLines(lines, startIndex, choiceIndent)
	if endIndex == startIndex {
		if promptText != "" {
			e.printFormattedText(promptText)
		}
		return startIndex
	}
	if len(options) == 0 {
		return endIndex
	}

	relFile, waitLine, waitEnd, baseOffset := e.resolveSourceSpan(lines, startLine, startIndex)
	ws := &waitState{
		Kind:     "choice",
		File:     relFile,
		Line:     waitLine,
		End:      waitEnd,
		Indent:   choiceIndent,
		Object:   e.CurrentObjectName,
		TempVars: e.snapshotTempVars(),
	}
	if len(loopStack) > 0 {
		ws.Loops = e.buildWaitLoops(lines, relFile, baseOffset, loopStack, waitEnd)
	}

	e.saveWaitState(ws)
	e.presentChoiceOptions(promptText, options)
	e.flowSignal = flowYield

	return endIndex
}

// printRawLine prints the verbatim content of a preformatted (|) line.
// Unlike normal text lines, leading whitespace in the content is
// preserved and ".." glue / \n escapes are not processed; $variables
// still resolve per token.
func (e *Engine) printRawLine(line string) {
	var b strings.Builder
	i := 0
	for i < len(line) {
		j := i
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		b.WriteString(line[i:j])
		i = j
		if i >= len(line) {
			break
		}
		j = i
		for j < len(line) && line[j] != ' ' && line[j] != '\t' {
			j++
		}
		tok := line[i:j]
		resolved := e.resolveValue(tok)
		if resolved != tok && isString(resolved) {
			if unquoted, err := strconv.Unquote(resolved); err == nil {
				resolved = unquoted
			}
		}
		b.WriteString(resolved)
		i = j
	}
	e.rawLineOut(b.String())
}
