package engine

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Monotonic millisecond clock backing the time_ms word. Tests may replace
// clockNow to make elapsed-time calculations deterministic.
var (
	clockNow    = time.Now
	clockOrigin = clockNow()
)

func monotonicMillis() int64 {
	d := clockNow().Sub(clockOrigin)
	if d < 0 {
		return 0
	}
	return d.Milliseconds()
}

func (e *Engine) executeRoomLifecycle(roomRef, hookName string) {
	if roomRef == "" || strings.EqualFold(roomRef, "#_hidden") {
		return
	}
	roomData, ok := e.getRoom(roomRef)
	if !ok {
		return
	}
	room, ok := e.loadRoomAbstraction(roomRef, true)
	if !ok {
		return
	}
	roomPath := e.roomNameToRoomPath(roomRef)
	for _, w := range room.Words {
		if strings.EqualFold(w.Name, hookName) {
			section := getWordSectionByLine(roomData, w.Line)
			e.SetScriptContext(roomRef, "")
			e.pushParseFile(roomPath, w.Line+1)
			e.interpret(section)
			e.flowSignal = flowNone
			e.popParseFile()
			return
		}
	}
}

func (e *Engine) moveObjectTo(itemName, targetRoom string) {
	baseKey := e.getObjectStateKey(itemName)
	if !e.writeStateKey(baseKey+"$_location", targetRoom) {
		return
	}
	e.writeStateKey(baseKey+"$_amount", "0")
}

// registerWord registers a script word handler
func (e *Engine) registerWord(name string, handler WordHandler) {
	registerFunction(e.Words, name, handler)
}

