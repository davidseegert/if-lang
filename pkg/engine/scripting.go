package engine

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/lex"
)

func (e *Engine) SetCommandVariables(vars map[string]string) {
	cmdVars := make(map[string]string, len(vars))
	for k, v := range vars {
		if strings.HasPrefix(k, "&") {
			e.TempVariables[strings.TrimPrefix(k, "&")] = v
		} else {
			cmdVars[k] = v
		}
	}
	e.CurrentCommandVariables = cmdVars
}

func (e *Engine) ClearCommandVariables() {
	e.CurrentCommandVariables = map[string]string{}
}

func (e *Engine) SetScriptContext(room, object string) {
	e.mu.Lock()
	e.currentRoomName = room
	e.CurrentObjectName = object
	e.mu.Unlock()
}

func (e *Engine) stackPopVariableResolved() string {
	element := e.stackPopRaw()

	if isError(element) {
		return element
	}

	if isTempVariableReference(element) {
		return e.resolveValue(element)
	}

	if isVariableReference(element) {
		return e.resolveValue(element)
	}
	return element

}

func (e *Engine) stackPopRaw() string {
	if len(e.Stack) > 0 {
		element := e.Stack[len(e.Stack)-1]
		e.Stack = e.Stack[:len(e.Stack)-1]
		return element

	} else {
		e.i18nError(ErrorStackEmpty)
		return "ERROR"
	}
}

func (e *Engine) stackPopUser() string {
	username := e.stackPopString()

	if !e.MudMode {
		e.printfOut("ERROR: Users are only supported in MUD mode.\n")
		// e.i18nError(ErrorMudModeRequired)
		return ""
	}

	// Check if user file exists
	if !e.userExists(username) {
		e.printfOut("ERROR: User %s does not exist.\n", username)
		return ""
	}
	return username
}

func (e *Engine) stackPopText() (string, bool) {
	raw := e.stackPopVariableResolved()
	if isError(raw) {
		e.i18nError(ErrorTypeMismatch, "String", "ERROR", raw)
		return "", false
	}
	if isString(raw) {
		if unquoted, err := strconv.Unquote(raw); err == nil {
			return unquoted, true
		}
	}
	return raw, true
}

func (e *Engine) stackPopString() string {
	raw := e.stackPopVariableResolved()

	// Validate it's a string BEFORE unquoting
	if !isString(raw) {
		e.i18nError(ErrorTypeMismatch, "String", getDataType(raw), raw)
		return ""
	}

	// Unquote the string
	unquoted, err := strconv.Unquote(raw)
	if err != nil {
		return raw // Shouldn't happen if isString passed, but handle it
	}
	return unquoted
}

func (e *Engine) stackPopNumber() float64 {
	val := e.stackPopVariableResolved()

	if !isNumber(val) {
		e.i18nError(ErrorTypeMismatch, "Number", getDataType(val), val)
		return 0.0
	}

	// Convert to float64
	num, _ := strconv.ParseFloat(val, 64)
	return num
}

func (e *Engine) stackPopInteger() int {
	val := e.stackPopVariableResolved()

	if !isInteger(val) {
		e.i18nError(ErrorTypeMismatch, "Integer", getDataType(val), val)
		return 0
	}

	// Convert to int
	num, _ := strconv.Atoi(val)
	return num
}

func (e *Engine) stackPopBoolean() bool {
	val := e.stackPopVariableResolved()

	if !isBoolean(val) {
		e.i18nError(ErrorTypeMismatch, "Boolean", getDataType(val), val)
		return false
	}

	// Convert to bool
	return val == "true"
}

func (e *Engine) stackPopRoom() string {
	val := e.stackPopVariableResolved()

	if !isRoom(val) {
		e.i18nError(ErrorTypeMismatch, "Room", getDataType(val), val)
		return ""
	}

	return val
}

func (e *Engine) stackPopVariable() string {
	// Use raw to avoid resolution

	val := e.stackPopRaw()

	if !isVariableReference(val) && !isTempVariableReference(val) {
		e.i18nError(ErrorTypeMismatch, "Variable", getDataType(val), val)
		return ""
	}

	return val
}

func (e *Engine) stackPopObject() string {
	val := e.stackPopVariableResolved()

	if !isObject(val) {
		e.i18nError(ErrorTypeMismatch, "Object", getDataType(val), val)
		return ""
	}

	return val
}

func (e *Engine) stackPopError() string {
	val := e.stackPopVariableResolved()

	if !isError(val) {
		e.i18nError(ErrorTypeMismatch, "ERROR", getDataType(val), val)
		return ""
	}

	return val
}

func (e *Engine) stackPush(word string) {
	e.Stack = append(e.Stack, word)
	//fmt.Printf("Stack (%v): %v\n", len(stack), stack)
}

func (e *Engine) stackPushString(s string) {
	e.stackPush(strconv.Quote(s))
}

func (e *Engine) stackPushNumber(f float64) {
	e.stackPush(strconv.FormatFloat(f, 'f', -1, 64))
}

func (e *Engine) stackPushInteger(i int) {
	e.stackPush(strconv.Itoa(i))
}

func (e *Engine) stackPushBoolean(b bool) {
	e.stackPush(strconv.FormatBool(b))
}

func (e *Engine) stackPushError() {
	e.stackPush("ERROR")
}

func (e *Engine) clearStack() {
	e.Stack = []string{}
}

// splitQuotedString splits a string into tokens, treating quoted strings as single tokens
// Returns tokens with position information (1-indexed columns)
func splitQuotedString(s string) []Token {
	spans := lex.Scan(s, lex.Options{StopAtComment: true})

	tokens := make([]Token, 0, len(spans))
	for _, sp := range spans {
		tokens = append(tokens, NewToken(s[sp.Start:sp.End], sp.Start+1, sp.End+1)) // +1 for 1-indexed columns
	}

	return tokens
}

// splitScriptString splits a script/condition line into tokens in a single pass
// with '(' and ')' as standalone delimiters so quoted strings right after '('
// (e.g. `("hello world")`) remain intact. Returns 1-indexed columns.
func splitScriptString(s string) []Token {
	spans := lex.Scan(s, lex.Options{StopAtComment: true, SplitParens: true})

	tokens := make([]Token, 0, len(spans))
	for _, sp := range spans {
		tokens = append(tokens, NewToken(s[sp.Start:sp.End], sp.Start+1, sp.End+1))
	}

	return tokens
}

// splitString splits a string into tokens by whitespace
// Returns tokens with position information (1-indexed columns)
func splitString(line string) []Token {
	return splitStringCore(line, true)
}

func splitStringNoComment(line string) []Token {
	return splitStringCore(line, false)
}

func splitStringCore(line string, stopOnComment bool) []Token {
	spans := lex.Scan(line, lex.Options{StopAtComment: stopOnComment})

	tokens := make([]Token, 0, len(spans))
	for _, sp := range spans {
		tokens = append(tokens, NewToken(line[sp.Start:sp.End], sp.Start+1, sp.End+1)) // +1 for 1-indexed
	}

	return tokens
}

