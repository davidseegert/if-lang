package engine

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
)

const (
	waitKeyKind           = "$_wait"
	waitKeyFile           = "$_wait_file"
	waitKeyLine           = "$_wait_line"
	waitKeyEnd            = "$_wait_end"
	waitKeyIndent         = "$_wait_indent"
	waitKeyObject         = "$_wait_object"
	waitKeyVar            = "$_wait_var"
	waitKeyMin            = "$_wait_min"
	waitKeyMax            = "$_wait_max"
	waitKeyResume         = "$_wait_resume"
	waitKeyLoopFile       = "$_wait_loop_file"
	waitKeyLoopLine       = "$_wait_loop_line"
	waitKeyLoopEnd        = "$_wait_loop_end"
	waitKeyLoopIndent     = "$_wait_loop_indent"
	waitKeyLoopType       = "$_wait_loop_type"
	waitKeyLoopVar        = "$_wait_loop_var"
	waitKeyLoopRem        = "$_wait_loop_rem"
	waitKeyLoopAfterStart = "$_wait_loop_after_start"
	waitKeyLoopAfterEnd   = "$_wait_loop_after_end"
	waitTempPrefix        = "$_temp_"
)

type resumeRange struct {
	File   string
	Start  int
	End    int
	Indent int
}

type waitLoopState struct {
	File       string
	Line       int
	End        int
	Indent     int
	Type       LoopType
	VarName    string
	Remaining  []string
	AfterStart int
	AfterEnd   int
}

type waitState struct {
	Kind     string // "choice", "text", "word", "number", "float", "password", "object"
	File     string // relative slash path inside data/, or "" for inline test interpret()
	Line     int    // 1-based line number of the '>' line
	End      int    // 1-based inclusive end line of the active section
	Indent   int    // indentation of the '>' line
	Object   string
	VarRef   string
	HasMin   bool
	MinStr   string
	HasMax   bool
	MaxStr   string
	Resume   []resumeRange
	Loop     *waitLoopState
	TempVars map[string]string
}

func formatResumeList(list []resumeRange) string {
	if len(list) == 0 {
		return ""
	}
	parts := make([]string, 0, len(list))
	for _, r := range list {
		parts = append(parts, r.File+"|"+strconv.Itoa(r.Start)+"|"+strconv.Itoa(r.End)+"|"+strconv.Itoa(r.Indent))
	}
	return strings.Join(parts, ";")
}

func parseResumeList(raw string) []resumeRange {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	entries := strings.Split(raw, ";")
	out := make([]resumeRange, 0, len(entries))
	for _, ent := range entries {
		parts := strings.Split(ent, "|")
		if len(parts) != 4 {
			continue
		}
		start, err1 := strconv.Atoi(parts[1])
		end, err2 := strconv.Atoi(parts[2])
		ind, err3 := strconv.Atoi(parts[3])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		out = append(out, resumeRange{File: parts[0], Start: start, End: end, Indent: ind})
	}
	return out
}

func (e *Engine) hasPendingWait() bool {
	val, ok := e.readKeyValue(e.getCurrentFilePath(), waitKeyKind)
	return ok && strings.TrimSpace(val) != ""
}

func (e *Engine) isPendingPassword() bool {
	val, ok := e.readKeyValue(e.getCurrentFilePath(), waitKeyKind)
	return ok && strings.TrimSpace(val) == "password"
}

func (e *Engine) clearPendingWait() {
	path := e.getCurrentFilePath()
	state, err := e.readKeyValueFile(path)
	if err == nil {
		for k := range state {
			if k == waitKeyKind || strings.HasPrefix(k, "$_wait_") || strings.HasPrefix(k, waitTempPrefix) {
				e.deleteKeyValue(path, k)
			}
		}
	} else {
		e.deleteKeyValue(path, waitKeyKind)
	}
}

