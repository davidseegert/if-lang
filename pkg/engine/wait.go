package engine

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/lex"
)

const (
	waitKeyKind       = "$_wait"
	waitKeyFile       = "$_wait_file"
	waitKeyLine       = "$_wait_line"
	waitKeyEnd        = "$_wait_end"
	waitKeyIndent     = "$_wait_indent"
	waitKeyObject     = "$_wait_object"
	waitKeyVar        = "$_wait_var"
	waitKeyMin        = "$_wait_min"
	waitKeyMax        = "$_wait_max"
	waitKeyResume     = "$_wait_resume"
	waitKeyLoopPrefix = "$_wait_loop_"
	waitTempPrefix    = "$_temp_"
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
	Remaining  []string // for iter loops: Remaining[0] is current item, Remaining[1:] are unvisited items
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
	Loops    []waitLoopState // active enclosing loops, ordered outer -> inner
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
	for i, wl := range ws.Loops {
		pfx := waitKeyLoopPrefix + strconv.Itoa(i) + "_"
		if wl.File != "" && wl.File != ws.File {
			e.writeKeyValue(path, pfx+"file", wl.File)
		}
		e.writeKeyValue(path, pfx+"line", strconv.Itoa(wl.Line))
		if wl.Type == LoopTypeIterator && len(wl.Remaining) > 0 {
			e.writeKeyValue(path, pfx+"rem", formatWaitLoopTokens(wl.Remaining))
		}
	}
	for k, v := range ws.TempVars {
		if k != "" {
			e.writeKeyValue(path, waitTempPrefix+k, v)
		}
	}
}

func formatWaitLoopTokens(items []string) string {
	parts := make([]string, len(items))
	for i, item := range items {
		if item == "" || (!isString(item) && strings.ContainsAny(item, " \t\r\n")) {
			parts[i] = strconv.Quote(item)
		} else {
			parts[i] = item
		}
	}
	return strings.Join(parts, " ")
}