// normalizeScriptTokens expands '(' and ')' into standalone delimiter tokens
// while preserving quoted strings and source positions. Tokens without parens
// are returned unchanged.
func normalizeScriptTokens(tokens []Token) []Token {
	out := make([]Token, 0, len(tokens))
	for _, tok := range tokens {
		if !strings.ContainsAny(tok.Value, "()") {
			out = append(out, tok)
			continue
		}
		spans := lex.Scan(tok.Value, lex.Options{SplitParens: true})
		for _, sp := range spans {
			start := tok.StartPosition + sp.Start
			end := tok.StartPosition + sp.End
			out = append(out, NewToken(tok.Value[sp.Start:sp.End], start, end))
		}
	}
	return out
}

// validateScriptParens verifies balanced parentheses before executing a script
// line. On failure it reports an error at the offending token and returns false.
func (e *Engine) validateScriptParens(tokens []Token) bool {
	values := make([]string, len(tokens))
	for i, tok := range tokens {
		values[i] = tok.Value
	}
	if bad := lex.ValidateParens(values); bad != nil {
		tok := tokens[bad.Index]
		e.setParseFileToken(tok)
		e.i18nError(ErrorUnmatchedParen, tok.Value)
		return false
	}
	return true
}

func (e *Engine) interpretScriptLine(tokens []Token) bool {
	tokens = normalizeScriptTokens(tokens)
	if !e.validateScriptParens(tokens) {
		return false
	}

	// Own-stack '(' ... ')' blocks are delimited in source order, so during
	// right-to-left evaluation ')' opens a frame (push the current stack and
	// start empty) and '(' closes it (splice the frame's results back).
	frames := make([][]string, 0, 4)
	for i := len(tokens) - 1; i >= 0; i-- {
		if e.flowSignal != flowNone {
			break
		}
		tok := tokens[i]
		switch tok.Value {
		case ")":
			frames = append(frames, e.Stack)
			e.Stack = []string{}
			continue
		case "(":
			parent := frames[len(frames)-1]
			frames = frames[:len(frames)-1]
			e.Stack = append(parent, e.Stack...)
			continue
		}
		e.executeScriptWord(tok)
	}
	// Abrupt control flow (return/break/continue/yield) may leave block
	// frames open. Discard unfinished inner frames and restore the enclosing
	// frame's stack.
	if e.flowSignal != flowNone && len(frames) > 0 {
		e.Stack = frames[0]
	}
	return true
}

func (e *Engine) playerHas(itemName string) bool {
	// Refactored to check state.if for $_amount > 0 and $_location == _inventory

	// We scan state keys ending in `itemName$_amount` (since amount signifies having it)
	// But strictly, we check if `location` is `_inventory`.
	// If `$_location` is _inventory, do we strictly need `$_amount` > 0?
	// Yes, to be safe.
	// Since itemName might be short name, we use suffix match similar to getObjectStateKey.

	// Suffix likely to match: itemName + "$_amount"
	// But user said "itemNames are always expected to have a @".
	// So if input is `@box`, we search for suffix `@box$_amount`.
	// This matches `#room@box$_amount` or `@box$_amount`.

	if strings.HasPrefix(itemName, "@") {
		if cn := e.canonicalObjectName(strings.TrimPrefix(itemName, "@")); cn != "" {
			itemName = "@" + cn
		}
	}
	suffixAmount := itemName + "$_amount"
	suffixLocation := itemName + "$_location"
	// Optimization: we could use getObjectStateKey if we knew the room,
	// but for "has", we check if we have it ANYWHERE (from any room).

	state := e.loadLocationState()

	// Direct or transitive possession: if the item's parent chain reaches
	// the active player, check amount (absent amount defaults to held = 1).
	resolvedKey := e.getObjectStateKey(itemName)
	if e.objectInInventoryChain(resolvedKey, state) {
		if !e.isCurrentPlayerInventoryParent(e.effectiveParent(resolvedKey, state)) {
			return true
		}
		if amtStr, ok := baseSuffixLookup(state, resolvedKey, "$_amount"); ok {
			if amt, err := strconv.Atoi(amtStr); err == nil && amt <= 0 {
				return false
			}
		}
		return true
	}

	for k, v := range state {
		// Case insensitive check
		kLower := strings.ToLower(k)
		suffixAmountLower := strings.ToLower(suffixAmount)
		suffixLocationLower := strings.ToLower(suffixLocation)

		if strings.HasSuffix(kLower, suffixAmountLower) {
			// Found an amount key for this item.
			// Check if amount > 0
			amount, _ := strconv.Atoi(v)
			if amount > 0 {
				// Check partner location key
				// k is like #room@obj$_amount or @obj$_amount
				// We need to reconstruct the ACTUAL key prefix from k, not from itemName
				// because itemName might not have correct casing or prefixes (@).

				// Suffix length in original k matches suffixAmount length?
				// No, suffixAmount might differ in case.
				// But strings.HasSuffix(kLower, suffixAmountLower) is true.
				// So tokens match.
				// We need to strip the "$_amount" part from k to get the baseKey.
				// And then append "$_location" to find the location key.

				// Since "$_amount" is at the end of k (guaranteed by HasSuffix logic effectively),
				// and "$_amount" is case insensitive constant...
				// Actually k ends with exactly "$_amount" (usually lowercase in code generation?).
				// Wait, when writing keys, valid keys use "$_amount" or "$_location".
				// IF keys are always written with lowercase suffix by convention/code,
				// then k should end with "$_amount".

				// Let's assume the suffix part "$_amount" is consistent in case.
				// The itemName part might vary.

				// Safest: Use index logic.
				idx := strings.LastIndex(k, "$_amount")
				if idx == -1 {
					continue
				}
				baseKey := k[:idx]
				if e.objectInInventoryChain(baseKey, state) {
					return true
				}
			}
		} else if strings.HasSuffix(kLower, suffixLocationLower) {
			idx := strings.LastIndex(k, "$_location")
			if idx == -1 {
				continue
			}
			baseKey := k[:idx]
			if e.objectInInventoryChain(baseKey, state) {
				if !e.isCurrentPlayerInventoryParent(e.effectiveParent(baseKey, state)) {
					return true
				}
				amtKey := baseKey + "$_amount"
				amtVal, exists := state[amtKey]
				if exists {
					amount, _ := strconv.Atoi(amtVal)
					if amount > 0 {
						return true
					}
				}
			}
			_ = v
		}
	}

	return false
}