func (e *Engine) saveWaitState(ws *waitState) {
	e.clearPendingWait()
	if ws == nil || ws.Kind == "" {
		return
	}
	path := e.getCurrentFilePath()
	e.writeKeyValue(path, waitKeyKind, ws.Kind)
	if ws.File != "" {
		e.writeKeyValue(path, waitKeyFile, ws.File)
	}
	if ws.Line > 0 {
		e.writeKeyValue(path, waitKeyLine, strconv.Itoa(ws.Line))
	}
	if ws.End > 0 {
		e.writeKeyValue(path, waitKeyEnd, strconv.Itoa(ws.End))
	}
	if ws.Indent > 0 {
		e.writeKeyValue(path, waitKeyIndent, strconv.Itoa(ws.Indent))
	}
	if ws.Object != "" {
		e.writeKeyValue(path, waitKeyObject, ws.Object)
	}
	if ws.VarRef != "" {
		e.writeKeyValue(path, waitKeyVar, ws.VarRef)
	}
	if ws.HasMin {
		e.writeKeyValue(path, waitKeyMin, ws.MinStr)
	}
	if ws.HasMax {
		e.writeKeyValue(path, waitKeyMax, ws.MaxStr)
	}
	if s := formatResumeList(ws.Resume); s != "" {
		e.writeKeyValue(path, waitKeyResume, s)
	}
	if ws.Loop != nil {
		if ws.Loop.File != "" {
			e.writeKeyValue(path, waitKeyLoopFile, ws.Loop.File)
		}
		e.writeKeyValue(path, waitKeyLoopLine, strconv.Itoa(ws.Loop.Line))
		e.writeKeyValue(path, waitKeyLoopEnd, strconv.Itoa(ws.Loop.End))
		if ws.Loop.Indent > 0 {
			e.writeKeyValue(path, waitKeyLoopIndent, strconv.Itoa(ws.Loop.Indent))
		}
		if ws.Loop.Type == LoopTypeIterator {
			e.writeKeyValue(path, waitKeyLoopType, "iter")
			e.writeKeyValue(path, waitKeyLoopVar, ws.Loop.VarName)
			if len(ws.Loop.Remaining) > 0 {
				e.writeKeyValue(path, waitKeyLoopRem, strings.Join(ws.Loop.Remaining, ","))
			}
		} else {
			e.writeKeyValue(path, waitKeyLoopType, "cond")
		}
		if ws.Loop.AfterStart > 0 && ws.Loop.AfterEnd >= ws.Loop.AfterStart {
			e.writeKeyValue(path, waitKeyLoopAfterStart, strconv.Itoa(ws.Loop.AfterStart))
			e.writeKeyValue(path, waitKeyLoopAfterEnd, strconv.Itoa(ws.Loop.AfterEnd))
		}
	}
	for k, v := range ws.TempVars {
		if k != "" {
			e.writeKeyValue(path, waitTempPrefix+k, v)
		}
	}
}

func (e *Engine) loadWaitState() (*waitState, bool) {
	path := e.getCurrentFilePath()
	state, err := e.readKeyValueFile(path)
	if err != nil {
		return nil, false
	}
	kind := strings.TrimSpace(state[waitKeyKind])
	if kind == "" {
		return nil, false
	}

	ws := &waitState{
		Kind:     kind,
		File:     strings.TrimSpace(state[waitKeyFile]),
		Object:   strings.TrimSpace(state[waitKeyObject]),
		VarRef:   strings.TrimSpace(state[waitKeyVar]),
		Resume:   parseResumeList(state[waitKeyResume]),
		TempVars: make(map[string]string),
	}
	ws.Line, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyLine]))
	ws.End, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyEnd]))
	ws.Indent, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyIndent]))
	if v, ok := state[waitKeyMin]; ok {
		ws.HasMin = true
		ws.MinStr = strings.TrimSpace(v)
	}
	if v, ok := state[waitKeyMax]; ok {
		ws.HasMax = true
		ws.MaxStr = strings.TrimSpace(v)
	}
	if lt := strings.TrimSpace(state[waitKeyLoopType]); lt != "" {
		wl := &waitLoopState{
			File:    strings.TrimSpace(state[waitKeyLoopFile]),
			VarName: strings.TrimSpace(state[waitKeyLoopVar]),
		}
		wl.Line, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyLoopLine]))
		wl.End, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyLoopEnd]))
		wl.Indent, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyLoopIndent]))
		wl.AfterStart, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyLoopAfterStart]))
		wl.AfterEnd, _ = strconv.Atoi(strings.TrimSpace(state[waitKeyLoopAfterEnd]))
		if lt == "iter" {
			wl.Type = LoopTypeIterator
			if rem := strings.TrimSpace(state[waitKeyLoopRem]); rem != "" {
				wl.Remaining = strings.Split(rem, ",")
			}
		} else {
			wl.Type = LoopTypeConditional
		}
		ws.Loop = wl
	}
	for k, v := range state {
		if strings.HasPrefix(k, waitTempPrefix) {
			name := strings.TrimPrefix(k, waitTempPrefix)
			if name != "" {
				ws.TempVars[name] = v
			}
		}
	}
	return ws, true
}

func (e *Engine) loadSourceLines(relFile string) ([]string, string, bool) {
	if strings.HasPrefix(relFile, "__inline_") {
		if e.inlineWaitBuffers != nil {
			if buf, ok := e.inlineWaitBuffers[relFile]; ok && len(buf) > 0 {
				return buf, "", true
			}
		}
		return nil, "", false
	}
	if relFile == "" {
		return nil, "", false
	}
	fullPath := filepath.Join(e.getGameFolderPath(), filepath.FromSlash(relFile))
	data, err := e.ReadGameFile(fullPath)
	if err != nil {
		return nil, "", false
	}
	norm := strings.ReplaceAll(string(data), "\r\n", "\n")
	return strings.Split(norm, "\n"), fullPath, true
}