func parseWaitLoopTokens(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	return lex.Split(raw, lex.Options{})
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
	for i := 0; ; i++ {
		pfx := waitKeyLoopPrefix + strconv.Itoa(i) + "_"
		lineStr, ok := state[pfx+"line"]
		if !ok || strings.TrimSpace(lineStr) == "" {
			break
		}
		lineNum, err := strconv.Atoi(strings.TrimSpace(lineStr))
		if err != nil || lineNum <= 0 {
			break
		}
		file := strings.TrimSpace(state[pfx+"file"])
		if file == "" {
			file = ws.File
		}
		wl := waitLoopState{
			File:      file,
			Line:      lineNum,
			Remaining: parseWaitLoopTokens(state[pfx+"rem"]),
		}
		ws.Loops = append(ws.Loops, wl)
	}
	e.hydrateWaitLoops(ws)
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

// hydrateWaitLoops derives End, Indent, Type, VarName, and AfterStart..AfterEnd
// for each saved loop frame directly from its source file and indentation.
func (e *Engine) hydrateWaitLoops(ws *waitState) {
	if ws == nil || len(ws.Loops) == 0 {
		return
	}
	for i := range ws.Loops {
		wl := &ws.Loops[i]
		fileLines, _, loaded := e.loadSourceLines(wl.File)
		if !loaded || wl.Line < 1 || wl.Line > len(fileLines) {
			continue
		}
		hdrIdx := wl.Line - 1
		wl.Indent = leadingWhitespaceCount(fileLines[hdrIdx])
		hdrToks := splitQuotedString(fileLines[hdrIdx])
		if len(hdrToks) > 0 && strings.HasPrefix(hdrToks[0].Value, "%") && len(hdrToks[0].Value) > 1 {
			wl.Type = LoopTypeIterator
			wl.VarName = hdrToks[0].Value[1:]
		} else {
			wl.Type = LoopTypeConditional
			wl.VarName = ""
		}

		loopEndIdx := len(fileLines)
		for k := hdrIdx + 1; k < len(fileLines); k++ {
			tr := strings.TrimSpace(fileLines[k])
			if tr == "' __if_eof_sentinel" {
				loopEndIdx = k
				break
			}
			if tr != "" && leadingWhitespaceCount(fileLines[k]) <= wl.Indent {
				loopEndIdx = k
				break
			}
		}
		wl.End = loopEndIdx

		boundEnd := len(fileLines)
		if i > 0 && ws.Loops[i-1].File == wl.File && ws.Loops[i-1].End > 0 && ws.Loops[i-1].End < boundEnd {
			boundEnd = ws.Loops[i-1].End
		}
		afterEndIdx := boundEnd
		for m := loopEndIdx; m < boundEnd; m++ {
			tr := strings.TrimSpace(fileLines[m])
			if tr == "' __if_eof_sentinel" {
				afterEndIdx = m
				break
			}
			if tr == "" {
				continue
			}
			ind := leadingWhitespaceCount(fileLines[m])
			if ind < wl.Indent {
				afterEndIdx = m
				break
			}
			if wl.Indent == 0 && (strings.HasPrefix(tr, "@") || strings.HasPrefix(tr, "!") || strings.HasPrefix(tr, "^")) {
				afterEndIdx = m
				break
			}
		}
		if loopEndIdx < afterEndIdx {
			wl.AfterStart = loopEndIdx + 1
			wl.AfterEnd = afterEndIdx
		}
	}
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

func (e *Engine) buildWaitLoops(lines []string, relFile string, baseOffset int, loopStack []loopInfo, endLine int) []waitLoopState {
	if len(loopStack) == 0 {
		return nil
	}
	realLen := len(lines)
	if realLen > 0 && strings.TrimSpace(lines[realLen-1]) == "' __if_eof_sentinel" {
		realLen--
	}

	iterCount := 0
	for _, l := range loopStack {
		if l.loopType == LoopTypeIterator {
			iterCount++
		}
	}
	iterIdx := len(e.LoopStateStack) - iterCount
	if iterIdx < 0 {
		iterIdx = 0
	}

	out := make([]waitLoopState, 0, len(loopStack))
	for _, loop := range loopStack {
		loopEndIdx := realLen
		for k := loop.lineIndex + 1; k < realLen; k++ {
			tr := strings.TrimSpace(lines[k])
			if tr != "" && leadingWhitespaceCount(lines[k]) <= loop.indentation {
				loopEndIdx = k
				break
			}
		}
		wl := waitLoopState{
			File:   relFile,
			Line:   baseOffset + loop.lineIndex,
			End:    baseOffset + loopEndIdx - 1,
			Indent: loop.indentation,
			Type:   loop.loopType,
		}
		if loop.loopType == LoopTypeIterator && iterIdx < len(e.LoopStateStack) {
			st := e.LoopStateStack[iterIdx]
			iterIdx++
			wl.VarName = st.VariableName
			if st.Index >= 0 && st.Index < len(st.Values) {
				wl.Remaining = append([]string(nil), st.Values[st.Index:]...)
			}
		}
		out = append(out, wl)
	}
	return out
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
		ws.Loops = e.buildWaitLoops(lines, relFile, baseOffset, loopStack, waitEnd)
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

func (e *Engine) attachOuterContinuations(extraResume []resumeRange, outerLoops []waitLoopState) {
	if len(extraResume) == 0 && len(outerLoops) == 0 {
		return
	}
	nextWS, ok := e.loadWaitState()
	if !ok {
		return
	}
	if len(extraResume) > 0 {
		nextWS.Resume = append(nextWS.Resume, extraResume...)
	}
	if len(outerLoops) > 0 {
		combined := make([]waitLoopState, 0, len(outerLoops)+len(nextWS.Loops))
		combined = append(combined, outerLoops...)
		for _, inner := range nextWS.Loops {
			dup := false
			for _, outer := range outerLoops {
				if outer.File == inner.File && outer.Line == inner.Line {
					dup = true
					break
				}
			}
			if !dup {
				combined = append(combined, inner)
			}
		}
		nextWS.Loops = combined
	}
	e.saveWaitState(nextWS)
}

func (e *Engine) runResumeRange(r resumeRange, restResume []resumeRange, outerLoops []waitLoopState) (completed bool, broke bool, contLoop bool, ret bool) {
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
		e.attachOuterContinuations(restResume, outerLoops)
		return false, false, false, false
	default:
		e.flowSignal = flowNone
		return true, false, false, false
	}
}

// pushWaitLoopBindings pushes the active current-iteration values of iterator
// loops onto e.LoopStateStack and returns the previous depth to restore.
func (e *Engine) pushWaitLoopBindings(loops []waitLoopState) int {
	base := len(e.LoopStateStack)
	for _, wl := range loops {
		if wl.Type == LoopTypeIterator && wl.VarName != "" && len(wl.Remaining) > 0 {
			e.LoopStateStack = append(e.LoopStateStack, LoopState{
				VariableName: wl.VarName,
				Values:       wl.Remaining,
				Index:        0,
			})
		}
	}
	return base
}

func (e *Engine) popWaitLoopBindings(base int) {
	if base >= 0 && base <= len(e.LoopStateStack) {
		e.LoopStateStack = e.LoopStateStack[:base]
	}
}

func (e *Engine) resumeWaitLoops(loops []waitLoopState, broke bool, extraResume []resumeRange) bool {
	if len(loops) == 0 {
		for idx, r := range extraResume {
			completed, _, _, ret := e.runResumeRange(r, extraResume[idx+1:], nil)
			if !completed {
				return false
			}
			if ret {
				return true
			}
		}
		return true
	}

	wl := loops[len(loops)-1]
	outers := loops[:len(loops)-1]

	fileLines, fullPath, loaded := e.loadSourceLines(wl.File)
	if !loaded {
		return e.resumeWaitLoops(outers, false, extraResume)
	}

	outerDepth := e.pushWaitLoopBindings(outers)

	if !broke {
		if wl.Type == LoopTypeIterator {
			bodyStart := wl.Line // 0-based index of line after '%var ...'
			bodyEnd := wl.End    // 1-based inclusive == 0-based exclusive
			if bodyStart < len(fileLines) && bodyEnd <= len(fileLines) && bodyStart < bodyEnd && len(wl.Remaining) > 1 {
				bodyText, trimOff := trimBlankEdgeLines(fileLines[bodyStart:bodyEnd])
				for idx := 1; idx < len(wl.Remaining); idx++ {
					e.LoopStateStack = append(e.LoopStateStack, LoopState{
						VariableName: wl.VarName,
						Values:       wl.Remaining,
						Index:        idx,
					})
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
						e.popWaitLoopBindings(outerDepth)
						return true
					case flowYield:
						e.flowSignal = flowNone
						nextLoop := wl
						nextLoop.Remaining = append([]string(nil), wl.Remaining[idx:]...)
						nextLoops := make([]waitLoopState, 0, len(outers)+1)
						nextLoops = append(nextLoops, outers...)
						nextLoops = append(nextLoops, nextLoop)
						e.popWaitLoopBindings(outerDepth)
						e.attachOuterContinuations(extraResume, nextLoops)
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
					e.popWaitLoopBindings(outerDepth)
					return true
				case flowYield:
					e.flowSignal = flowNone
					e.popWaitLoopBindings(outerDepth)
					// interpret(blockText) already recorded wl itself in nextWS.Loops
					// (which will run wl's trailing lines once wl completes);
					// attach only outers and any outer extraResume ranges.
					e.attachOuterContinuations(extraResume, outers)
					return false
				default:
					e.flowSignal = flowNone
				}
			}
		}
	}

afterLoop:
	if wl.AfterStart > 0 && wl.AfterEnd >= wl.AfterStart {
		ok, outerBroke, outerCont, ret := e.runResumeRange(
			resumeRange{File: wl.File, Start: wl.AfterStart, End: wl.AfterEnd, Indent: wl.Indent},
			extraResume,
			outers,
		)
		e.popWaitLoopBindings(outerDepth)
		if !ok {
			return false
		}
		if ret {
			return true
		}
		if outerBroke {
			return e.resumeWaitLoops(outers, true, extraResume)
		}
		if outerCont {
			return e.resumeWaitLoops(outers, false, extraResume)
		}
		return e.resumeWaitLoops(outers, false, extraResume)
	}
	e.popWaitLoopBindings(outerDepth)
	return e.resumeWaitLoops(outers, false, extraResume)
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
		if len(ws.Loops) > 0 {
			inner := ws.Loops[len(ws.Loops)-1]
			if inner.File == ws.File && inner.End > 0 && inner.End < afterEnd {
				afterEnd = inner.End
			}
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
		if len(ws.Loops) > 0 {
			inner := ws.Loops[len(ws.Loops)-1]
			if inner.File == ws.File && inner.End > 0 && inner.End < afterEnd {
				afterEnd = inner.End
			}
		}
		if afterStart <= afterEnd {
			nextResume = append(nextResume, resumeRange{File: ws.File, Start: afterStart, End: afterEnd, Indent: ws.Indent})
		}
		nextResume = append(nextResume, ws.Resume...)
	}

	// Bind active loop iterator variables while choice body & post-prompt lines run.
	loopDepth := e.pushWaitLoopBindings(ws.Loops)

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
			e.popWaitLoopBindings(loopDepth)
			return true
		case flowBreak:
			e.flowSignal = flowNone
			e.popWaitLoopBindings(loopDepth)
			if len(ws.Loops) > 0 {
				return e.resumeWaitLoops(ws.Loops, true, ws.Resume)
			}
			return true
		case flowContinue:
			e.flowSignal = flowNone
			e.popWaitLoopBindings(loopDepth)
			if len(ws.Loops) > 0 {
				return e.resumeWaitLoops(ws.Loops, false, ws.Resume)
			}
			return true
		case flowYield:
			e.flowSignal = flowNone
			e.popWaitLoopBindings(loopDepth)
			e.attachOuterContinuations(nextResume, ws.Loops)
			return false
		default:
			e.flowSignal = flowNone
		}
	}

	// 2. Run continuation ranges after the '>' line/block
	for idx, r := range nextResume {
		completed, broke, contLoop, ret := e.runResumeRange(r, nextResume[idx+1:], ws.Loops)
		if !completed {
			e.popWaitLoopBindings(loopDepth)
			return false
		}
		if ret {
			e.popWaitLoopBindings(loopDepth)
			return true
		}
		if broke {
			e.popWaitLoopBindings(loopDepth)
			if len(ws.Loops) > 0 {
				return e.resumeWaitLoops(ws.Loops, true, nextResume[idx+1:])
			}
			return true
		}
		if contLoop {
			e.popWaitLoopBindings(loopDepth)
			if len(ws.Loops) > 0 {
				return e.resumeWaitLoops(ws.Loops, false, nextResume[idx+1:])
			}
			return true
		}
	}

	// 3. Resume enclosing loops (inner -> outer) if any
	e.popWaitLoopBindings(loopDepth)
	if len(ws.Loops) > 0 {
		return e.resumeWaitLoops(ws.Loops, false, nil)
	}

	return true
}