func (e *Engine) playerHasAmount(itemName string, requiredAmount int) bool {
	if strings.HasPrefix(itemName, "@") {
		if cn := e.canonicalObjectName(strings.TrimPrefix(itemName, "@")); cn != "" {
			itemName = "@" + cn
		}
	}
	suffixAmount := itemName + "$_amount"
	suffixLocation := itemName + "$_location"

	state := e.loadLocationState()

	// Nested possession: a preserved amount counts; a zeroed amount
	// (placed into a carried container) still counts as one.
	resolvedKey := e.getObjectStateKey(itemName)
	if e.objectInInventoryChain(resolvedKey, state) && !e.isCurrentPlayerInventoryParent(e.effectiveParent(resolvedKey, state)) {
		amount := 0
		if amtVal, ok := baseSuffixLookup(state, resolvedKey, "$_amount"); ok {
			amount, _ = strconv.Atoi(amtVal)
		}
		if amount >= requiredAmount || (amount == 0 && requiredAmount <= 1) {
			return true
		}
	}

	for k, v := range state {
		if strings.HasSuffix(k, suffixAmount) {
			amount, _ := strconv.Atoi(v)
			if amount >= requiredAmount {
				baseKey := strings.TrimSuffix(k, "$_amount")
				if e.objectInInventoryChain(baseKey, state) {
					return true
				}
			}
		} else if strings.HasSuffix(k, suffixLocation) {
			baseKey := strings.TrimSuffix(k, "$_location")
			if e.objectInInventoryChain(baseKey, state) {
				amtKey := baseKey + "$_amount"
				amtVal, exists := state[amtKey]
				if exists {
					amount, _ := strconv.Atoi(amtVal)
					if amount >= requiredAmount {
						return true
					}
				}
			}
		}
	}

	return false
}

// getInventoryObjectCanonicalName returns the canonical name (including case) of an object in inventory
func (e *Engine) getInventoryObjectCanonicalName(itemName string) string {
	if strings.HasPrefix(itemName, "@") {
		if cn := e.canonicalObjectName(strings.TrimPrefix(itemName, "@")); cn != "" {
			itemName = "@" + cn
		}
	}
	suffixAmount := itemName + "$_amount"
	suffixLocation := itemName + "$_location"

	state := e.loadLocationState()

	for k, v := range state {
		kLower := strings.ToLower(k)
		suffixAmountLower := strings.ToLower(suffixAmount)
		suffixLocationLower := strings.ToLower(suffixLocation)

		if strings.HasSuffix(kLower, suffixAmountLower) {
			amount, _ := strconv.Atoi(v)
			if amount > 0 {
				idx := strings.LastIndex(kLower, "$_amount")
				if idx == -1 {
					continue
				}
				baseKey := k[:idx]
				if e.objectInInventoryChain(baseKey, state) {
					parts := strings.Split(baseKey, "@")
					if len(parts) >= 2 {
						return parts[len(parts)-1]
					}
					return baseKey
				}
			}
		} else if strings.HasSuffix(kLower, suffixLocationLower) {
			idx := strings.LastIndex(kLower, "$_location")
			if idx == -1 {
				continue
			}
			baseKey := k[:idx]
			if e.objectInInventoryChain(baseKey, state) {
				parts := strings.Split(baseKey, "@")
				if len(parts) >= 2 {
					return parts[len(parts)-1]
				}
				return baseKey
			}
		}
	}
	return itemName
}

/*
	func addSubAbstraction(add bool) {
		key := stackPopNumber()
		// stackPopInteger now returns int directly
		addValue := stackPopNumber()

		currentValueStr, ok := readKeyValue(getCurrentFilePath(), key)
		if !ok {
			i18nError(ErrorVariableDoesNotExist, key)
			return
		}
		currentValue, err := strconv.Atoi(currentValueStr)
		if err != nil {
			i18nError(ErrorNotANumber, currentValueStr)
			return
		}

		newValue := strconv.Itoa(currentValue + addValue)
		if !add {
			newValue = strconv.Itoa(currentValue - addValue)
		}

		writeKeyValue(getCurrentFilePath(), key, newValue)
	}
*/
func (e *Engine) getObjectStateKey(itemName string) string {
	// Determines the state key prefix for an object (e.g., @key or #room@box)
	// Does NOT append $_location or $_amount

	objName := strings.TrimPrefix(itemName, "@")
	if strings.EqualFold(objName, "_player") {
		return defaultPlayerBase
	}
	if cn := e.canonicalObjectName(objName); cn != "" {
		objName = cn
		itemName = "@" + cn
	}
	globalPath := filepath.Join(e.getGameFolderPath(), "objects", objName+".if")

	if e.GameFileExists(globalPath) {
		// Global: @key
		return itemName
	}

	// Local: #room@box
	// Try to find existing key in state file to know the "source" room
	// We look for any key ending in `@box$_location` or `@box$_amount`
	// Actually, `itemName` might be `@box`.
	// Suffix to search: `itemName` + "$_location"
	suffix := itemName + "$_location"
	state := e.loadLocationState()
	for k := range state {
		if strings.HasSuffix(k, suffix) {
			// k is #room@box$_location
			// Remove suffix to get #room@box
			return strings.TrimSuffix(k, "$_location")
		}
	}

	// If not found in state, check current room first, then all rooms
	if e.CurrentRoomName() != "" {
		if curRoom, ok := e.loadRoomAbstraction(e.CurrentRoomName(), false); ok {
			for _, obj := range curRoom.Objects {
				if strings.EqualFold(strings.TrimPrefix(obj.Name, "@"), objName) {
					return "#" + extractRoomName(e.CurrentRoomName()) + itemName
				}
			}
		}
	}
	for _, rName := range e.getAllRoomNames() {
		roomRef := "#" + rName
		if rAbs, ok := e.loadRoomAbstraction(roomRef, false); ok {
			for _, obj := range rAbs.Objects {
				if strings.EqualFold(strings.TrimPrefix(obj.Name, "@"), objName) {
					return roomRef + itemName
				}
			}
		}
	}

	if obj, _, ok := e.loadGlobalObjectDef(objName); ok {
		return "@" + strings.TrimPrefix(obj.Name, "@")
	}

	// Fallback to current room
	roomName := extractRoomName(e.CurrentRoomName())
	return "#" + roomName + itemName
}

// objectStateVarDefault returns the implicit default for an object state
// system variable when no state value or authored variable exists yet.
// This matches the compiled targets' object state defaults.
func (e *Engine) objectStateVarDefault(baseKey, varName string) (string, bool) {
	switch strings.ToLower(varName) {
	case "_amount":
		return "0", true
	case "_location":
		baseKey = normalizeObjectBaseKey(baseKey)
		if strings.EqualFold(baseKey, defaultPlayerBase) {
			return e.resolveStartRoom(), true
		}
		if strings.HasPrefix(baseKey, "#") && strings.Contains(baseKey, "@") {
			return baseKey[:strings.LastIndex(baseKey, "@")], true
		}
		return "#_hidden", true
	}
	return "", false
}