// resolveSourceSpan locates the exact 1-based line span in the active .if file
// (handling stacked '!' headers that shift startLine by a line or two).
// Returns (relFile, waitLine, waitEnd, baseOffset).
// When CurrentParseFile is empty (inline unit tests), stores lines in e.inlineWaitLines.
func (e *Engine) resolveSourceSpan(lines []string, startLine int, targetIdx int) (string, int, int, int) {
	realLen := len(lines)
	if realLen > 0 && strings.TrimSpace(lines[realLen-1]) == "' __if_eof_sentinel" {
		realLen--
	}

	if e.CurrentParseFile != "" {
		rel, ok := e.isGamePath(e.CurrentParseFile)
		if !ok {
			rel = filepath.ToSlash(e.CurrentParseFile)
		}
		if fileLines, _, loaded := e.loadSourceLines(rel); loaded {
			targetText := strings.TrimRight(lines[targetIdx], "\r")
			candidate := startLine + targetIdx // 1-based
			found := -1
			if candidate >= 1 && candidate <= len(fileLines) && strings.TrimRight(fileLines[candidate-1], "\r") == targetText {
				found = candidate
			} else {
				// Scan forward (stacked alias headers) then slightly backward.
				for delta := 1; delta <= 16; delta++ {
					if candidate+delta <= len(fileLines) && strings.TrimRight(fileLines[candidate+delta-1], "\r") == targetText {
						found = candidate + delta
						break
					}
					if candidate-delta >= 1 && strings.TrimRight(fileLines[candidate-delta-1], "\r") == targetText {
						found = candidate - delta
						break
					}
				}
			}
			if found > 0 {
				baseOffset := found - targetIdx // 1-based line number of lines[0]
				endLine := baseOffset + realLen - 1
				if endLine > len(fileLines) {
					endLine = len(fileLines)
				}
				return rel, found, endLine, baseOffset
			}
		}
	}

	// Fallback for inline unit tests without a file on disk.
	if e.inlineWaitBuffers == nil {
		e.inlineWaitBuffers = make(map[string][]string)
	}
	e.inlineWaitSeq++
	key := "__inline_" + strconv.Itoa(e.inlineWaitSeq)
	e.inlineWaitBuffers[key] = append([]string(nil), lines[:realLen]...)
	return key, targetIdx + 1, realLen, 1
}

func (e *Engine) buildWaitLoopState(lines []string, relFile string, baseOffset int, loop loopInfo, endLine int) *waitLoopState {
	realLen := len(lines)
	if realLen > 0 && strings.TrimSpace(lines[realLen-1]) == "' __if_eof_sentinel" {
		realLen--
	}
	loopEndIdx := realLen
	for k := loop.lineIndex + 1; k < realLen; k++ {
		tr := strings.TrimSpace(lines[k])
		if tr != "" && leadingWhitespaceCount(lines[k]) <= loop.indentation {
			loopEndIdx = k
			break
		}
	}

	wl := &waitLoopState{
		File:   relFile,
		Line:   baseOffset + loop.lineIndex,
		End:    baseOffset + loopEndIdx - 1,
		Indent: loop.indentation,
		Type:   loop.loopType,
	}
	if loop.loopType == LoopTypeIterator && len(e.LoopStateStack) > 0 {
		st := e.LoopStateStack[len(e.LoopStateStack)-1]
		wl.VarName = st.VariableName
		if st.Index+1 < len(st.Values) {
			wl.Remaining = append([]string(nil), st.Values[st.Index+1:]...)
		}
	}
	if baseOffset+loopEndIdx <= endLine {
		wl.AfterStart = baseOffset + loopEndIdx
		wl.AfterEnd = endLine
	}
	return wl
}

func (e *Engine) snapshotTempVars() map[string]string {
	if len(e.TempVariables) == 0 {
		return nil
	}
	cp := make(map[string]string, len(e.TempVariables))
	for k, v := range e.TempVariables {
		cp[k] = v
	}
	return cp
}