func (e *Engine) RegisterWords() {
	// Game control words
	e.registerWord("goto", func(e *Engine) {
		roomRef := e.stackPopRoom() // Use typed pop for validation
		if roomRef == "" {
			return
		}
		if strings.EqualFold(roomRef, "#_hidden") {
			e.i18nError(ErrorRoomDoesNotExist, roomRef)
			return
		}

		// Verify target room exists before running _exit
		roomPath := e.roomNameToRoomPath(roomRef)
		_, err := e.readRoomFile(roomPath, isMainRoomRef(roomRef))
		if err != nil {
			e.i18nError(ErrorRoomDoesNotExist, roomPath)
			return
		}

		// Move active player object to target room and transition room context.
		activeBase := e.activePlayerBase()
		e.writeStateKey(activeBase+"$_location", roomRef)
		e.transitionToRoom(roomRef)
	})

	e.registerWord("look", func(e *Engine) {
		e.flushActiveLookFrames()
		e.renderCurrentRoomWithLook()
		e.printUsersInRoom()
	})

	e.registerWord("stack_clear", func(e *Engine) {
		e.clearStack()
	})

	e.registerWord("break", func(e *Engine) {
		e.flowSignal = flowBreak
	})

	e.registerWord("continue", func(e *Engine) {
		e.flowSignal = flowContinue
	})

	e.registerWord("return", func(e *Engine) {
		e.flowSignal = flowReturn
	})
	e.registerWord("call", func(e *Engine) {
		raw := e.stackPopVariableResolved()
		if isError(raw) {
			return
		}
		if raw == "" || raw == `""` {
			e.i18nError(ErrorInvalidWordRef, raw)
			return
		}
		pt, ok := parseWordRefTarget(raw)
		if !ok {
			e.i18nError(ErrorInvalidWordRef, raw)
			return
		}
		res, found := e.resolveParsedWordTarget(pt)
		if !found {
			e.i18nError(ErrorWordNotFound, raw)
			return
		}
		e.executeResolvedCustomWord(res)
	})
	e.registerWord("word_of", func(e *Engine) {
		target := e.stackPopVariableResolved()
		wordRef := e.stackPopVariableResolved()
		if isError(target) || isError(wordRef) {
			e.stackPush(`""`)
			return
		}
		e.stackPush(e.wordOfScope(target, wordRef))
	})

	e.registerWord("reset", func(e *Engine) {
		e.initNewGame()
	})

	e.registerWord("save", func(e *Engine) {
		saveName := ""
		if len(e.Stack) > 0 {
			raw := e.stackPopVariableResolved()
			if isString(raw) {
				if unquoted, err := strconv.Unquote(raw); err == nil {
					saveName = unquoted
				} else {
					saveName = raw
				}
			} else {
				saveName = raw
			}
		}
		e.saveGame(saveName)
	})

	e.registerWord("load", func(e *Engine) {
		saveName := ""
		if len(e.Stack) > 0 {
			raw := e.stackPopVariableResolved()
			if isString(raw) {
				if unquoted, err := strconv.Unquote(raw); err == nil {
					saveName = unquoted
				} else {
					saveName = raw
				}
			} else {
				saveName = raw
			}
		}

		if saveName == "" {
			e.i18nError(ErrorMissingArgument)
			return
		}

		e.loadGame(saveName)

		roomName, _ := e.readKeyValue(e.getCurrentFilePath(), "$_room")
		e.SetScriptContext(roomName, "")
		e.flushActiveLookFrames()
		ok := e.renderCurrentRoomWithLook()

		if !ok {
			e.i18nError(ErrorLoadingRoom)
		}
	})

	e.registerWord("quit", func(e *Engine) {
		e.quitOnce.Do(func() {
			e.Running = false
		})
	})

	// Programming words
	e.registerWord("stack", func(e *Engine) {
		e.i18n(Stack, e.Stack)
	})

	e.registerWord("dup", func(e *Engine) {
		if len(e.Stack) == 0 {
			e.i18nError(ErrorStackEmpty)
			return
		}
		e.stackPush(e.Stack[len(e.Stack)-1])
	})

	e.registerWord("drop", func(e *Engine) {
		e.stackPopRaw()
	})

	e.registerWord("swap", func(e *Engine) {
		if len(e.Stack) < 2 {
			e.i18nError(ErrorStackEmpty)
			return
		}
		a := e.stackPopRaw()
		b := e.stackPopRaw()
		e.stackPush(a)
		e.stackPush(b)
	})

	e.registerWord("over", func(e *Engine) {
		if len(e.Stack) < 2 {
			e.i18nError(ErrorStackEmpty)
			return
		}
		e.stackPush(e.Stack[len(e.Stack)-2])
	})

	e.registerWord("print", func(e *Engine) {
		value := e.resolveValue(e.stackPopVariableResolved())
		if isString(value) {
			if unquoted, err := strconv.Unquote(value); err == nil {
				value = unquoted
			}
		}
		e.printOut(value)
	})

	e.registerWord("not", func(e *Engine) {
		val := e.stackPopBoolean()
		e.stackPushBoolean(!val)
	})

	e.registerWord("and", func(e *Engine) {
		a := e.stackPopBoolean()
		b := e.stackPopBoolean()
		e.stackPushBoolean(a && b)
	})

	e.registerWord("or", func(e *Engine) {
		a := e.stackPopBoolean()
		b := e.stackPopBoolean()
		e.stackPushBoolean(a || b)
	})

	reduceBoolCount := func(n int, isAnd bool) {
		res := isAnd
		for i := 0; i < n; i++ {
			b := e.stackPopBoolean()
			if isAnd {
				res = res && b
			} else {
				res = res || b
			}
		}
		e.stackPushBoolean(res)
	}

	e.registerWord("and_all", func(e *Engine) {
		if len(e.Stack) == 0 {
			e.i18nError(ErrorStackEmpty)
			e.stackPushBoolean(false)
			return
		}
		reduceBoolCount(len(e.Stack), true)
	})

	e.registerWord("or_all", func(e *Engine) {
		if len(e.Stack) == 0 {
			e.i18nError(ErrorStackEmpty)
			e.stackPushBoolean(false)
			return
		}
		reduceBoolCount(len(e.Stack), false)
	})

	e.registerWord("and_n", func(e *Engine) {
		n := e.stackPopInteger()
		if n <= 0 {
			e.i18nError(ErrorMissingArgument)
			e.stackPushBoolean(false)
			return
		}
		reduceBoolCount(n, true)
	})

	e.registerWord("or_n", func(e *Engine) {
		n := e.stackPopInteger()
		if n <= 0 {
			e.i18nError(ErrorMissingArgument)
			e.stackPushBoolean(false)
			return
		}
		reduceBoolCount(n, false)
	})

	e.registerWord("+", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushNumber(a + b)
	})

	e.registerWord("-", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushNumber(a - b)
	})

	e.registerWord("/", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		if b == 0 {
			e.i18nError(ErrorDivisionByZero)
			e.stackPushError()
			return
		}
		e.stackPushNumber(a / b)
	})

	e.registerWord("random", func(e *Engine) {
		b := e.stackPopInteger()
		a := e.stackPopInteger()

		if a > b {
			a, b = b, a
		}

		rangeSize := b - a + 1
		if rangeSize <= 0 {
			e.stackPushInteger(a) // Should handle equality or weird cases
			return
		}

		val := rand.Intn(rangeSize) + a
		e.stackPushInteger(val)
	})

	e.registerWord("mod", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		if b == 0 {
			e.i18nError(ErrorDivisionByZero)
			e.stackPushError()
			return
		}
		e.stackPushNumber(math.Mod(a, b))
	})

	e.registerWord("min", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushNumber(math.Min(a, b))
	})

	e.registerWord("max", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushNumber(math.Max(a, b))
	})

	e.registerWord("floor", func(e *Engine) {
		a := e.stackPopNumber()
		e.stackPushNumber(math.Floor(a))
	})

	e.registerWord("abs", func(e *Engine) {
		a := e.stackPopNumber()
		e.stackPushNumber(math.Abs(a))
	})

	e.registerWord("time_ms", func(e *Engine) {
		e.stackPushNumber(float64(monotonicMillis()))
	})

	e.registerWord("pick", func(e *Engine) {
		n := e.stackPopInteger()
		if n <= 0 {
			e.i18nError(ErrorMissingArgument)
			e.stackPushError()
			return
		}
		items := make([]string, n)
		for idx := 0; idx < n; idx++ {
			items[idx] = e.stackPopRaw()
		}
		e.stackPush(items[rand.Intn(n)])
	})

	e.registerWord("str_concat", func(e *Engine) {
		a, ok1 := e.stackPopText()
		b, ok2 := e.stackPopText()
		if !ok1 || !ok2 {
			e.stackPushError()
			return
		}
		e.stackPushString(a + b)
	})

	e.registerWord("str_contains", func(e *Engine) {
		haystack, ok1 := e.stackPopText()
		needle, ok2 := e.stackPopText()
		if !ok1 || !ok2 {
			e.stackPushBoolean(false)
			return
		}
		e.stackPushBoolean(strings.Contains(haystack, needle))
	})

	e.registerWord("str_len", func(e *Engine) {
		s, ok := e.stackPopText()
		if !ok {
			e.stackPushInteger(0)
			return
		}
		e.stackPushInteger(utf8.RuneCountInString(s))
	})

	e.registerWord("str_lower", func(e *Engine) {
		s, ok := e.stackPopText()
		if !ok {
			e.stackPushError()
			return
		}
		e.stackPushString(strings.ToLower(s))
	})

	e.registerWord("str_upper", func(e *Engine) {
		s, ok := e.stackPopText()
		if !ok {
			e.stackPushError()
			return
		}
		e.stackPushString(strings.ToUpper(s))
	})

	e.registerWord("str_trim", func(e *Engine) {
		s, ok := e.stackPopText()
		if !ok {
			e.stackPushError()
			return
		}
		e.stackPushString(strings.TrimSpace(s))
	})

	e.registerWord("str_starts_with", func(e *Engine) {
		haystack, ok1 := e.stackPopText()
		prefix, ok2 := e.stackPopText()
		if !ok1 || !ok2 {
			e.stackPushBoolean(false)
			return
		}
		e.stackPushBoolean(strings.HasPrefix(haystack, prefix))
	})

	e.registerWord("str_ends_with", func(e *Engine) {
		haystack, ok1 := e.stackPopText()
		suffix, ok2 := e.stackPopText()
		if !ok1 || !ok2 {
			e.stackPushBoolean(false)
			return
		}
		e.stackPushBoolean(strings.HasSuffix(haystack, suffix))
	})

	// str_split: <str> <sep> -> pushes pieces, first piece on top so
	// %part str_split $line "," iterates left to right. An empty
	// separator returns the whole string as a single piece.
	e.registerWord("str_split", func(e *Engine) {
		s, ok1 := e.stackPopText()
		sep, ok2 := e.stackPopText()
		if !ok1 || !ok2 {
			e.stackPushError()
			return
		}
		if sep == "" {
			e.stackPushString(s)
			return
		}
		parts := strings.Split(s, sep)
		for i := len(parts) - 1; i >= 0; i-- {
			e.stackPushString(parts[i])
		}
	})

	// to_number: <value> -> <number>, or ERROR if the value is not a
	// number or numeric string.
	e.registerWord("to_number", func(e *Engine) {
		raw := e.stackPopVariableResolved()
		if isError(raw) {
			e.stackPushError()
			return
		}
		s := raw
		if isString(raw) {
			unq, err := strconv.Unquote(raw)
			if err != nil {
				e.stackPushError()
				return
			}
			s = unq
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			e.stackPushError()
			return
		}
		e.stackPushNumber(f)
	})

	e.registerWord("=", func(e *Engine) {
		a := e.stackPopVariableResolved()
		b := e.stackPopVariableResolved()
		if isString(a) && !isBoolean(b) {
			if unq, err := strconv.Unquote(a); err == nil {
				a = unq
			}
		}
		if isString(b) && !isBoolean(a) {
			if unq, err := strconv.Unquote(b); err == nil {
				b = unq
			}
		}
		e.stackPushBoolean(a == b)
	})

	e.registerWord("!=", func(e *Engine) {
		a := e.stackPopVariableResolved()
		b := e.stackPopVariableResolved()
		if isString(a) && !isBoolean(b) {
			if unq, err := strconv.Unquote(a); err == nil {
				a = unq
			}
		}
		if isString(b) && !isBoolean(a) {
			if unq, err := strconv.Unquote(b); err == nil {
				b = unq
			}
		}
		e.stackPushBoolean(a != b)
	})

	e.registerWord("*", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushNumber(a * b)
	})

	e.registerWord(">", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushBoolean(a > b)
	})

	e.registerWord("<", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushBoolean(a < b)
	})

	e.registerWord(">=", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushBoolean(a >= b)
	})

	e.registerWord("<=", func(e *Engine) {
		a := e.stackPopNumber()
		b := e.stackPopNumber()
		e.stackPushBoolean(a <= b)
	})

	// Inventory & Object placement words
	e.registerWord("player_inventory_print", func(e *Engine) {
		state := e.loadLocationState()
		activeBase := e.activePlayerBase()
		children := e.objectChildBases(activeBase, state)
		if strings.EqualFold(activeBase, defaultPlayerBase) && e.MudMode && e.sharedStore() != nil && e.CurrentUser() != "" {
			sharedChildren := e.objectChildBases(playerHolderPrefix+e.CurrentUser(), state)
			children = mergeSortedObjectBases(e, children, sharedChildren)
		}
		foundItems := make([]string, 0, len(children))
		for _, baseKey := range children {
			n := 1
			if amtStr, ok := baseSuffixLookup(state, baseKey, "$_amount"); ok {
				parsed, err := strconv.Atoi(amtStr)
				if err != nil || parsed <= 0 {
					continue
				}
				n = parsed
			}
			displayName := e.displayNameForObjectBaseKey(baseKey)
			if n > 1 {
				foundItems = append(foundItems, fmt.Sprintf("%s (x%d)", displayName, n))
			} else {
				foundItems = append(foundItems, displayName)
			}
		}

		if len(foundItems) == 0 {
			e.runConfigMessage("_message_inventory_empty")
		} else {
			e.runConfigMessage("_message_inventory_header")
			for _, item := range foundItems {
				e.printlnOut(item)
			}
		}
	})

	e.registerWord("player_set", func(e *Engine) {
		target := e.stackPopObject()
		e.setActivePlayer(target)
	})

	e.registerWord("player_take", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		if e.isActivePlayer(e.getObjectStateKey(item)) {
			e.printfOut("ERROR: Cannot take the active player object [%s].\n", item)
			return
		}
		e.updateInventory(item, 1)
	})

	e.registerWord("player_drop", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		baseKey := e.getObjectStateKey(item)
		if e.isActivePlayer(baseKey) {
			e.printfOut("ERROR: Cannot drop the active player object [%s].\n", item)
			return
		}
		if e.MudMode && e.sharedStore() != nil && e.isSharedObjectBase(baseKey) {
			state := e.loadLocationState()
			holder := e.objectHolderUser(baseKey, state)
			if holder == "" || !strings.EqualFold(holder, e.CurrentUser()) {
				return
			}
		}
		// Remove from inventory
		e.updateInventory(item, -1)

		// Update location to current room
		curRoom, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
		if !ok || curRoom == "" {
			curRoom = e.CurrentRoomName()
		}
		targetLocation := "#" + extractRoomName(curRoom)
		e.updateObjectLocation(e.getAlias(item), targetLocation)
	})

	e.registerWord("player_use", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		baseKey := e.getObjectStateKey(item)
		if e.isActivePlayer(baseKey) {
			e.printfOut("ERROR: Cannot consume the active player object [%s].\n", item)
			return
		}
		if store := e.sharedStore(); store != nil && e.isSharedObjectBase(baseKey) {
			state := e.loadLocationState()
			holder := e.objectHolderUser(baseKey, state)
			if holder == "" || !strings.EqualFold(holder, e.CurrentUser()) {
				return
			}
			store.WriteSharedKeyValue(baseKey+"$_amount", "0")
			store.WriteSharedKeyValue(baseKey+"$_location", "#_hidden")
			return
		}
		e.updateInventory(item, -1)
		if amtStr, ok := e.readKeyValue(e.getCurrentFilePath(), baseKey+"$_amount"); ok {
			if amt, err := strconv.Atoi(amtStr); err == nil && amt <= 0 {
				e.writeKeyValue(e.getCurrentFilePath(), baseKey+"$_location", "#_hidden")
			}
		}
	})

	e.registerWord("player_has", func(e *Engine) {
		item := e.resolveValue(e.stackPopObject())
		e.stackPushBoolean(e.playerHas(item))
	})

	// exists: true if the popped reference is defined — a room (#room),
	// an object (@obj, defined anywhere in the game), or a variable
	// ($var, @obj$var, #room$var, #room@obj$var, resolving by bubble-up).
	// Temporary variables holding a constructed reference string are
	// resolved first, so dynamic keys can be tested: ? exists &key
	e.registerWord("exists", func(e *Engine) {
		e.quietVarErrors = true
		defer func() { e.quietVarErrors = false }()
		raw := e.stackPopRaw()
		target := raw
		if isTempVariableReference(raw) {
			target = e.resolveValue(raw)
		}
		if isVariableReference(target) {
			_, ok := e.getVariable(target)
			e.stackPushBoolean(ok)
			return
		}
		if strings.HasPrefix(target, "#") {
			_, ok := e.loadRoomAbstraction(target, false)
			e.stackPushBoolean(ok)
			return
		}
		if strings.HasPrefix(target, "@") {
			e.stackPushBoolean(e.objectDefinedAnywhere(target))
			return
		}
		if strings.HasPrefix(target, "~") {
			e.stackPushBoolean(e.wordRefExists(target))
			return
		}
		e.stackPushBoolean(false)
	})

	e.registerWord("object_move", func(e *Engine) {
		item := e.stackPopObject()
		target := e.stackPopVariableResolved()
		if item == "" || target == "" {
			return
		}
		itemBase := e.getObjectStateKey(item)
		movingPlayer := e.isActivePlayer(itemBase)

		if strings.HasPrefix(target, "#") && !strings.Contains(target, "@") {
			if strings.EqualFold(target, "#_hidden") {
				if movingPlayer {
					e.printfOut("ERROR: Cannot move active player [%s] to #_hidden.\n", item)
					return
				}
			} else {
				roomPath := e.roomNameToRoomPath(target)
				if _, err := e.readRoomFile(roomPath, isMainRoomRef(target)); err != nil {
					e.i18nError(ErrorRoomDoesNotExist, target)
					return
				}
			}
			e.moveObjectTo(item, target)
			if movingPlayer && !sameRoomRef(e.CurrentRoomName(), target) {
				e.transitionToRoom(target)
			}
			return
		}
		if strings.HasPrefix(target, "@") || (strings.Contains(target, "@") && strings.Contains(target, "#")) {
			defined := e.objectDefinedAnywhere(target)
			if !defined && strings.HasPrefix(target, "#") {
				at := strings.LastIndex(target, "@")
				_, defined = e.getLocalObjectInRoom(target[:at], target[at+1:])
			}
			if !defined {
				e.i18nError(ErrorObjectDoesNotExist, target)
				return
			}
			parent := e.canonicalParentValue(target, itemBase)
			if e.isActivePlayer(parent) {
				if movingPlayer {
					e.printfOut("ERROR: Cannot move [%s] into itself.\n", item)
					return
				}
				e.updateInventory(item, 1)
				return
			}
			if e.MudMode && e.sharedStore() != nil && e.isSharedObjectBase(itemBase) && !e.isSharedObjectBase(parent) {
				e.printfOut("ERROR: Cannot move shared object [%s] inside personal object [%s].\n", item, target)
				return
			}
			state := e.loadLocationState()
			if e.wouldCreateLocationCycle(itemBase, parent, state) {
				e.printfOut("ERROR: Cannot move [%s] into its own descendant [%s].\n", item, target)
				return
			}
			e.moveObjectTo(item, parent)
			if movingPlayer {
				if newRoom := e.enclosingRoomForObject(itemBase, e.loadLocationState()); newRoom != "" && !sameRoomRef(e.CurrentRoomName(), newRoom) {
					e.transitionToRoom(newRoom)
				}
			}
			return
		}
		e.printfOut("ERROR: Expected Room or Object, got [%s].\n", target)
	})

	e.registerWord("object_hide", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		if e.isActivePlayer(e.getObjectStateKey(item)) {
			e.printfOut("ERROR: Cannot hide the active player object [%s].\n", item)
			return
		}
		e.moveObjectTo(item, "#_hidden")
	})

	e.registerWord("object_show", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		curRoom, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
		if !ok || curRoom == "" {
			curRoom = e.CurrentRoomName()
		}
		if curRoom == "" {
			return
		}
		target := "#" + extractRoomName(curRoom)
		e.moveObjectTo(item, target)
	})

	// object_parent: <@obj> → <parent>. Pushes the object's direct
	// parent in author-facing form: @chest, @_player, #hall, or
	// #_hidden. State $_location wins over the authored
	// $ _location default, which wins over the implicit home room.
	e.registerWord("object_parent", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			e.stackPushString("#_hidden")
			return
		}
		base := e.getObjectStateKey(item)
		parent := e.effectiveParent(base, e.loadLocationState())
		if e.isCurrentPlayerInventoryParent(parent) {
			parent = e.activePlayerAuthorRef()
		} else if isAnyPlayerHolderParent(parent) {
			parent = defaultPlayerBase
		}
		if strings.Contains(parent, "@") && strings.HasPrefix(parent, "#") {
			parent = "@" + parent[strings.LastIndex(parent, "@")+1:]
		}
		if parent == "" {
			parent = "#_hidden"
		}
		e.stackPush(parent)
	})

	// object_holder: <@obj> → <string>. Returns the canonical lowercase
	// username holding a shared @* object in MUD mode, or "" otherwise.
	e.registerWord("object_holder", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			e.stackPushString("")
			return
		}
		base := e.getObjectStateKey(item)
		e.stackPushString(e.objectHolderUser(base, e.loadLocationState()))
	})

	// object_inside: <@obj> <@ancestorOrRoom> → <bool>. True when the
	// ancestor (an object or a room) appears anywhere in the object's
	// structural parent chain. Pops <@obj> first, then the ancestor,
	// mirroring object_move's operand order.
	e.registerWord("object_inside", func(e *Engine) {
		item := e.stackPopObject()
		ancestor := e.stackPopVariableResolved()
		if item == "" || ancestor == "" {
			e.stackPushBoolean(false)
			return
		}
		ancestorCanon := e.canonicalParentValue(ancestor, e.getObjectStateKey(item))
		e.stackPushBoolean(e.objectIsInside(e.getObjectStateKey(item), ancestorCanon, e.loadLocationState()))
	})

	// object_count: <@obj> → <n>. Number of direct children.
	e.registerWord("object_count", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			e.stackPushNumber(0)
			return
		}
		parent := e.getObjectStateKey(item)
		e.stackPushNumber(float64(len(e.objectChildBases(parent, e.loadLocationState()))))
	})

	// object_children_print: <@obj> → (void). Prints direct children,
	// one per line, in the same "name: amount" format as
	// player_inventory_print. Display word: use object_count for
	// emptiness tests and object_inside for membership tests.
	e.registerWord("object_children_print", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		state := e.loadLocationState()
		children := e.objectChildBases(e.getObjectStateKey(item), state)
		if len(children) == 0 {
			e.runConfigMessage("_message_contents_empty")
			return
		}
		for _, child := range children {
			name := e.displayNameForObjectBaseKey(child)
			if amt, ok := stateLookupCI(state, child+"$_amount"); ok {
				if n, err := strconv.Atoi(amt); err == nil && n > 1 {
					e.printlnOut(fmt.Sprintf("%s (x%d)", name, n))
					continue
				}
			}
			e.printlnOut(name)
		}
	})

	// object_moved: <@obj> → <bool>. True when the object's current direct
	// parent differs from its authored initial location (definition
	// $ _location, else its defining room, else #_hidden for globals).
	e.registerWord("object_moved", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		base, ok := e.resolveObjectBase(item)
		if !ok {
			e.i18nError(ErrorObjectDoesNotExist, item)
			return
		}
		e.stackPushBoolean(e.objectMovedBase(base, e.loadLocationState()))
	})

	// object_describe: <@obj> → (void). Prints the object's description
	// exactly like bare-name object display (full section execution), with
	// no visibility/filtering logic of its own. Errors on undefined refs.
	e.registerWord("object_describe", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		target, ok := e.resolveObjectDescriptionTarget(item)
		if !ok {
			e.i18nError(ErrorObjectDoesNotExist, item)
			return
		}
		if target.section == "" {
			return
		}
		e.interpretObjectSection(target.section, target.ctxRoom, target.canonical)
	})

	// object_children: <@obj> → <child1>...<childN>. Pushes every
	// direct child (author-friendly @name refs), first child on top,
	// so %var loops consume them in order:
	//   %item object_children @chest
	//       : player_take $item
	// %var pops the whole stack into its snapshot, so push refs only
	// (no count — use object_count for tests). Bare name = stack
	// (default); _print is the printing variant.
	e.registerWord("object_children", func(e *Engine) {
		item := e.stackPopObject()
		if item == "" {
			return
		}
		children := e.objectChildBases(e.getObjectStateKey(item), e.loadLocationState())
		for i := len(children) - 1; i >= 0; i-- {
			child := children[i]
			if strings.HasPrefix(child, "#") && strings.Contains(child, "@") {
				child = "@" + child[strings.LastIndex(child, "@")+1:]
			}
			e.stackPush(child)
		}
	})

	// player_inventory: (void) → <item>.... Pushes refs to all direct
	// inventory items (first item on top), the player-level analogue
	// of object_children for the _inventory sentinel, which is not an
	// @object ref. %var consumes the whole stack:
	// %item player_inventory / : player_drop $item drops all.
	// Mirrors player_inventory_print's filter: only $_amount > 0.
	// Bare name = stack (default); _print is the printing variant.
	e.registerWord("player_inventory", func(e *Engine) {
		state := e.loadLocationState()
		activeBase := e.activePlayerBase()
		children := e.objectChildBases(activeBase, state)
		if strings.EqualFold(activeBase, defaultPlayerBase) && e.MudMode && e.sharedStore() != nil && e.CurrentUser() != "" {
			sharedChildren := e.objectChildBases(playerHolderPrefix+e.CurrentUser(), state)
			children = mergeSortedObjectBases(e, children, sharedChildren)
		}
		for i := len(children) - 1; i >= 0; i-- {
			child := children[i]
			if amtStr, ok := baseSuffixLookup(state, child, "$_amount"); ok {
				if amt, err := strconv.Atoi(amtStr); err != nil || amt <= 0 {
					continue
				}
			}
			ref := child
			if strings.HasPrefix(ref, "#") && strings.Contains(ref, "@") {
				ref = "@" + ref[strings.LastIndex(ref, "@")+1:]
			}
			e.stackPush(ref)
		}
	})

	// objects_here: (void) → <obj1>...<objN>. Pushes direct occupants of
	// the current room (state-placed, authored default, and room-local
	// children), excluding the active player object, first on top.
	e.registerWord("objects_here", func(e *Engine) {
		parent := e.currentRoomParentValue()
		if parent == "" {
			return
		}
		children := e.objectChildBases(parent, e.loadLocationState())
		for i := len(children) - 1; i >= 0; i-- {
			child := children[i]
			if e.isActivePlayer(child) || isAnyPlayerHolderParent(child) {
				continue
			}
			if strings.HasPrefix(child, "#") && strings.Contains(child, "@") {
				child = "@" + child[strings.LastIndex(child, "@")+1:]
			}
			e.stackPush(child)
		}
	})

	// ambiguous_objects: (void) → <obj1>...<objN>. Pushes refs to the tied
	// candidate objects from the most recent ambiguous command match.
	e.registerWord("ambiguous_objects", func(e *Engine) {
		for i := len(e.ambiguousObjects) - 1; i >= 0; i-- {
			e.stackPush(e.ambiguousObjects[i])
		}
	})

	// Display names for rooms and objects.
	e.registerWord("room_name", func(e *Engine) {
		ref := e.stackPopRoom()
		if ref == "" {
			return
		}
		e.stackPushString(e.displayNameForRoomRef(ref))
	})
	e.registerWord("object_name", func(e *Engine) {
		ref := e.stackPopObject()
		if ref == "" {
			return
		}
		e.stackPushString(e.displayNameForObjectRef(ref, e.CurrentRoomName()))
	})
	e.registerWord("current_room_name", func(e *Engine) {
		e.stackPushString(e.currentRoomDisplayName())
	})
	e.registerWord("current_object_name", func(e *Engine) {
		e.stackPushString(e.currentObjectDisplayName())
	})

	// Variable words
	e.registerWord("set", func(e *Engine) {
		rawKey := e.stackPopVariable() // Validates it's a variable reference ($ or &)

		// Handle temp variables (&var) - store in memory, no disk persistence
		if strings.HasPrefix(rawKey, "&") {
			value := e.stackPopVariableResolved()
			e.TempVariables[rawKey[1:]] = value // Strip & prefix for storage
			return
		}

		if rawKey == "" {
			e.stackPopVariableResolved() // Pop and discard value
			return
		}

		if strings.Contains(rawKey, "$_") {
			e.printfOut("ERROR: System variable [%s] is read-only.\n", rawKey)
			e.stackPopVariableResolved() // Pop and discard value
			return
		}

		value := e.stackPopVariableResolved() // Use raw to preserve quotes
		key, ok := e.ResolveVariableWritePath(rawKey)
		if !ok {
			e.i18nError(ErrorVariableDoesNotExist, rawKey)
			return
		}
		e.writeStateKey(key, value)
	})

	e.registerWord("get", func(e *Engine) {
		key := e.stackPopVariableResolved()
		value := e.resolveValue(key)
		e.stackPush(value)
	})

	// unset: removes a stored variable value so authored/inherited defaults
	// apply again. Temp vars are deleted from the current interaction's temp map.
	e.registerWord("unset", func(e *Engine) {
		key := e.stackPopVariable()
		if key == "" {
			return
		}
		if strings.HasPrefix(key, "&") {
			delete(e.TempVariables, key[1:])
			return
		}
		if strings.Contains(key, "$_") {
			e.printfOut("ERROR: System variable [%s] is read-only.\n", key)
			return
		}
		resolved, ok := e.ResolveVariableWritePath(key)
		if !ok {
			return
		}
		e.deleteStateKey(resolved)
		if strings.HasPrefix(resolved, "$$") {
			// Legacy state files may store globals with a single '$'.
			e.deleteStateKey("$" + resolved[2:])
		}
	})

	// Stack inspection
	e.registerWord("stack_size", func(e *Engine) {
		e.stackPushInteger(len(e.Stack))
	})

	// AI intent resolution mode ("off" | "fallback" | "always")
	e.registerWord("ai", func(e *Engine) {
		raw, ok := e.stackPopText()
		if !ok {
			return
		}
		mode, valid := ParseAIMode(raw)
		if !valid {
			e.printfOut("ERROR: Invalid AI mode [%s]. Expected \"off\", \"fallback\", or \"always\".\n", raw)
			return
		}
		e.writeKeyValue(e.getCurrentFilePath(), "$_ai_mode", string(mode))
	})
}