func (e *Engine) updateInventory(itemName string, change int) {
	// Canonicalize: trust itemName has @ per user
	baseKey := e.getObjectStateKey(itemName)
	amountKey := baseKey + "$_amount"
	locationKey := baseKey + "$_location"

	// Shared @* unique object in MUD mode: stored exclusively in WorldStore
	// with qualified @_player:<user> holder pointer and max amount 1.
	if store := e.sharedStore(); store != nil && e.isSharedObjectBase(baseKey) {
		if e.CurrentUser() == "" {
			e.i18nError(ErrorNotLoggedIn)
			return
		}
		state := e.loadLocationState()
		holder := e.objectHolderUser(baseKey, state)
		if change > 0 {
			if holder != "" && !strings.EqualFold(holder, e.CurrentUser()) {
				return
			}
			store.WriteSharedKeyValue(amountKey, "1")
			store.WriteSharedKeyValue(locationKey, e.activePlayerInventoryKey(true))
			return
		}
		if change < 0 {
			if holder == "" || !strings.EqualFold(holder, e.CurrentUser()) {
				return
			}
			store.WriteSharedKeyValue(amountKey, "0")
		}
		return
	}

	statePath := e.getCurrentFilePath()

	// Read current amount
	val, ok := e.readKeyValue(statePath, amountKey)
	currentVal := 0
	if ok {
		var err error
		currentVal, err = strconv.Atoi(val)
		if err != nil {
			currentVal = 0
		}
	} else if change < 0 && e.isCurrentPlayerInventoryParent(e.effectiveParent(baseKey, e.loadLocationState())) {
		// Authored $ _location @_player / object_move without explicit $_amount starts at 1
		currentVal = 1
	}

	newVal := currentVal + change
	if newVal < 0 {
		newVal = 0
	}

	// Write new amount
	e.writeKeyValue(statePath, amountKey, strconv.Itoa(newVal))

	// Manage location
	if change > 0 {
		// Taking item: Set location to active player object
		e.writeKeyValue(statePath, locationKey, e.activePlayerInventoryKey(false))
	}
}

func (e *Engine) updateObjectLocation(itemName string, location string) {
	// Use helper to find the key
	baseKey := e.getObjectStateKey(itemName)
	locationKey := baseKey + "$_location"
	if strings.HasPrefix(location, "@") {
		location = e.canonicalParentValue(location, baseKey)
	}
	e.writeStateKey(locationKey, location)
}

func (e *Engine) executeScriptWord(token Token) {
	// Track token position for error reporting
	e.setParseFileToken(token)

	word := token.Value

	// Check for range operator: 0-9..0-9
	// Regex: ^[0-9]+\.\.[0-9]+$
	if strings.Contains(word, "..") {
		parts := strings.Split(word, "..")
		if len(parts) == 2 {
			start, err1 := strconv.Atoi(parts[0])
			end, err2 := strconv.Atoi(parts[1])
			if err1 == nil && err2 == nil {
				// It is a valid range!
				// We push range in REVERSE order because the stack popping logic (append) will reverse it back.
				// Range 1..3 -> Push 3, 2, 1 -> Stack [..., 1, 2, 3] (Top 1) -> Pop 1, 2, 3 -> Values [1, 2, 3]

				startVal := start
				endVal := end
				step := 1
				if start > end {
					step = -1
				}

				// Loop logic:
				// If 1..3 (step 1). We want sequence 1, 2, 3.
				// Reverse it: 3, 2, 1.
				// Push 3, Push 2, Push 1.

				// We iterate backwards through the generated sequence.
				// Sequence count: abs(end-start) + 1.

				count := (endVal - startVal) * step
				if count < 0 {
					// should be positive diff if step is correct
					count = (startVal - endVal)
				} else {
					count = (endVal - startVal)
				}
				// Correction: if start=3, end=1. step=-1.
				// diff = 1-3 = -2. abs = 2. count = 2? No, 3 numbers (3, 2, 1).
				// count = |end - start| + 1.

				numItems := 0
				if start <= end {
					numItems = end - start + 1
				} else {
					numItems = start - end + 1
				}

				// Generate slice then iterate reverse?
				// Or calculate?
				// If 1..3. Sequence: 1, 2, 3.
				// Reverse: 3, 2, 1.
				// i goes from endVal down to startVal?
				// If 3..1. Sequence: 3, 2, 1.
				// Reverse: 1, 2, 3.

				// Let's generate the sequence first then push reverse.
				seq := []int{}
				curr := start
				for k := 0; k < numItems; k++ {
					seq = append(seq, curr)
					if start < end {
						curr++
					} else {
						curr--
					}
				}

				// Push in reverse
				for k := len(seq) - 1; k >= 0; k-- {
					e.stackPushInteger(seq[k])
				}
				return
			}
		}
	}

	if isWordReference(word) {
		e.stackPush(e.canonicalizeWordRefForPush(word))
		return
	}

	if isValueOrReference(word) {
		e.stackPush(word)
		return
	}

	// Explicit custom word call (^name, ^^name, #room^name, @obj^name, @@obj^name, #room@obj^name)
	if pt, ok := parseWordCallTarget(word); ok {
		if res, found := e.resolveParsedWordTarget(pt); found {
			e.executeResolvedCustomWord(res)
			return
		}
		e.i18nError(ErrorWordNotFound, word)
		return
	}

	// Check if word is registered in the built-in words map
	if handler, ok := e.Words[word]; ok {
		handler(e)
		return
	}

	// Fallback: custom ^ word in scope (Local Object -> < parent -> Room -> Global words.if / words/*.if)
	if res, found := e.resolveBubbleWord(word); found {
		e.executeResolvedCustomWord(res)
		return
	}

	e.i18nError(ErrorWordNotFound, word)
}

func (e *Engine) resolveValue(val string) string {
	// Check temp variables first (&var)
	if isTempVariableReference(val) {
		varName := val[1:] // Strip & prefix
		if resolved, ok := e.TempVariables[varName]; ok {
			return resolved
		}
		e.i18nError(ErrorVariableDoesNotExist, val)
		return "ERROR"
	}

	isVar := isVariableReference(val)

	if isVar {
		// fullPath := e.resolveVariablePath(val)
		resolved, ok := e.getVariable(val)
		if !ok {
			e.i18nError(ErrorVariableDoesNotExist, val)
			return "ERROR"
		}
		return resolved
	}
	return val
}

// resolveProtocolTokens expands variable references embedded inside
// <#...#> protocol spans (e.g. "<# state $cash $day #>") so payloads can
// travel inside the tag as one unit. Only the reference spans are replaced;
// all other bytes (spacing, literals, quoted strings) are preserved, so
// untouched tags pass through verbatim.
func (e *Engine) resolveProtocolTokens(s string) string {
	if !strings.Contains(s, ProtocolStart) {
		return s
	}
	var b strings.Builder
	rest := s
	for {
		start := strings.Index(rest, ProtocolStart)
		if start == -1 {
			b.WriteString(rest)
			break
		}
		relEnd := strings.Index(rest[start:], ProtocolEnd)
		if relEnd == -1 {
			b.WriteString(rest)
			break
		}
		end := start + relEnd + len(ProtocolEnd)
		b.WriteString(rest[:start])
		b.WriteString(e.expandProtocolSpan(rest[start:end]))
		rest = rest[end:]
	}
	return b.String()
}

// resolveTextToken resolves one token of a printed text line: protocol tokens
// get their embedded variables expanded in place, everything else resolves
// through the normal variable-reference path.
func (e *Engine) resolveTextToken(val string) string {
	if strings.HasPrefix(val, ProtocolStart) && strings.HasSuffix(val, ProtocolEnd) {
		return e.resolveProtocolTokens(val)
	}
	return e.resolveValue(val)
}