func (e *Engine) parseChoiceBlockLines(lines []string, startIndex int, choiceIndent int) (promptText string, options []choiceOption, endIndex int) {
	firstLine := strings.TrimSpace(lines[startIndex])
	promptText = strings.TrimSpace(strings.TrimPrefix(firstLine, ">"))

	endIndex = startIndex
	for j := startIndex + 1; j < len(lines); j++ {
		trimmed := strings.TrimSpace(lines[j])
		if trimmed == "" {
			endIndex = j
			continue
		}
		if trimmed == "' __if_eof_sentinel" {
			break
		}
		indent := leadingWhitespaceCount(lines[j])
		if indent <= choiceIndent {
			break
		}
		endIndex = j
	}

	optionIndent := -1
	for j := startIndex + 1; j <= endIndex; j++ {
		if strings.TrimSpace(lines[j]) != "" {
			optionIndent = leadingWhitespaceCount(lines[j])
			break
		}
	}
	if optionIndent <= choiceIndent {
		return promptText, nil, startIndex
	}

	var parsed []choiceOption
	var currentOption *choiceOption
	for j := startIndex + 1; j <= endIndex; j++ {
		line := lines[j]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if currentOption != nil {
				currentOption.bodyLines = append(currentOption.bodyLines, line)
			}
			continue
		}
		indent := leadingWhitespaceCount(line)
		if indent == optionIndent {
			tokens := splitQuotedString(trimmed)
			condIdx := -1
			for idx, t := range tokens {
				if idx >= 1 && t.Value == "?" {
					condIdx = idx
					break
				}
			}
			labelHeader := trimmed
			labelTokens := tokens
			var condTokens []Token
			if condIdx != -1 {
				labelHeader = strings.TrimSpace(trimmed[:tokens[condIdx].StartPosition-1])
				labelTokens = tokens[:condIdx]
				offset := tokens[condIdx].EndPosition - 1
				condTokens = splitScriptString(trimmed[offset:])
				for ci := range condTokens {
					condTokens[ci].StartPosition += offset
					condTokens[ci].EndPosition += offset
				}
			}

			key := ""
			desc := ""
			if len(labelTokens) > 0 {
				key = labelTokens[0].Value
			}
			if len(labelTokens) > 1 {
				descParts := make([]string, len(labelTokens)-1)
				for idx, t := range labelTokens[1:] {
					descParts[idx] = t.Value
				}
				desc = strings.Join(descParts, " ")
			}

			autoNumKey, val := ir.ParseChoiceKey(key)
			parsed = append(parsed, choiceOption{
				header:      labelHeader,
				key:         key,
				value:       val,
				autoNum:     autoNumKey,
				fullText:    labelHeader,
				description: desc,
				condTokens:  condTokens,
				bodyLines:   []string{},
				bodyStart:   j + 1,
			})
			currentOption = &parsed[len(parsed)-1]
		} else if indent > optionIndent && currentOption != nil {
			currentOption.bodyLines = append(currentOption.bodyLines, line)
		}
	}

	visible := make([]choiceOption, 0, len(parsed))
	autoNum := 1
	for _, opt := range parsed {
		if len(opt.condTokens) > 0 {
			savedStack := e.Stack
			savedSignal := e.flowSignal
			e.Stack = []string{}
			e.flowSignal = flowNone
			vis := false
			if e.interpretScriptLine(opt.condTokens) {
				vis = e.stackPopBoolean()
			}
			e.Stack = savedStack
			e.flowSignal = savedSignal
			if !vis {
				continue
			}
		}
		if opt.autoNum {
			opt.key = strconv.Itoa(autoNum)
			if opt.description != "" {
				opt.header = opt.key + " " + opt.description
			} else {
				opt.header = opt.key
			}
			opt.fullText = opt.header
			autoNum++
		}
		if opt.value == "" {
			opt.value = opt.key
		}
		visible = append(visible, opt)
	}
	return promptText, visible, endIndex
}

func choiceOptionsToUI(opts []choiceOption) []ChoiceOption {
	res := make([]ChoiceOption, len(opts))
	for i, opt := range opts {
		res[i] = ChoiceOption{
			Key:         opt.key,
			Value:       opt.value,
			Text:        opt.header,
			Label:       opt.header,
			Description: opt.description,
		}
	}
	return res
}

func (e *Engine) presentChoiceOptions(promptText string, opts []choiceOption) {
	// Choice protocol tags are part of the global tags registry; output
	// helpers suppress them when _tags is disabled.
	e.printlnOut("<# choice #>")
	if promptText != "" {
		e.printlnOut(promptText)
	}
	for _, opt := range opts {
		e.printlnOut(opt.header)
	}
	e.printlnOut("<# /choice #>")
	if e.IO != nil {
		e.IO.SetChoices(choiceOptionsToUI(opts))
	}
}

func (e *Engine) syncPendingChoiceUI() {
	if e.IO == nil {
		return
	}
	ws, ok := e.loadWaitState()
	if !ok || ws.Kind != "choice" {
		e.IO.SetChoices(nil)
		return
	}
	fileLines, _, loaded := e.loadSourceLines(ws.File)
	if !loaded || ws.Line < 1 || ws.Line > len(fileLines) {
		e.IO.SetChoices(nil)
		return
	}
	end := ws.End
	if end < ws.Line || end > len(fileLines) {
		end = len(fileLines)
	}
	prevRoom, prevObj := e.CurrentRoomName(), e.CurrentObjectName
	if ws.Object != "" {
		e.SetScriptContext(prevRoom, ws.Object)
	}
	for k, v := range ws.TempVars {
		e.TempVariables[k] = v
	}
	_, opts, _ := e.parseChoiceBlockLines(fileLines[ws.Line-1:end], 0, ws.Indent)
	e.SetScriptContext(prevRoom, prevObj)
	e.IO.SetChoices(choiceOptionsToUI(opts))
}

// ShowPendingChoice re-displays any currently active choice or typed-input prompt.
func (e *Engine) ShowPendingChoice() bool {
	ws, ok := e.loadWaitState()
	if !ok {
		return false
	}
	fileLines, _, loaded := e.loadSourceLines(ws.File)
	if !loaded || ws.Line < 1 || ws.Line > len(fileLines) {
		return false
	}
	if ws.Kind == "choice" {
		end := ws.End
		if end < ws.Line || end > len(fileLines) {
			end = len(fileLines)
		}
		for k, v := range ws.TempVars {
			e.TempVariables[k] = v
		}
		promptText, opts, _ := e.parseChoiceBlockLines(fileLines[ws.Line-1:end], 0, ws.Indent)
		if len(opts) > 0 {
			e.presentChoiceOptions(promptText, opts)
			return true
		}
		return false
	}
	// Typed input: re-display its inline prompt if any.
	_, promptText, isTyped := parseTypedInputHeader(fileLines[ws.Line-1])
	if isTyped && promptText != "" {
		e.printFormattedText(promptText)
	}
	return true
}

// parseTypedInputHeader checks if a '>' line is a typed input line such as:
//
//	> <number&n:10..20> Enter a number:
//
// Returns (spec, promptText, true) if so.
func parseTypedInputHeader(line string) (PlaceholderSpec, string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, ">") {
		return PlaceholderSpec{}, "", false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
	if !strings.HasPrefix(rest, "<") {
		return PlaceholderSpec{}, "", false
	}
	closeIdx := strings.IndexByte(rest, '>')
	if closeIdx <= 0 {
		return PlaceholderSpec{}, "", false
	}
	tok := rest[:closeIdx+1]
	spec, ok := ParsePlaceholderSpec(tok)
	if !ok {
		return PlaceholderSpec{}, "", false
	}
	prompt := strings.TrimSpace(rest[closeIdx+1:])
	return spec, prompt, true
}

func (e *Engine) handleTypedInputLine(lines []string, startLine int, lineIdx int, lineIndent int, loopStack []loopInfo, spec PlaceholderSpec, promptText string) {
	if promptText != "" {
		e.printFormattedText(promptText)
	}

	relFile, waitLine, waitEnd, baseOffset := e.resolveSourceSpan(lines, startLine, lineIdx)
	ws := &waitState{
		Kind:     spec.Type,
		File:     relFile,
		Line:     waitLine,
		End:      waitEnd,
		Indent:   lineIndent,
		Object:   e.CurrentObjectName,
		VarRef:   spec.VarRef,
		TempVars: e.snapshotTempVars(),
	}

	if spec.Type == "number" {
		if spec.HasMin {
			if v, ok := e.resolveBoundInt(spec.MinExpr); ok {
				ws.HasMin = true
				ws.MinStr = strconv.Itoa(v)
			}
		}
		if spec.HasMax {
			if v, ok := e.resolveBoundInt(spec.MaxExpr); ok {
				ws.HasMax = true
				ws.MaxStr = strconv.Itoa(v)
			}
		}
	} else if spec.Type == "float" {
		if spec.HasMin {
			if v, ok := e.resolveBoundFloat(spec.MinExpr); ok {
				ws.HasMin = true
				ws.MinStr = strconv.FormatFloat(v, 'f', -1, 64)
			}
		}
		if spec.HasMax {
			if v, ok := e.resolveBoundFloat(spec.MaxExpr); ok {
				ws.HasMax = true
				ws.MaxStr = strconv.FormatFloat(v, 'f', -1, 64)
			}
		}
	}

	if len(loopStack) > 0 {
		ws.Loop = e.buildWaitLoopState(lines, relFile, baseOffset, loopStack[len(loopStack)-1], waitEnd)
	}

	e.saveWaitState(ws)
	e.flowSignal = flowYield
}

func trimBlankEdgeLines(collected []string) (string, int) {
	start := 0
	for start < len(collected) && strings.TrimSpace(collected[start]) == "" {
		start++
	}
	end := len(collected)
	for end > start && strings.TrimSpace(collected[end-1]) == "" {
		end--
	}
	if start >= end {
		return "", 0
	}
	return strings.Join(collected[start:end], "\n"), start
}