// expandProtocolSpan resolves each variable-reference sub-token inside one
// <#...#> span, preserving the span's original spacing and literals.
func (e *Engine) expandProtocolSpan(span string) string {
	inner := span[len(ProtocolStart) : len(span)-len(ProtocolEnd)]
	var b strings.Builder
	b.WriteString(ProtocolStart)
	last := 0
	for _, m := range lex.Scan(inner, lex.Options{}) {
		b.WriteString(inner[last:m.Start])
		// Mirror printFormattedLine: unquote only values resolved from variables,
		// preserving literal quoted arguments inside protocol tags.
		raw := inner[m.Start:m.End]
		val := e.resolveValue(raw)
		if val != raw && isString(val) {
			if unquoted, err := strconv.Unquote(val); err == nil {
				val = unquoted
			}
		}
		b.WriteString(val)
		last = m.End
	}
	b.WriteString(inner[last:])
	b.WriteString(ProtocolEnd)
	return b.String()
}

// canonicalizeObjectVarRef rewrites the object segment of a variable
// reference (@obj$var, @@obj$var, #room@obj$var) to the canonical primary
// name when obj is a stacked-@ alias. Other forms are returned unchanged.
func (e *Engine) canonicalizeObjectVarRef(name string) string {
	dollar := strings.Index(name, "$")
	if dollar <= 0 {
		return name
	}
	at := strings.LastIndex(name[:dollar], "@")
	if at < 0 {
		return name
	}
	objPart := name[at+1 : dollar]
	if cn := e.canonicalObjectName(objPart); cn != "" && !strings.EqualFold(cn, objPart) {
		return name[:at+1] + cn + name[dollar:]
	}
	return name
}

func (e *Engine) ResolveVariablePathWithContext(name, roomName, objectName string) string {
	name = e.canonicalizeObjectVarRef(name)
	// Handle already fully-qualified paths - return as-is
	if strings.HasPrefix(name, "$$") || strings.HasPrefix(name, "@@") || strings.HasPrefix(name, "#") {
		return name
	}

	// Handle @obj$var - qualify with room if object is local
	if strings.HasPrefix(name, "@") && strings.Contains(name, "$") {
		if roomName != "" {
			parts := strings.Split(name, "$")
			objName := parts[0][1:] // remove @

			// Check if object exists in the room
			// We load the room abstraction but disable conditional parsing to avoid loops
			room, ok := e.loadRoomAbstraction(roomName, false)
			if ok {
				for _, obj := range room.Objects {
					if objectMatchesRef(obj, objName) {
						// Found local object (canonicalize alias -> primary name)
						cleanRoomName := extractRoomName(roomName)
						return "#" + cleanRoomName + "@" + strings.TrimPrefix(obj.Name, "@") + "$" + parts[1]
					}
				}
			}
		}
		return name
	}

	// Handle simple variable names like $var
	if strings.HasPrefix(name, "$") {
		varName := name[1:] // Remove the $

		// If we're in an object context, qualify as #room@object$var
		if objectName != "" && roomName != "" {
			cleanRoomName := extractRoomName(roomName)
			return "#" + cleanRoomName + "@" + objectName + "$" + varName
		}

		// If we're in a room context (but not object), qualify as #room$var
		if roomName != "" {
			cleanRoomName := extractRoomName(roomName)
			return "#" + cleanRoomName + "$" + varName
		}

		// Otherwise, it's a global variable, return as-is
		return name
	}

	// For anything else, return as-is
	return name
}

func (e *Engine) loadGlobalObjectDef(objName string) (object, string, bool) {
	cleanName := strings.TrimPrefix(objName, "@")
	if cleanName == "" {
		return object{}, "", false
	}

	var foundObj object
	var foundPath string
	found := false

	expectedFile := strings.ReplaceAll(cleanName, " ", "_") + ".if"
	e.FindDefinition("objects", cleanName, func(content string, path string) bool {
		abs, ok := e.loadFileAbstraction(content, "", false)
		if !ok {
			return false
		}
		for _, obj := range abs.Objects {
			if objectMatchesRef(obj, cleanName) {
				foundObj = obj
				foundPath = path
				found = true
				return true
			}
		}
		if len(abs.Objects) == 1 && strings.EqualFold(filepath.Base(path), expectedFile) {
			foundObj = abs.Objects[0]
			foundPath = path
			found = true
			return true
		}
		return false
	})

	return foundObj, foundPath, found
}

func (e *Engine) getLocalObjectInRoom(roomName, objName string) (object, bool) {
	if roomName == "" || objName == "" {
		return object{}, false
	}
	cleanName := strings.TrimPrefix(objName, "@")
	room, ok := e.loadRoomAbstraction(roomName, false)
	if !ok {
		return object{}, false
	}
	for _, obj := range room.Objects {
		if objectMatchesRef(obj, cleanName) {
			return obj, true
		}
	}
	return object{}, false
}

func (e *Engine) readGlobalObjectState(statePath, objName, varName string) (string, bool) {
	clean := strings.TrimPrefix(objName, "@")
	if clean == "" {
		return "", false
	}
	if val, ok := e.readStateKey("@" + clean + "$" + varName); ok {
		return val, true
	}
	if val, ok := e.readStateKey("@@" + clean + "$" + varName); ok {
		return val, true
	}
	return "", false
}

func (e *Engine) getInheritedObjectVariable(parentName, varName, statePath string) (string, bool) {
	visited := make(map[string]bool)
	curr := strings.TrimPrefix(parentName, "@")
	for depth := 0; curr != "" && depth < 32; depth++ {
		low := strings.ToLower(curr)
		if visited[low] {
			break
		}
		visited[low] = true

		if val, ok := e.readGlobalObjectState(statePath, curr, varName); ok {
			return val, true
		}
		parentObj, _, ok := e.loadGlobalObjectDef(curr)
		if !ok {
			break
		}
		canonName := strings.TrimPrefix(parentObj.Name, "@")
		if canonName != "" && !strings.EqualFold(canonName, curr) {
			if val, ok := e.readGlobalObjectState(statePath, canonName, varName); ok {
				return val, true
			}
		}
		if val, ok := parentObj.Variables[varName]; ok {
			return val, true
		}
		curr, _ = effectiveObjectParent(parentObj.Name, parentObj.Parent)
	}
	return "", false
}

func (e *Engine) getInheritedObjectVariableFrom(obj object, varName, statePath string) (string, bool) {
	parentName, _ := effectiveObjectParent(obj.Name, obj.Parent)
	if parentName == "" {
		return "", false
	}
	return e.getInheritedObjectVariable(parentName, varName, statePath)
}

func (e *Engine) hasInheritedObjectVariableFrom(obj object, varName, statePath string) bool {
	_, ok := e.getInheritedObjectVariableFrom(obj, varName, statePath)
	return ok
}