// collectContinuationRange slices continuation lines from lines[startIdx:stopIdx],
// skipping any '~' (else/elseif) branches belonging to enclosing '?' conditionals
// whose true branch contained the paused '>' statement.
func collectContinuationRange(lines []string, startIdx int, stopIdx int, choiceIndent int) (string, int) {
	if stopIdx > len(lines) {
		stopIdx = len(lines)
	}
	if startIdx >= stopIdx {
		return "", 0
	}

	var collected []string
	var lineNums []int
	activeIndent := choiceIndent
	skipElseIndent := -1

	for k := startIdx; k < stopIdx; k++ {
		line := lines[k]
		tr := strings.TrimSpace(line)
		if tr == "' __if_eof_sentinel" {
			break
		}
		if tr == "" {
			if skipElseIndent < 0 {
				collected = append(collected, line)
				lineNums = append(lineNums, k)
			}
			continue
		}

		ind := leadingWhitespaceCount(line)
		if skipElseIndent >= 0 {
			if ind > skipElseIndent || (ind == skipElseIndent && strings.HasPrefix(tr, "~")) {
				continue
			}
			skipElseIndent = -1
		}

		if ind < activeIndent {
			if strings.HasPrefix(tr, "~") {
				skipElseIndent = ind
				activeIndent = ind
				continue
			}
			activeIndent = ind
		}
		collected = append(collected, line)
		lineNums = append(lineNums, k)
	}

	text, trimStart := trimBlankEdgeLines(collected)
	if text == "" {
		return "", 0
	}
	return text, lineNums[trimStart]
}

func (e *Engine) attachOuterContinuations(extraResume []resumeRange, outerLoop *waitLoopState) {
	if len(extraResume) == 0 && outerLoop == nil {
		return
	}
	nextWS, ok := e.loadWaitState()
	if !ok {
		return
	}
	if len(extraResume) > 0 {
		nextWS.Resume = append(nextWS.Resume, extraResume...)
	}
	if outerLoop != nil && nextWS.Loop == nil {
		nextWS.Loop = outerLoop
	}
	e.saveWaitState(nextWS)
}

func (e *Engine) runResumeRange(r resumeRange, restResume []resumeRange, outerLoop *waitLoopState) (completed bool, broke bool, contLoop bool, ret bool) {
	fileLines, fullPath, loaded := e.loadSourceLines(r.File)
	if !loaded || r.Start < 1 || r.Start > len(fileLines) {
		return true, false, false, false
	}
	end := r.End
	if end < r.Start || end > len(fileLines) {
		end = len(fileLines)
	}
	snippet, firstIdx := collectContinuationRange(fileLines, r.Start-1, end, r.Indent)
	if strings.TrimSpace(snippet) == "" {
		return true, false, false, false
	}
	if fullPath != "" {
		e.pushParseFile(fullPath, firstIdx+1)
		defer e.popParseFile()
	}
	e.interpret(snippet)
	switch e.flowSignal {
	case flowReturn:
		e.flowSignal = flowNone
		return true, false, false, true
	case flowBreak:
		e.flowSignal = flowNone
		return true, true, false, false
	case flowContinue:
		e.flowSignal = flowNone
		return true, false, true, false
	case flowYield:
		e.flowSignal = flowNone
		e.attachOuterContinuations(restResume, outerLoop)
		return false, false, false, false
	default:
		e.flowSignal = flowNone
		return true, false, false, false
	}
}

func (e *Engine) resumeWaitLoop(wl *waitLoopState, broke bool, extraResume []resumeRange) bool {
	if wl == nil {
		return true
	}
	fileLines, fullPath, loaded := e.loadSourceLines(wl.File)
	if !loaded {
		return true
	}

	if !broke {
		if wl.Type == LoopTypeIterator {
			bodyStart := wl.Line // 0-based index of line after '%var ...'
			bodyEnd := wl.End    // 1-based inclusive == 0-based exclusive
			if bodyStart < len(fileLines) && bodyEnd <= len(fileLines) && bodyStart < bodyEnd {
				bodyText, trimOff := trimBlankEdgeLines(fileLines[bodyStart:bodyEnd])
				for idx, val := range wl.Remaining {
					e.LoopStateStack = append(e.LoopStateStack, LoopState{
						VariableName: wl.VarName,
						Values:       wl.Remaining,
						Index:        idx,
					})
					e.writeKeyValue(e.getCurrentFilePath(), "$"+wl.VarName, val)
					if fullPath != "" {
						e.pushParseFile(fullPath, bodyStart+trimOff+1)
					}
					e.interpret(bodyText)
					if fullPath != "" {
						e.popParseFile()
					}
					if len(e.LoopStateStack) > 0 && e.LoopStateStack[len(e.LoopStateStack)-1].VariableName == wl.VarName {
						e.LoopStateStack = e.LoopStateStack[:len(e.LoopStateStack)-1]
					}
					switch e.flowSignal {
					case flowBreak:
						e.flowSignal = flowNone
						goto afterLoop
					case flowContinue:
						e.flowSignal = flowNone
						continue
					case flowReturn:
						e.flowSignal = flowNone
						return true
					case flowYield:
						e.flowSignal = flowNone
						nextLoop := &waitLoopState{
							File:       wl.File,
							Line:       wl.Line,
							End:        wl.End,
							Indent:     wl.Indent,
							Type:       LoopTypeIterator,
							VarName:    wl.VarName,
							Remaining:  append([]string(nil), wl.Remaining[idx+1:]...),
							AfterStart: wl.AfterStart,
							AfterEnd:   wl.AfterEnd,
						}
						e.attachOuterContinuations(extraResume, nextLoop)
						return false
					default:
						e.flowSignal = flowNone
					}
				}
			}
		} else {
			loopStart := wl.Line - 1
			loopEnd := wl.End
			if loopStart >= 0 && loopEnd <= len(fileLines) && loopStart < loopEnd {
				blockText, trimOff := trimBlankEdgeLines(fileLines[loopStart:loopEnd])
				if fullPath != "" {
					e.pushParseFile(fullPath, loopStart+trimOff+1)
				}
				e.interpret(blockText)
				if fullPath != "" {
					e.popParseFile()
				}
				switch e.flowSignal {
				case flowReturn:
					e.flowSignal = flowNone
					return true
				case flowYield:
					e.flowSignal = flowNone
					var tail []resumeRange
					if wl.AfterStart > 0 && wl.AfterEnd >= wl.AfterStart {
						tail = append(tail, resumeRange{File: wl.File, Start: wl.AfterStart, End: wl.AfterEnd, Indent: wl.Indent})
					}
					tail = append(tail, extraResume...)
					e.attachOuterContinuations(tail, nil)
					return false
				default:
					e.flowSignal = flowNone
				}
			}
		}
	}

afterLoop:
	if wl.AfterStart > 0 && wl.AfterEnd >= wl.AfterStart {
		ok, _, _, _ := e.runResumeRange(
			resumeRange{File: wl.File, Start: wl.AfterStart, End: wl.AfterEnd, Indent: wl.Indent},
			extraResume,
			nil,
		)
		if !ok {
			return false
		}
	}
	return true
}

func (e *Engine) validateTypedInput(ws *waitState, rawInput string) (string, bool) {
	trimmed := strings.TrimSpace(rawInput)
	switch ws.Kind {
	case "text":
		return strconv.Quote(trimmed), true
	case "word":
		if len(strings.Fields(trimmed)) != 1 {
			return "", false
		}
		return trimmed, true
	case "number":
		val, err := strconv.Atoi(trimmed)
		if err != nil {
			return "", false
		}
		var minV, maxV int
		if ws.HasMin {
			minV, err = strconv.Atoi(ws.MinStr)
			if err != nil {
				return "", false
			}
		}
		if ws.HasMax {
			maxV, err = strconv.Atoi(ws.MaxStr)
			if err != nil {
				return "", false
			}
		}
		if !e.checkIntBounds(val, ws.HasMin, minV, ws.HasMax, maxV) {
			return "", false
		}
		return strconv.Itoa(val), true
	case "float":
		val, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return "", false
		}
		var minV, maxV float64
		if ws.HasMin {
			minV, err = strconv.ParseFloat(ws.MinStr, 64)
			if err != nil {
				return "", false
			}
		}
		if ws.HasMax {
			maxV, err = strconv.ParseFloat(ws.MaxStr, 64)
			if err != nil {
				return "", false
			}
		}
		if !e.checkFloatBounds(val, ws.HasMin, minV, ws.HasMax, maxV) {
			return "", false
		}
		return strconv.FormatFloat(val, 'f', -1, 64), true
	case "password":
		return strconv.Quote(HashPassword(trimmed)), true
	case "object":
		words := tokenizeInput(strings.ToLower(trimmed))
		if len(words) == 0 {
			return "", false
		}
		bestScore := 0
		var bestObj object
		for _, obj := range e.getAccessibleObjects() {
			score, exact := e.calculateObjectScoreDetailed(obj, words)
			if score > 0 {
				total := score*64 + exact*2
				if total > bestScore {
					bestScore = total
					bestObj = obj
				}
			}
		}
		if bestScore == 0 {
			return "", false
		}
		return "@" + strings.TrimPrefix(bestObj.Name, "@"), true
	default:
		return "", false
	}
}