func (e *Engine) ResolveVariableWritePath(name string) (string, bool) {
	if strings.HasPrefix(name, "$_") || strings.Contains(name, "$_") {
		return name, true
	}
	if strings.HasPrefix(name, "&") {
		return name, true
	}

	statePath := e.getCurrentFilePath()

	// Explicit Global ($$var)
	if strings.HasPrefix(name, "$$") {
		varName := name[2:]
		if _, ok := e.readStateKey("$$" + varName); ok {
			return "$$" + varName, true
		}
		if _, ok := e.readStateKey("$" + varName); ok {
			return "$$" + varName, true
		}
		if _, ok := e.GetConfigOk(varName); ok {
			return "$$" + varName, true
		}
		if e.hasGlobalVariableDef(varName) {
			return "$$" + varName, true
		}
		return "", false
	}

	// Explicit Global Object (@@obj$var)
	if strings.HasPrefix(name, "@@") && strings.Contains(name, "$") {
		parts := strings.SplitN(name[2:], "$", 2)
		objName, varName := parts[0], parts[1]
		if globalObj, _, ok := e.loadGlobalObjectDef(objName); ok {
			if canon := strings.TrimPrefix(globalObj.Name, "@"); canon != "" {
				objName = canon
			}
			key := "@" + objName + "$" + varName
			if _, ok := e.readGlobalObjectState(statePath, objName, varName); ok {
				return key, true
			}
			if _, exists := globalObj.Variables[varName]; exists {
				return key, true
			}
			if e.hasInheritedObjectVariableFrom(globalObj, varName, statePath) {
				return key, true
			}
		} else if _, ok := e.readGlobalObjectState(statePath, objName, varName); ok {
			return "@" + objName + "$" + varName, true
		}
		return "", false
	}

	// Explicit Room or Room Object (#room$var or #room@obj$var)
	if strings.HasPrefix(name, "#") && strings.Contains(name, "$") {
		parts := strings.SplitN(name, "$", 2)
		path, varName := parts[0], parts[1]
		if strings.Contains(path, "@") {
			subParts := strings.SplitN(path, "@", 2)
			roomRef := "#" + subParts[0][1:]
			cleanRoom := extractRoomName(roomRef)
			objName := subParts[1]
			if localObj, ok := e.getLocalObjectInRoom(roomRef, objName); ok {
				canonObj := strings.TrimPrefix(localObj.Name, "@")
				if canonObj == "" {
					canonObj = objName
				}
				localObjKey := "#" + cleanRoom + "@" + canonObj + "$" + varName
				if _, ok := e.readStateKey(localObjKey); ok {
					return localObjKey, true
				}
				if _, exists := localObj.Variables[varName]; exists {
					return localObjKey, true
				}
				if e.hasInheritedObjectVariableFrom(localObj, varName, statePath) {
					return localObjKey, true
				}
				return "", false
			}
			if _, ok := e.readStateKey(name); ok {
				return name, true
			}
			return "", false
		}
		cleanRoom := extractRoomName(path)
		roomKey := "#" + cleanRoom + "$" + varName
		if _, ok := e.readStateKey(roomKey); ok {
			return roomKey, true
		}
		if room, ok := e.loadRoomAbstraction(path, false); ok {
			if _, exists := room.Variables[varName]; exists {
				return roomKey, true
			}
		}
		return "", false
	}

	// Object Reference (@obj$var)
	if strings.HasPrefix(name, "@") && strings.Contains(name, "$") {
		parts := strings.SplitN(name[1:], "$", 2)
		objName, varName := parts[0], parts[1]
		roomName := e.CurrentRoomName()
		if roomName != "" {
			if localObj, ok := e.getLocalObjectInRoom(roomName, objName); ok {
				cleanRoom := extractRoomName(roomName)
				canonObj := strings.TrimPrefix(localObj.Name, "@")
				if canonObj == "" {
					canonObj = objName
				}
				localObjKey := "#" + cleanRoom + "@" + canonObj + "$" + varName
				if _, ok := e.readStateKey(localObjKey); ok {
					return localObjKey, true
				}
				if _, exists := localObj.Variables[varName]; exists {
					return localObjKey, true
				}
				if e.hasInheritedObjectVariableFrom(localObj, varName, statePath) {
					return localObjKey, true
				}
				return "", false
			}
		}
		if globalObj, _, ok := e.loadGlobalObjectDef(objName); ok {
			canonObj := strings.TrimPrefix(globalObj.Name, "@")
			if canonObj == "" {
				canonObj = objName
			}
			globalObjKey := "@" + canonObj + "$" + varName
			if _, ok := e.readGlobalObjectState(statePath, canonObj, varName); ok {
				return globalObjKey, true
			}
			if _, exists := globalObj.Variables[varName]; exists {
				return globalObjKey, true
			}
			if e.hasInheritedObjectVariableFrom(globalObj, varName, statePath) {
				return globalObjKey, true
			}
			return "", false
		}
		if _, ok := e.readGlobalObjectState(statePath, objName, varName); ok {
			return "@" + objName + "$" + varName, true
		}
		return "", false
	}

	if !strings.HasPrefix(name, "$") {
		return "", false
	}

	varName := name[1:]
	roomName := e.CurrentRoomName()
	objectName := e.CurrentObjectName

	// 1. Local Object Scope (#room@obj$var)
	if roomName != "" && objectName != "" {
		cleanRoomName := extractRoomName(roomName)
		cleanObjName := strings.TrimPrefix(objectName, "@")
		localObjKey := "#" + cleanRoomName + "@" + cleanObjName + "$" + varName
		if _, ok := e.readStateKey(localObjKey); ok {
			return localObjKey, true
		}
		if cleanObjName != objectName {
			altKey := "#" + cleanRoomName + "@" + objectName + "$" + varName
			if _, ok := e.readStateKey(altKey); ok {
				return altKey, true
			}
		}
		if localObj, ok := e.getLocalObjectInRoom(roomName, cleanObjName); ok {
			canonObj := strings.TrimPrefix(localObj.Name, "@")
			if canonObj != "" {
				localObjKey = "#" + cleanRoomName + "@" + canonObj + "$" + varName
				if _, ok := e.readStateKey(localObjKey); ok {
					return localObjKey, true
				}
			}
			if _, exists := localObj.Variables[varName]; exists {
				return localObjKey, true
			}
			if e.hasInheritedObjectVariableFrom(localObj, varName, statePath) {
				return localObjKey, true
			}
		}
	}

	// 2. Room Scope (#room$var)
	if roomName != "" {
		cleanRoomName := extractRoomName(roomName)
		roomKey := "#" + cleanRoomName + "$" + varName
		if _, ok := e.readStateKey(roomKey); ok {
			return roomKey, true
		}
		if room, ok := e.loadRoomAbstraction(roomName, false); ok {
			if _, exists := room.Variables[varName]; exists {
				return roomKey, true
			}
		}
	}

	// 3. Global Object Scope (@obj$var)
	if objectName != "" {
		objName := strings.TrimPrefix(objectName, "@")
		globalObjKey := "@" + objName + "$" + varName
		if _, ok := e.readGlobalObjectState(statePath, objName, varName); ok {
			return globalObjKey, true
		}
		if globalObj, _, ok := e.loadGlobalObjectDef(objName); ok {
			if canon := strings.TrimPrefix(globalObj.Name, "@"); canon != "" {
				objName = canon
				globalObjKey = "@" + objName + "$" + varName
			}
			if _, ok := e.readGlobalObjectState(statePath, objName, varName); ok {
				return globalObjKey, true
			}
			if _, exists := globalObj.Variables[varName]; exists {
				return globalObjKey, true
			}
			if e.hasInheritedObjectVariableFrom(globalObj, varName, statePath) {
				return globalObjKey, true
			}
		}
	}

	// 4. Global Scope ($$var / variables.if / config.if)
	if _, ok := e.readStateKey("$$" + varName); ok {
		return "$$" + varName, true
	}
	if _, ok := e.readStateKey("$" + varName); ok {
		return "$$" + varName, true
	}
	if _, ok := e.GetConfigOk(varName); ok {
		return "$$" + varName, true
	}
	if e.hasGlobalVariableDef(varName) {
		return "$$" + varName, true
	}

	// Persistent variables must be declared before they can be written.
	return "", false
}