// resolvePendingWait validates and resumes an active plain-text $_wait
// (either a choice menu or a typed input prompt).
// Returns true when the wait flow has finished completely, or false if the
// input was invalid (re-prompted) or another '>' wait was reached.
func (e *Engine) resolvePendingWait(rawInput string) bool {
	ws, ok := e.loadWaitState()
	if !ok {
		return true
	}

	roomRef, rok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
	if !rok || roomRef == "" {
		roomRef = e.CurrentRoomName()
	}
	e.SetScriptContext(roomRef, ws.Object)
	for k, v := range ws.TempVars {
		e.TempVariables[k] = v
	}

	fileLines, fullPath, loaded := e.loadSourceLines(ws.File)
	if !loaded || ws.Line < 1 || ws.Line > len(fileLines) {
		e.clearPendingWait()
		if e.IO != nil {
			e.IO.SetChoices(nil)
		}
		return true
	}
	sectionEnd := ws.End
	if sectionEnd < ws.Line || sectionEnd > len(fileLines) {
		sectionEnd = len(fileLines)
	}

	var nextResume []resumeRange
	var bodyStartLine int
	var bodyText string

	if ws.Kind == "choice" {
		promptText, opts, relEndIdx := e.parseChoiceBlockLines(fileLines[ws.Line-1:sectionEnd], 0, ws.Indent)
		trimmed := strings.TrimSpace(rawInput)
		matchedIdx := -1
		for idx, opt := range opts {
			if strings.EqualFold(trimmed, opt.key) ||
				(opt.value != "" && strings.EqualFold(trimmed, opt.value)) ||
				strings.EqualFold(trimmed, opt.fullText) ||
				(opt.description != "" && strings.EqualFold(trimmed, opt.description)) {
				matchedIdx = idx
				break
			}
		}
		if matchedIdx == -1 {
			e.presentChoiceOptions(promptText, opts)
			return false
		}

		selectedOpt := opts[matchedIdx]
		e.clearPendingWait()
		if e.IO != nil {
			e.IO.SetChoices(nil)
		}
		e.printlnOut("<# choice_clear #>")

		bodyText = strings.Join(selectedOpt.bodyLines, "\n")
		bodyStartLine = ws.Line + selectedOpt.bodyStart

		afterStart := ws.Line + relEndIdx + 1
		afterEnd := sectionEnd
		if ws.Loop != nil && ws.Loop.End < afterEnd {
			afterEnd = ws.Loop.End
		}
		if afterStart <= afterEnd {
			nextResume = append(nextResume, resumeRange{File: ws.File, Start: afterStart, End: afterEnd, Indent: ws.Indent})
		}
		nextResume = append(nextResume, ws.Resume...)
	} else {
		val, valid := e.validateTypedInput(ws, rawInput)
		if !valid {
			return false
		}

		e.clearPendingWait()
		e.assignPlaceholderValue(ws.VarRef, val)

		afterStart := ws.Line + 1
		afterEnd := sectionEnd
		if ws.Loop != nil && ws.Loop.End < afterEnd {
			afterEnd = ws.Loop.End
		}
		if afterStart <= afterEnd {
			nextResume = append(nextResume, resumeRange{File: ws.File, Start: afterStart, End: afterEnd, Indent: ws.Indent})
		}
		nextResume = append(nextResume, ws.Resume...)
	}

	// 1. Run selected choice body (if any)
	if strings.TrimSpace(bodyText) != "" {
		if fullPath != "" {
			e.pushParseFile(fullPath, bodyStartLine)
		}
		e.interpret(bodyText)
		if fullPath != "" {
			e.popParseFile()
		}
		switch e.flowSignal {
		case flowReturn:
			e.flowSignal = flowNone
			return true
		case flowBreak:
			e.flowSignal = flowNone
			if ws.Loop != nil {
				return e.resumeWaitLoop(ws.Loop, true, ws.Resume)
			}
			return true
		case flowContinue:
			e.flowSignal = flowNone
			if ws.Loop != nil {
				return e.resumeWaitLoop(ws.Loop, false, ws.Resume)
			}
			return true
		case flowYield:
			e.flowSignal = flowNone
			e.attachOuterContinuations(nextResume, ws.Loop)
			return false
		default:
			e.flowSignal = flowNone
		}
	}

	// 2. Run continuation ranges after the '>' line/block
	for idx, r := range nextResume {
		completed, broke, contLoop, ret := e.runResumeRange(r, nextResume[idx+1:], ws.Loop)
		if !completed {
			return false
		}
		if ret {
			return true
		}
		if broke {
			if ws.Loop != nil {
				return e.resumeWaitLoop(ws.Loop, true, nextResume[idx+1:])
			}
			return true
		}
		if contLoop {
			if ws.Loop != nil {
				return e.resumeWaitLoop(ws.Loop, false, nextResume[idx+1:])
			}
			return true
		}
	}

	// 3. Resume enclosing loop if any
	if ws.Loop != nil {
		return e.resumeWaitLoop(ws.Loop, false, nil)
	}

	return true
}