func (e *Engine) resolveVariablePath(name string) string {
	// Temp variables have no path qualification
	if strings.HasPrefix(name, "&") {
		return name
	}
	return e.ResolveVariablePathWithContext(name, e.CurrentRoomName(), e.CurrentObjectName)
}

// extractRoomName extracts the room name
// It simply removes the # prefix if present, as all room contexts should be references
func extractRoomName(ref string) string {
	return strings.TrimPrefix(ref, "#")
}

func (e *Engine) getVariable(variableName string) (string, bool) {
	// Don't call resolveVariablePath for the entire function - we want bubble-up behavior for reads
	// But we DO need to check state.if for both the original name AND the qualified name
	// because set uses qualified paths

	if resolved, ok := e.resolveNameVariable(variableName); ok {
		return resolved, true
	}

	// Special System Variables
	if variableName == "$_mud" {
		if e.MudMode {
			return "true", true
		}
		return "false", true
	}
	if variableName == "$_player" || variableName == "$$_player" {
		return e.activePlayerAuthorRef(), true
	}
	if variableName == "$_player_name" || variableName == "$$_player_name" {
		return strconv.Quote(e.activePlayerDisplayName()), true
	}
	if variableName == "$_mud_user" || variableName == "$$_mud_user" {
		if e.MudMode {
			return strconv.Quote(e.CurrentUser()), true
		}
		return `""`, true
	}
	if variableName == "$_go" {
		if e.MudMode {
			return "false", true
		}
		return "true", true
	}
	if variableName == "$_js" || variableName == "$_c" || variableName == "$_z" || variableName == "$_glulx" || variableName == "$_php" {
		return "false", true
	}
	if variableName == "$_input" {
		return strconv.Quote(e.LastInput), true
	}
	if variableName == "$_object" {
		if e.CurrentObjectName == "" {
			return "", false
		}
		return "@" + strings.TrimPrefix(e.CurrentObjectName, "@"), true
	}
	if variableName == "$_focus" {
		if val, ok := e.readKeyValue(e.getCurrentFilePath(), "$_focus"); ok {
			return val, true
		}
		return `""`, true
	}
	if variableName == "$_ai_mode" || variableName == "$$_ai_mode" {
		return strconv.Quote(string(e.EffectiveAIMode())), true
	}

	variableName = e.canonicalizeObjectVarRef(variableName)

	// 0. Check command variables (highest priority)
	if e.CurrentCommandVariables != nil {
		// Check if the variable is in the command variables
		// The command variables are stored without the $ prefix
		// But the variableName passed here might have it (or might not if it was stripped before)
		// Usually getVariable is called with "$var" or "var" (from resolveValue)
		// Let's handle both cases
		checkName := variableName
		if strings.HasPrefix(variableName, "$") {
			checkName = variableName[1:]
		}
		if val, ok := e.CurrentCommandVariables[checkName]; ok {
			return val, true
		}
	}

	// 0.5 Check Iterator Loop Variables (%var)
	// 0.5 Check Iterator Loop Variables (Shadowing behavior)
	// Check if the variable is defined in any active loop
	// We search from top to bottom (most inner loop first)
	// Loop variables are stored WITHOUT % or $ prefix in the LoopState (e.g. "i")
	// The variableName passed here usually has NO prefix (if called from resolveValue for "val")
	// OR has $ prefix if passed as "$val".
	// But getVariable handles raw names mostly? No, resolveValue passes token.Value.
	// resolveValue: if starts with $, call getVariable(token.Value).
	// So variableName passed here IS "$val".

	// We need to strip $ prefix to compare with loop var name
	checkLoopVarName := variableName
	if strings.HasPrefix(variableName, "$") {
		checkLoopVarName = variableName[1:]
	}

	for i := len(e.LoopStateStack) - 1; i >= 0; i-- {
		state := e.LoopStateStack[i]
		if state.VariableName == checkLoopVarName {
			if state.Index >= 0 && state.Index < len(state.Values) {
				return state.Values[state.Index], true
			}
		}
	}

	// 1 & 2. Scope resolution by prefix
	statePath := e.getCurrentFilePath()

	// Explicit Global variable ($$var) -> saved state ($$var / $var), then config & variables.if
	if strings.HasPrefix(variableName, "$$") {
		varName := variableName[2:]
		if value, ok := e.readStateKey(variableName); ok {
			return value, true
		}
		if value, ok := e.readStateKey("$" + varName); ok {
			return value, true
		}
		if val, ok := e.GetConfigOk(varName); ok {
			return val, true
		}
		if e.hasGlobalVariableDef(varName) {
			return e.readVariableFromFile(filepath.Join(e.getGameFolderPath(), "variables.if"), varName)
		}
		if val, ok := ir.ScriptConfigDefault(varName); ok {
			return val, true
		}
		value, ok := e.readVariableFromFile(filepath.Join(e.getGameFolderPath(), "variables.if"), varName)
		return value, ok
	}

	// Bare Variable ($var) -> Bubble Up: Local Object -> Room -> Global Object -> Global
	if strings.HasPrefix(variableName, "$") {
		varName := variableName[1:]
		roomName := e.CurrentRoomName()
		objNameCtx := e.CurrentObjectName
		cleanObjName := strings.TrimPrefix(objNameCtx, "@")

		// 2.1 Check Local Object Scope (if in room & object)
		if roomName != "" && objNameCtx != "" {
			cleanRoomName := extractRoomName(roomName)
			localObjKey := "#" + cleanRoomName + "@" + objNameCtx + "$" + varName
			if val, ok := e.readStateKey(localObjKey); ok {
				return val, true
			}
			if cleanObjName != objNameCtx {
				altKey := "#" + cleanRoomName + "@" + cleanObjName + "$" + varName
				if val, ok := e.readStateKey(altKey); ok {
					return val, true
				}
			}
			if localObj, ok := e.getLocalObjectInRoom(roomName, cleanObjName); ok {
				canonObjName := strings.TrimPrefix(localObj.Name, "@")
				if canonObjName != "" && canonObjName != objNameCtx && canonObjName != cleanObjName {
					canonKey := "#" + cleanRoomName + "@" + canonObjName + "$" + varName
					if val, ok := e.readStateKey(canonKey); ok {
						return val, true
					}
				}
				if val, ok := localObj.Variables[varName]; ok {
					return val, true
				}
				if val, ok := e.getInheritedObjectVariableFrom(localObj, varName, statePath); ok {
					return val, true
				}
				baseKey := "#" + cleanRoomName + "@" + strings.TrimPrefix(localObj.Name, "@")
				if val, ok := e.objectStateVarDefault(baseKey, varName); ok {
					return val, true
				}
			}
		}

		// 2.2 Check Room Scope (if in room)
		if roomName != "" {
			cleanRoomName := extractRoomName(roomName)
			roomKey := "#" + cleanRoomName + "$" + varName
			if val, ok := e.readStateKey(roomKey); ok {
				return val, true
			}
			if room, ok := e.loadRoomAbstraction(roomName, false); ok {
				if val, ok := room.Variables[varName]; ok {
					return val, true
				}
			}
		}

		// 2.2.5 Check Global Object Scope (if in object)
		if objNameCtx != "" {
			if val, ok := e.readGlobalObjectState(statePath, cleanObjName, varName); ok {
				return val, true
			}
			if globalObj, _, ok := e.loadGlobalObjectDef(cleanObjName); ok {
				canonObjName := strings.TrimPrefix(globalObj.Name, "@")
				if canonObjName != "" && !strings.EqualFold(canonObjName, cleanObjName) {
					if val, ok := e.readGlobalObjectState(statePath, canonObjName, varName); ok {
						return val, true
					}
				}
				if val, ok := globalObj.Variables[varName]; ok {
					return val, true
				}
				if val, ok := e.getInheritedObjectVariableFrom(globalObj, varName, statePath); ok {
					return val, true
				}
				if val, ok := e.objectStateVarDefault("@"+strings.TrimPrefix(globalObj.Name, "@"), varName); ok {
					return val, true
				}
			}
			if val, ok := e.objectStateVarDefault("#"+extractRoomName(roomName)+"@"+cleanObjName, varName); ok {
				return val, true
			}
		}

		// 2.3 Check Global Scope (saved $$var / $var, then config & variables.if)
		if val, ok := e.readStateKey("$$" + varName); ok {
			return val, true
		}
		if val, ok := e.readStateKey(variableName); ok {
			return val, true
		}
		if val, ok := e.GetConfigOk(varName); ok {
			return val, true
		}
		if e.hasGlobalVariableDef(varName) {
			return e.readVariableFromFile(filepath.Join(e.getGameFolderPath(), "variables.if"), varName)
		}
		if val, ok := ir.ScriptConfigDefault(varName); ok {
			return val, true
		}
		value, ok := e.readVariableFromFile(filepath.Join(e.getGameFolderPath(), "variables.if"), varName)
		return value, ok
	}

	// Case 3: Room variable (#room$var or #room@obj$var)
	if strings.HasPrefix(variableName, "#") {
		if value, ok := e.readStateKey(variableName); ok {
			return value, true
		}
		parts := strings.Split(variableName, "$")
		if len(parts) != 2 {
			return "", false
		}
		path := parts[0] // #room or #room@obj
		varName := parts[1]

		if strings.Contains(path, "@") {
			subParts := strings.Split(path, "@")
			if len(subParts) < 2 {
				return "", false
			}
			roomRef := "#" + subParts[0][1:]
			cleanRoom := extractRoomName(roomRef)
			objName := subParts[1]

			if localObj, ok := e.getLocalObjectInRoom(roomRef, objName); ok {
				canonObjName := strings.TrimPrefix(localObj.Name, "@")
				if canonObjName != "" && canonObjName != objName {
					if val, ok := e.readStateKey("#" + cleanRoom + "@" + canonObjName + "$" + varName); ok {
						return val, true
					}
				}
				if val, ok := localObj.Variables[varName]; ok {
					return val, true
				}
				if val, ok := e.getInheritedObjectVariableFrom(localObj, varName, statePath); ok {
					return val, true
				}
				if val, ok := e.objectStateVarDefault("#"+cleanRoom+"@"+canonObjName, varName); ok {
					return val, true
				}
			}
		} else {
			room, ok := e.loadRoomAbstraction(path, false)
			if !ok {
				return "", false
			}
			if val, ok := room.Variables[varName]; ok {
				return val, true
			}
		}
	}

	// Case 4: Explicit Global Object variable (@@obj$var)
	if strings.HasPrefix(variableName, "@@") {
		parts := strings.Split(variableName, "$")
		if len(parts) != 2 {
			return "", false
		}
		objName := parts[0][2:] // Skip @@
		varName := parts[1]

		if val, ok := e.readGlobalObjectState(statePath, objName, varName); ok {
			return val, true
		}
		globalObj, _, ok := e.loadGlobalObjectDef(objName)
		if !ok {
			return "", false
		}
		canonObjName := strings.TrimPrefix(globalObj.Name, "@")
		if canonObjName != "" && canonObjName != objName {
			if val, ok := e.readGlobalObjectState(statePath, canonObjName, varName); ok {
				return val, true
			}
		}
		if val, ok := globalObj.Variables[varName]; ok {
			return val, true
		}
		if val, ok := e.getInheritedObjectVariableFrom(globalObj, varName, statePath); ok {
			return val, true
		}
		if val, ok := e.objectStateVarDefault("@"+canonObjName, varName); ok {
			return val, true
		}
		return "", false
	}

	// Case 5: Object variable (@obj$var) - Bubble Up
	if strings.HasPrefix(variableName, "@") {
		parts := strings.Split(variableName, "$")
		if len(parts) != 2 {
			return "", false
		}
		objName := parts[0][1:]
		varName := parts[1]

		// 5.1 Check if object is in current room
		if curRoom := e.CurrentRoomName(); curRoom != "" {
			cleanRoom := extractRoomName(curRoom)
			if localObj, ok := e.getLocalObjectInRoom(curRoom, objName); ok {
				if val, ok := e.readStateKey("#" + cleanRoom + "@" + objName + "$" + varName); ok {
					return val, true
				}
				canonObjName := strings.TrimPrefix(localObj.Name, "@")
				if canonObjName != "" && canonObjName != objName {
					if val, ok := e.readStateKey("#" + cleanRoom + "@" + canonObjName + "$" + varName); ok {
						return val, true
					}
				}
				if val, ok := localObj.Variables[varName]; ok {
					return val, true
				}
				if val, ok := e.getInheritedObjectVariableFrom(localObj, varName, statePath); ok {
					return val, true
				}
				if val, ok := e.objectStateVarDefault("#"+cleanRoom+"@"+canonObjName, varName); ok {
					return val, true
				}
			}
		}

		// 5.2 Fallback: Check global objects
		if val, ok := e.readGlobalObjectState(statePath, objName, varName); ok {
			return val, true
		}
		globalObj, _, ok := e.loadGlobalObjectDef(objName)
		if !ok {
			return "", false
		}
		canonObjName := strings.TrimPrefix(globalObj.Name, "@")
		if canonObjName != "" && canonObjName != objName {
			if val, ok := e.readGlobalObjectState(statePath, canonObjName, varName); ok {
				return val, true
			}
		}
		if val, ok := globalObj.Variables[varName]; ok {
			return val, true
		}
		if val, ok := e.getInheritedObjectVariableFrom(globalObj, varName, statePath); ok {
			return val, true
		}
		if val, ok := e.objectStateVarDefault("@"+canonObjName, varName); ok {
			return val, true
		}
	}

	return "", false
}
