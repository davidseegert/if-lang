package bytecode

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
)

type objStateKey struct {
	roomID    int
	objNameID int
}

type loopCtx struct {
	isIter       bool
	contPC       int
	breakPatches []patchRef
	contPatches  []patchRef
}

type patchRef struct {
	insIdx int
	field  int // 0=A, 1=B
}

type compiler struct {
	proj     *ir.GameProject
	opts     CompileOptions
	warnings []string
	warnSeen map[string]bool

	varNameMap map[string]int
	varNames   []string

	objNameMap map[string]int
	objNames   []string // 1-based; 0 = ""

	persistMap   map[varScopeKey]int
	persistSpecs []VarScopeSpec
	persistInit  []LiteralVal

	objVarRefMap map[string]int
	objVarRefs   []ObjVarRefSpec

	tempMap  map[string]int
	tempList []string

	objStateMap  map[objStateKey]int
	objStates    []ObjStateSpec
	objStateSort []int
	globalObjMap map[string]int

	varOpenID    int
	varSysOpenID int

	wordMap   map[string]int // 1-based lowercase surface word
	words     []string
	wordCanon []int

	roomIDMap map[string]int
	rooms     []Room

	objs           []Obj
	roomObjIndices []int
	cmds           []Cmd
	patterns       []PatItem
	wordIDList     []int
	globalCmdStart int
	globalCmdCount int

	customWordFns map[string]int
	wordReg       *ir.WordRegistry
	wordBodyFns   []int
	callbackFns   map[string]int
	msgFns        map[string]int
	choices       []Choice

	funcs [][]Instr
}

type varScopeKey struct {
	roomID    int
	objNameID int
	varNameID int
}

// Compile lowers proj into a target-neutral bytecode Program.
func Compile(proj *ir.GameProject, opts CompileOptions) *Program {
	if opts.TargetName == "" {
		opts.TargetName = "VM"
	}

	c := &compiler{
		proj:          proj,
		opts:          opts,
		warnSeen:      make(map[string]bool),
		varNameMap:    make(map[string]int),
		objNameMap:    make(map[string]int),
		objNames:      []string{""},
		persistMap:    make(map[varScopeKey]int),
		objVarRefMap:  make(map[string]int),
		tempMap:       make(map[string]int),
		objStateMap:   make(map[objStateKey]int),
		globalObjMap:  make(map[string]int),
		wordMap:       make(map[string]int),
		words:         []string{""},
		roomIDMap:     make(map[string]int),
		customWordFns: make(map[string]int),
		wordReg:       ir.BuildWordRegistry(proj),
		callbackFns:   make(map[string]int),
		msgFns:        make(map[string]int),
	}

	if opts.TargetCaps.Name != "" {
		for _, w := range ir.ValidateForTarget(proj, opts.TargetCaps) {
			msg := strings.TrimRight(strings.TrimPrefix(ir.FormatWarnings(proj, []ir.TargetWarning{w}), "[warning] "), "\n")
			c.warnOnce(w.Key, msg)
		}
	}

	c.collectAll()
	c.compileRoutines()
	return c.buildProgram()
}

func (c *compiler) warnOnce(key, msg string) {
	if c.warnSeen[key] {
		return
	}
	c.warnSeen[key] = true
	c.warnings = append(c.warnings, msg)
}

func (c *compiler) internVarName(name string) int {
	name = ir.NormalizeNFC(name)
	if id, ok := c.varNameMap[name]; ok {
		return id
	}
	id := len(c.varNames)
	c.varNameMap[name] = id
	c.varNames = append(c.varNames, name)
	return id
}

func (c *compiler) internObjName(name string) int {
	clean := strings.ToLower(ir.NormalizeNFC(strings.TrimPrefix(name, "@")))
	if canon, ok := c.proj.ObjectAliases[clean]; ok {
		clean = canon
	}
	if clean == "" {
		return 0
	}
	if id, ok := c.objNameMap[clean]; ok {
		return id
	}
	id := len(c.objNames)
	c.objNameMap[clean] = id
	c.objNames = append(c.objNames, clean)
	return id
}

func (c *compiler) internPersistSlot(roomID, objNameID int, varName string) int {
	vnID := c.internVarName(varName)
	key := varScopeKey{roomID: roomID, objNameID: objNameID, varNameID: vnID}
	if id, ok := c.persistMap[key]; ok {
		return id
	}
	id := len(c.persistSpecs)
	c.persistMap[key] = id
	c.persistSpecs = append(c.persistSpecs, VarScopeSpec{
		RoomID:    roomID,
		ObjNameID: objNameID,
		VarNameID: vnID,
	})
	c.persistInit = append(c.persistInit, LiteralVal{Ty: TyUnset})
	return id
}

func (c *compiler) lookupPersistSlot(roomID, objNameID int, varName string) int {
	vnID, ok := c.varNameMap[ir.NormalizeNFC(varName)]
	if !ok {
		return -1
	}
	key := varScopeKey{roomID: roomID, objNameID: objNameID, varNameID: vnID}
	if id, ok := c.persistMap[key]; ok {
		return id
	}
	return -1
}

func (c *compiler) internObjVarRef(objName, varName string) int {
	oid := c.internObjName(objName)
	vid := c.internVarName(varName)
	key := strconv.Itoa(oid) + ":" + strconv.Itoa(vid)
	if id, ok := c.objVarRefMap[key]; ok {
		return id
	}
	id := len(c.objVarRefs)
	c.objVarRefMap[key] = id
	c.objVarRefs = append(c.objVarRefs, ObjVarRefSpec{ObjNameID: oid, VarNameID: vid})
	return id
}

func (c *compiler) internTempSlot(varName string) int {
	clean := ir.NormalizeNFC(strings.TrimPrefix(varName, "&"))
	if id, ok := c.tempMap[clean]; ok {
		return id
	}
	id := len(c.tempList)
	c.tempMap[clean] = id
	c.tempList = append(c.tempList, clean)
	return id
}

func (c *compiler) internWord(w string) int {
	w = strings.ToLower(ir.NormalizeNFC(strings.TrimSpace(w)))
	if w == "" {
		return 0
	}
	if id, ok := c.wordMap[w]; ok {
		return id
	}
	id := len(c.words)
	c.wordMap[w] = id
	c.words = append(c.words, w)
	return id
}

func (c *compiler) internObjState(roomID int, objName string) int {
	cleanDisplay := ir.NormalizeNFC(strings.TrimPrefix(objName, "@"))
	if canon, ok := c.proj.ObjectAliases[strings.ToLower(cleanDisplay)]; ok {
		cleanDisplay = canon
	}
	oid := c.internObjName(cleanDisplay)
	isGlobal := false
	isShared := false
	for k, obj := range c.proj.GlobalObjects {
		if strings.EqualFold(k, cleanDisplay) {
			roomID = 0
			isGlobal = true
			isShared = obj.Shared
			break
		}
	}
	if !isGlobal {
		inGivenRoom := false
		if roomID > 0 && roomID <= len(c.proj.RoomOrder) {
			rName := c.proj.RoomOrder[roomID-1]
			for _, obj := range c.proj.Rooms[rName].Objects {
				if strings.EqualFold(obj.Name, cleanDisplay) {
					inGivenRoom = true
					isShared = obj.Shared
					break
				}
			}
		}
		if !inGivenRoom {
			for idx, rName := range c.proj.RoomOrder {
				found := false
				for _, obj := range c.proj.Rooms[rName].Objects {
					if strings.EqualFold(obj.Name, cleanDisplay) {
						roomID = idx + 1
						isShared = obj.Shared
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
	}
	key := objStateKey{roomID: roomID, objNameID: oid}
	if id, ok := c.objStateMap[key]; ok {
		if isShared {
			c.objStates[id].Shared = true
		}
		return id
	}
	roomName := ""
	if roomID > 0 && roomID <= len(c.proj.RoomOrder) {
		roomName = c.proj.RoomOrder[roomID-1]
	}
	id := len(c.objStates)
	c.objStateMap[key] = id
	c.objStates = append(c.objStates, ObjStateSpec{
		RoomID:    roomID,
		ObjNameID: oid,
		Display:   cleanDisplay,
		Label:     c.proj.ObjectDisplayNameByName(roomName, cleanDisplay),
		Shared:    isShared,
	})
	return id
}

func (c *compiler) parseLiteral(raw string) LiteralVal {
	if raw == "ERROR" {
		return LiteralVal{Ty: TyError}
	}
	if raw == "true" {
		return LiteralVal{Ty: TyBool, ID: 1}
	}
	if raw == "false" {
		return LiteralVal{Ty: TyBool, ID: 0}
	}
	if fv, err := strconv.ParseFloat(raw, 64); err == nil {
		return LiteralVal{Ty: TyNum, Num: fv}
	}
	if ir.IsWordRefToken(raw) {
		val := c.wordReg.ResolveRefValue("", "", raw)
		return LiteralVal{Ty: TyWordRef, ID: val}
	}
	if strings.HasPrefix(raw, "#") && !strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		rName := ir.NormalizeNFC(strings.TrimPrefix(raw, "#"))
		if strings.EqualFold(rName, "_hidden") {
			return LiteralVal{Ty: TyRoom, ID: -2, Str: "#_hidden"}
		}
		if rid, ok := c.roomIDMap[rName]; ok {
			return LiteralVal{Ty: TyRoom, ID: rid, Str: "#" + rName}
		}
		return LiteralVal{Ty: TyStr, Str: raw}
	}
	if strings.HasPrefix(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "^") {
		oid := c.internObjName(raw)
		return LiteralVal{Ty: TyObj, ID: oid, Str: "@" + strings.TrimPrefix(raw, "@")}
	}
	if strings.HasPrefix(raw, "#") && strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		parts := strings.SplitN(raw, "@", 2)
		oid := c.internObjName(parts[1])
		return LiteralVal{Ty: TyObj, ID: oid, Str: "@" + strings.TrimPrefix(parts[1], "@")}
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return LiteralVal{Ty: TyStr, Str: unq}
	}
	return LiteralVal{Ty: TyStr, Str: raw}
}

func (c *compiler) collectAll() {
	for _, rName := range c.proj.RoomOrder {
		rid := len(c.rooms) + 1
		c.roomIDMap[rName] = rid
		c.rooms = append(c.rooms, Room{
			ID:      rid,
			Name:    rName,
			Label:   c.proj.RoomDisplayName(rName),
			EnterFn: -1,
			ExitFn:  -1,
			DescFn:  -1,
		})
	}
	for _, grp := range c.proj.AliasGroups {
		for _, w := range grp {
			c.internWord(w)
		}
	}
	for _, w := range c.proj.IgnoreWords {
		c.internWord(w)
	}
	for _, pa := range c.proj.PhraseAliases {
		for _, w := range pa.Pattern {
			c.internWord(w)
		}
		for _, w := range pa.Canonical {
			c.internWord(w)
		}
	}
	for _, sa := range c.proj.SplitAliases {
		c.internWord(sa.First)
		c.internWord(sa.Last)
		for _, w := range sa.Canonical {
			c.internWord(w)
		}
	}
	for _, w := range c.proj.ObjectCommandWords {
		c.internWord(w)
	}
	c.internWord("room")
	c.varOpenID = c.internVarName("open")
	c.varSysOpenID = c.internVarName("_open")
	c.internTempSlot("_command")
	c.internTempSlot("_object")
	c.internTempSlot("_objects")
	for _, nodes := range c.proj.MessageHandlers {
		c.collectFromNodes(0, 0, nodes)
	}

	// Config-backed system variable defaults, then global variables, then
	// explicit config keys: precedence matches the Go engine.
	for _, d := range ir.ScriptConfigDefaults {
		slot := c.internPersistSlot(0, 0, d.Name)
		c.persistInit[slot] = LiteralVal{Ty: TyStr, Str: d.Value}
	}
	for k, v := range c.proj.GlobalVars {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = c.parseLiteral(v)
		if c.proj.SharedGlobalVars[k] {
			c.persistSpecs[slot].Shared = true
		}
	}
	for k, v := range c.proj.Config {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = LiteralVal{Ty: TyStr, Str: v}
	}

	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		c.internObjState(0, obj.Name)
		oid := c.internObjName(obj.Name)
		for k, v := range obj.Variables {
			if strings.EqualFold(k, "_location") {
				continue
			}
			slot := c.internPersistSlot(0, oid, k)
			c.persistInit[slot] = c.parseLiteral(v)
			if obj.Shared || obj.SharedVariables[k] {
				c.persistSpecs[slot].Shared = true
			}
		}
		for _, k := range c.proj.InheritedVariableNames(obj) {
			slot := c.internPersistSlot(0, oid, k)
			if obj.Shared {
				c.persistSpecs[slot].Shared = true
			}
		}
		for k := range obj.TempVariables {
			c.internTempSlot(k)
		}
		c.collectFromObj(0, obj)
	}

	for idx, rName := range c.proj.RoomOrder {
		rid := idx + 1
		r := c.proj.Rooms[rName]
		for k, v := range r.Variables {
			slot := c.internPersistSlot(rid, 0, k)
			c.persistInit[slot] = c.parseLiteral(v)
			if r.SharedVariables[k] {
				c.persistSpecs[slot].Shared = true
			}
		}
		for k := range r.TempVariables {
			c.internTempSlot(k)
		}
		c.collectFromNodes(rid, 0, r.OnEnter)
		c.collectFromNodes(rid, 0, r.OnExit)
		c.collectFromNodes(rid, 0, r.Body)
		for _, cmd := range r.Commands {
			c.collectFromCmd(&cmd)
			c.collectFromNodes(rid, 0, cmd.Body)
			for _, g := range cmd.Guards {
				c.collectGuard(rid, 0, g)
			}
		}
		for i := range r.Objects {
			obj := &r.Objects[i]
			c.internObjState(rid, obj.Name)
			oid := c.internObjName(obj.Name)
			for k, v := range obj.Variables {
				if strings.EqualFold(k, "_location") {
					continue
				}
				slot := c.internPersistSlot(rid, oid, k)
				c.persistInit[slot] = c.parseLiteral(v)
				if obj.Shared || obj.SharedVariables[k] {
					c.persistSpecs[slot].Shared = true
				}
			}
			for _, k := range c.proj.InheritedVariableNames(obj) {
				slot := c.internPersistSlot(rid, oid, k)
				if obj.Shared {
					c.persistSpecs[slot].Shared = true
				}
			}
			for k := range obj.TempVariables {
				c.internTempSlot(k)
			}
			c.collectFromObj(rid, obj)
		}
	}

	for _, cmd := range c.proj.GlobalCommands {
		c.collectFromCmd(&cmd)
		c.collectFromNodes(0, 0, cmd.Body)
	}
	for _, wb := range c.wordReg.Bodies {
		rid := 0
		if wb.RoomName != "" {
			rid = c.roomIDMap[wb.RoomName]
		}
		oid := 0
		if wb.ObjName != "" {
			oid = c.internObjName(wb.ObjName)
		}
		for _, p := range wb.Params {
			c.internTempSlot(p.VarName)
		}
		c.collectFromNodes(rid, oid, wb.Body)
	}
	for _, cb := range c.proj.Callbacks {
		c.collectFromNodes(0, 0, cb)
	}

	c.wordCanon = make([]int, len(c.words))
	for id := 1; id < len(c.words); id++ {
		w := c.words[id]
		if canon, ok := c.proj.Aliases[w]; ok {
			c.internWord(canon)
		}
	}
	if len(c.wordCanon) < len(c.words) {
		c.wordCanon = make([]int, len(c.words))
	}
	for id := 1; id < len(c.words); id++ {
		w := c.words[id]
		if canon, ok := c.proj.Aliases[w]; ok {
			c.wordCanon[id] = c.wordMap[canon]
		} else {
			c.wordCanon[id] = id
		}
	}

	// Resolve authored $ _location defaults (non-inherited, per-instance)
	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		if raw, ok := obj.Variables["_location"]; ok {
			sid := c.internObjState(0, obj.Name)
			c.objStates[sid].InitLoc = c.resolveAuthoredLocation(0, raw)
		}
	}
	for idx, rName := range c.proj.RoomOrder {
		rid := idx + 1
		r := c.proj.Rooms[rName]
		for i := range r.Objects {
			obj := &r.Objects[i]
			if raw, ok := obj.Variables["_location"]; ok {
				sid := c.internObjState(rid, obj.Name)
				c.objStates[sid].InitLoc = c.resolveAuthoredLocation(rid, raw)
			}
		}
	}

	// Deterministic display-name sort order
	c.sortObjStates()
}

func (c *compiler) sortObjStates() {
	c.objStateSort = make([]int, len(c.objStates))
	for i := range c.objStateSort {
		c.objStateSort[i] = i
	}
	sort.Slice(c.objStateSort, func(a, b int) bool {
		ia, ib := c.objStateSort[a], c.objStateSort[b]
		da := strings.ToLower(c.objStates[ia].Label)
		db := strings.ToLower(c.objStates[ib].Label)
		if da != db {
			return da < db
		}
		ka := c.objStateCanonicalKey(ia)
		kb := c.objStateCanonicalKey(ib)
		if ka != kb {
			return ka < kb
		}
		return ia < ib
	})
}

func isInternalObjectWord(w string) bool {
	return strings.HasPrefix(w, "_") || strings.Contains(w, ":")
}

func (c *compiler) objStateCanonicalKey(sid int) string {
	os := c.objStates[sid]
	if os.RoomID > 0 && os.RoomID <= len(c.rooms) {
		return "#" + strings.ToLower(c.rooms[os.RoomID-1].Name) + "@" + strings.ToLower(os.Display)
	}
	return "@" + strings.ToLower(os.Display)
}

func (c *compiler) resolveAuthoredLocation(roomID int, raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		raw = strings.TrimSpace(unq)
	}
	if strings.EqualFold(raw, "#_hidden") {
		return -2
	}
	if strings.HasPrefix(raw, "#") {
		if !strings.Contains(raw, "@") {
			rName := ir.NormalizeNFC(strings.TrimPrefix(raw, "#"))
			if rid, ok := c.roomIDMap[rName]; ok {
				return rid
			}
			return 0
		}
		parts := strings.SplitN(raw[1:], "@", 2)
		rid := c.roomIDMap[ir.NormalizeNFC(parts[0])]
		sid := c.internObjState(rid, parts[1])
		return -3 - sid
	}
	clean := ir.NormalizeNFC(strings.TrimLeft(raw, "@"))
	if clean == "" {
		return 0
	}
	if strings.HasPrefix(raw, "@@") {
		sid := c.internObjState(0, clean)
		return -3 - sid
	}
	sid := c.internObjState(roomID, clean)
	return -3 - sid
}

func (c *compiler) collectFromCmd(cmd *ir.CommandDef) {
	for _, aliasWords := range cmd.Aliases {
		for _, tok := range aliasWords {
			if spec, ok := ir.ParsePlaceholderSpec(tok); ok {
				if spec.IsTemp {
					c.internTempSlot(spec.VarName)
				} else {
					c.internVarName(spec.VarName)
				}
				continue
			}
			c.internWord(tok)
		}
	}
}

func (c *compiler) collectFromObj(roomID int, obj *ir.ObjectDef) {
	c.internWord(obj.Name)
	for _, w := range obj.Names {
		c.internWord(w)
	}
	for _, w := range obj.OptionalNames {
		c.internWord(w)
	}
	oid := c.internObjName(obj.Name)
	c.collectFromNodes(roomID, oid, obj.Body)
	for _, cmd := range obj.Commands {
		c.collectFromCmd(&cmd)
		c.collectFromNodes(roomID, oid, cmd.Body)
		for _, g := range cmd.Guards {
			c.collectGuard(roomID, oid, g)
		}
	}
	for _, g := range obj.Guards {
		c.collectGuard(roomID, oid, g)
	}
}

func (c *compiler) collectGuard(roomID, objNameID int, g ir.GuardBranch) {
	for _, pf := range g.PriorFalse {
		c.collectScriptTokens(roomID, objNameID, pf)
	}
	if g.Cond != nil {
		c.collectScriptTokens(roomID, objNameID, g.Cond)
	}
}

func (c *compiler) collectFromNodes(roomID, objNameID int, nodes []ir.Node) {
	for _, n := range nodes {
		switch x := n.(type) {
		case ir.TextNode:
			for _, p := range x.Parts {
				if p.Kind == ir.TextVar {
					c.collectVarToken(roomID, objNameID, p.Value)
				}
			}
		case ir.ScriptNode:
			c.collectScriptTokens(roomID, objNameID, x.Tokens)
		case ir.IfChainNode:
			for _, b := range x.Branches {
				c.collectScriptTokens(roomID, objNameID, b.CondTokens)
				c.collectFromNodes(roomID, objNameID, b.Body)
			}
		case ir.WhileNode:
			c.collectScriptTokens(roomID, objNameID, x.CondTokens)
			c.collectFromNodes(roomID, objNameID, x.Body)
		case ir.IterLoopNode:
			c.internVarName(x.VarName)
			c.collectScriptTokens(roomID, objNameID, x.ExprTokens)
			c.collectFromNodes(roomID, objNameID, x.Body)
		case ir.ChoiceNode:
			for _, opt := range x.Options {
				c.collectScriptTokens(roomID, objNameID, opt.CondTokens)
				c.collectFromNodes(roomID, objNameID, opt.Body)
			}
		case ir.InputNode:
			if x.Prompt != nil {
				c.collectFromNodes(roomID, objNameID, []ir.Node{*x.Prompt})
			}
			c.collectVarToken(roomID, objNameID, x.Spec.VarRef)
			if x.Spec.HasMin {
				c.collectTokenValue(roomID, objNameID, x.Spec.MinExpr)
			}
			if x.Spec.HasMax {
				c.collectTokenValue(roomID, objNameID, x.Spec.MaxExpr)
			}
		case ir.VarDefNode:
			if strings.EqualFold(x.Name, "_location") {
				continue
			}
			c.internPersistSlot(roomID, objNameID, x.Name)
			c.collectTokenValue(roomID, objNameID, x.Value)
		case ir.TempVarDefNode:
			c.internTempSlot(x.Name)
			c.collectTokenValue(roomID, objNameID, x.Value)
		}
	}
}

func (c *compiler) collectScriptTokens(roomID, objNameID int, tokens []string) {
	for _, tok := range tokens {
		c.collectTokenValue(roomID, objNameID, tok)
	}
}

func (c *compiler) collectTokenValue(roomID, objNameID int, tok string) {
	if ir.IsTempVariableRefToken(tok) {
		c.internTempSlot(tok)
		return
	}
	if ir.IsVariableRefToken(tok) {
		c.collectVarToken(roomID, objNameID, tok)
		return
	}
	if strings.HasPrefix(tok, "@") && !strings.Contains(tok, "$") {
		c.internObjState(roomID, tok)
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "@") && !strings.Contains(tok, "$") && !strings.Contains(tok, "!") {
		parts := strings.SplitN(tok, "@", 2)
		rid := c.roomIDMap[ir.NormalizeNFC(parts[0][1:])]
		c.internObjState(rid, parts[1])
	}
}

func (c *compiler) collectVarToken(roomID, objNameID int, tok string) {
	if strings.HasPrefix(tok, "&") {
		c.internTempSlot(tok)
		return
	}
	if tok == "$_mud" || tok == "$_go" || tok == "$_js" || tok == "$_c" || tok == "$_z" || tok == "$_glulx" || tok == "$_php" || tok == "$_room" || tok == "$_input" || tok == "$_object" || tok == "$_focus" || tok == "$_name" || tok == "$_room_name" || tok == "$_object_name" || tok == "$_ai_mode" || tok == "$$_ai_mode" || tok == "$_player" || tok == "$$_player" || tok == "$_player_name" || tok == "$$_player_name" {
		return
	}
	if strings.HasSuffix(tok, "$_name") {
		return
	}
	if strings.HasSuffix(tok, "$_amount") || strings.HasSuffix(tok, "$_location") {
		idx := strings.LastIndex(tok, "$_")
		prefix := tok[:idx]
		if strings.HasPrefix(prefix, "@@") {
			c.internObjState(0, prefix[2:])
		} else if strings.HasPrefix(prefix, "@") {
			c.internObjState(roomID, prefix[1:])
		} else if strings.HasPrefix(prefix, "#") && strings.Contains(prefix, "@") {
			p := strings.SplitN(prefix, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(p[0][1:])]
			c.internObjState(rid, p[1])
		}
		return
	}
	if strings.HasPrefix(tok, "$$") {
		c.internVarName(tok[2:])
		return
	}
	if strings.HasPrefix(tok, "@@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[2:], "$", 2)
		c.internObjName(parts[0])
		c.internVarName(parts[1])
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok, "$", 2)
		path, vname := parts[0], parts[1]
		c.internVarName(vname)
		if strings.Contains(path, "@") {
			sp := strings.SplitN(path, "@", 2)
			c.internObjName(sp[1])
		}
		return
	}
	if strings.HasPrefix(tok, "@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[1:], "$", 2)
		c.internObjName(parts[0])
		c.internVarName(parts[1])
		return
	}
	if strings.HasPrefix(tok, "$") {
		c.internVarName(tok[1:])
	}
}

func (c *compiler) allocFunc() int {
	id := len(c.funcs)
	c.funcs = append(c.funcs, nil)
	return id
}

func (c *compiler) compileRoutines() {
	c.wordBodyFns = make([]int, len(c.wordReg.Bodies))
	for i, wb := range c.wordReg.Bodies {
		id := c.allocFunc()
		c.wordBodyFns[i] = id
		if wb.RoomName == "" && wb.ObjName == "" {
			c.customWordFns[wb.Name] = id
		}
	}
	for i, wb := range c.wordReg.Bodies {
		rid := 0
		if wb.RoomName != "" {
			rid = c.roomIDMap[wb.RoomName]
		}
		oid := 0
		if wb.ObjName != "" {
			oid = c.internObjName(wb.ObjName)
		}
		c.compileFunctionInto(c.wordBodyFns[i], rid, oid, wb.Body)
	}

	for cbName, body := range c.proj.Callbacks {
		c.callbackFns[cbName] = c.compileFunction(0, 0, body)
	}
	for k, nodes := range c.proj.MessageHandlers {
		if len(nodes) > 0 {
			c.msgFns[k] = c.compileFunction(0, 0, nodes)
		}
	}

	globalRanges := make(map[string][2]int)
	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		entries := c.expandObjectAlts(0, obj)
		base := len(c.objs)
		ci := obj.CanonAlt
		if ci < 0 || ci >= len(entries) {
			ci = 0
		}
		globalRanges[objKey] = [2]int{base, len(entries)}
		c.globalObjMap[strings.ToLower(obj.Name)] = base + ci
		for i, ap := range obj.AltPrimaries {
			if i != ci && ap != "" {
				c.globalObjMap[strings.ToLower(ap)] = base + ci
			}
		}
		c.objs = append(c.objs, entries...)
	}
	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		if obj.Parent != "" {
			if pIdx, ok := c.globalObjMap[strings.ToLower(obj.Parent)]; ok {
				r := globalRanges[objKey]
				for idx := r[0]; idx < r[0]+r[1]; idx++ {
					c.objs[idx].ParentObjID = pIdx
				}
			}
		}
	}

	for idx, rName := range c.proj.RoomOrder {
		rid := idx + 1
		r := c.proj.Rooms[rName]

		if len(r.OnEnter) > 0 {
			c.rooms[idx].EnterFn = c.compileFunction(rid, 0, r.OnEnter)
		}
		if len(r.OnExit) > 0 {
			c.rooms[idx].ExitFn = c.compileFunction(rid, 0, r.OnExit)
		}
		c.rooms[idx].DescFn = c.compileFunction(rid, 0, r.Body)

		for k, v := range r.TempVariables {
			c.rooms[idx].SeedTemps = append(c.rooms[idx].SeedTemps, TempSeed{
				Slot: c.internTempSlot(k),
				Val:  c.parseLiteral(v),
			})
		}
		for _, obj := range r.Objects {
			if obj.Parent != "" {
				var chain []*ir.ObjectDef
				visited := make(map[string]bool)
				curr := strings.ToLower(obj.Parent)
				for depth := 0; curr != "" && depth < 32; depth++ {
					if visited[curr] {
						break
					}
					visited[curr] = true
					pObj, ok := c.proj.GlobalObjects[curr]
					if !ok {
						break
					}
					chain = append(chain, pObj)
					curr = strings.ToLower(pObj.Parent)
				}
				for i := len(chain) - 1; i >= 0; i-- {
					for k, v := range chain[i].TempVariables {
						c.rooms[idx].SeedTemps = append(c.rooms[idx].SeedTemps, TempSeed{
							Slot: c.internTempSlot(k),
							Val:  c.parseLiteral(v),
						})
					}
				}
			}
			for k, v := range obj.TempVariables {
				c.rooms[idx].SeedTemps = append(c.rooms[idx].SeedTemps, TempSeed{
					Slot: c.internTempSlot(k),
					Val:  c.parseLiteral(v),
				})
			}
		}

		c.rooms[idx].ObjStart = len(c.roomObjIndices)
		for i := range r.Objects {
			obj := &r.Objects[i]
			entries := c.expandObjectAlts(rid, obj)
			for _, jo := range entries {
				if obj.Parent != "" {
					if pIdx, ok := c.globalObjMap[strings.ToLower(obj.Parent)]; ok {
						jo.ParentObjID = pIdx
					}
				}
				oidx := len(c.objs)
				c.objs = append(c.objs, jo)
				c.roomObjIndices = append(c.roomObjIndices, oidx)
			}
		}
		c.rooms[idx].ObjCount = len(c.roomObjIndices) - c.rooms[idx].ObjStart

		c.rooms[idx].CmdStart = len(c.cmds)
		for i := range r.Commands {
			c.compileCommand(rid, 0, &r.Commands[i])
		}
		c.rooms[idx].CmdCount = len(c.cmds) - c.rooms[idx].CmdStart
		if c.rooms[idx].CmdCount > 1 {
			rseg := c.cmds[c.rooms[idx].CmdStart : c.rooms[idx].CmdStart+c.rooms[idx].CmdCount]
			sort.SliceStable(rseg, func(i, j int) bool { return rseg[i].PatLen > rseg[j].PatLen })
		}
	}

	c.globalCmdStart = len(c.cmds)
	for i := range c.proj.GlobalCommands {
		c.compileCommand(0, 0, &c.proj.GlobalCommands[i])
	}
	c.globalCmdCount = len(c.cmds) - c.globalCmdStart

	seg := c.cmds[c.globalCmdStart : c.globalCmdStart+c.globalCmdCount]
	sort.SliceStable(seg, func(i, j int) bool { return seg[i].PatLen > seg[j].PatLen })
}

func (c *compiler) expandObjectAlts(roomID int, obj *ir.ObjectDef) []Obj {
	base := c.compileObject(roomID, obj)
	if len(obj.Alts) <= 1 {
		return []Obj{base}
	}
	ci := obj.CanonAlt
	if ci < 0 || ci >= len(obj.Alts) {
		ci = 0
	}
	entries := make([]Obj, len(obj.Alts))
	for i := range obj.Alts {
		if i == ci {
			entries[i] = base
			continue
		}
		e := base
		e.MandStart = len(c.wordIDList)
		internalAlt := false
		for _, w := range obj.Alts[i] {
			if isInternalObjectWord(w) {
				internalAlt = true
				break
			}
		}
		if internalAlt {
			e.NameWordID = 0
			e.MandCount = 0
			e.OptStart = len(c.wordIDList)
			e.OptCount = 0
		} else {
			for _, w := range obj.Alts[i] {
				if wid := c.internWord(w); wid != 0 {
					c.wordIDList = append(c.wordIDList, wid)
				}
			}
			e.MandCount = len(c.wordIDList) - e.MandStart
			var opts []string
			if i < len(obj.AltOptionals) {
				opts = obj.AltOptionals[i]
			}
			e.OptStart = len(c.wordIDList)
			for _, w := range opts {
				if wid := c.internWord(w); wid != 0 {
					c.wordIDList = append(c.wordIDList, wid)
				}
			}
			e.OptCount = len(c.wordIDList) - e.OptStart
		}
		entries[i] = e
	}
	return entries
}

func (c *compiler) compileObject(roomID int, obj *ir.ObjectDef) Obj {
	oid := c.internObjName(obj.Name)
	stateID := c.internObjState(roomID, obj.Name)

	descFn := -1
	if len(obj.Body) > 0 {
		descFn = c.compileFunction(roomID, oid, obj.Body)
	}
	guardFn := c.compileGuards(roomID, oid, obj.Guards)

	mandStart := len(c.wordIDList)
	internalBase := isInternalObjectWord(obj.Name)
	for _, w := range obj.Names {
		if isInternalObjectWord(w) {
			internalBase = true
			break
		}
	}
	mandCount := 0
	optStart := len(c.wordIDList)
	optCount := 0
	nameWordID := 0
	if !internalBase {
		nameWordID = c.internWord(obj.Name)
		for _, w := range obj.Names {
			if wid := c.internWord(w); wid != 0 {
				c.wordIDList = append(c.wordIDList, wid)
			}
		}
		mandCount = len(c.wordIDList) - mandStart
		optStart = len(c.wordIDList)
		for _, w := range obj.OptionalNames {
			if wid := c.internWord(w); wid != 0 {
				c.wordIDList = append(c.wordIDList, wid)
			}
		}
		optCount = len(c.wordIDList) - optStart
	}

	cmdStart := len(c.cmds)
	for i := range obj.Commands {
		c.compileCommand(roomID, oid, &obj.Commands[i])
	}
	cmdCount := len(c.cmds) - cmdStart

	return Obj{
		NameID:      oid,
		NameWordID:  nameWordID,
		StateID:     stateID,
		RoomID:      roomID,
		DescFn:      descFn,
		GuardFn:     guardFn,
		ParentObjID: -1,
		MandStart:   mandStart,
		MandCount:   mandCount,
		OptStart:    optStart,
		OptCount:    optCount,
		CmdStart:    cmdStart,
		CmdCount:    cmdCount,
	}
}

func (c *compiler) compileCommand(roomID, objNameID int, cmd *ir.CommandDef) {
	bodyFn := c.compileFunction(roomID, objNameID, cmd.Body)
	guardFn := c.compileGuards(roomID, objNameID, cmd.Guards)

	for _, aliasWords := range cmd.Aliases {
		patStart := len(c.patterns)
		for _, tok := range aliasWords {
			if spec, ok := ir.ParsePlaceholderSpec(tok); ok {
				vID := c.internVarName(spec.VarName)
				switch spec.Type {
				case "number", "float":
					c.patterns = append(c.patterns, PatItem{Kind: 2, Val: vID})
				case "object":
					c.patterns = append(c.patterns, PatItem{Kind: 3, Val: vID})
				case "text":
					c.patterns = append(c.patterns, PatItem{Kind: 4, Val: vID})
				default:
					c.patterns = append(c.patterns, PatItem{Kind: 1, Val: vID})
				}
				continue
			}
			wid := c.internWord(tok)
			c.patterns = append(c.patterns, PatItem{Kind: 0, Val: wid})
		}
		c.cmds = append(c.cmds, Cmd{
			PatStart:  patStart,
			PatLen:    len(c.patterns) - patStart,
			GuardFn:   guardFn,
			BodyFn:    bodyFn,
			RoomID:    roomID,
			ObjNameID: objNameID,
		})
	}
}

type fnBuilder struct {
	c         *compiler
	ins       []Instr
	loopStack []*loopCtx
}

func (b *fnBuilder) emit(in Instr) int {
	idx := len(b.ins)
	b.ins = append(b.ins, in)
	return idx
}

func (b *fnBuilder) patch(ref patchRef, val int) {
	if ref.field == 0 {
		b.ins[ref.insIdx].A = val
	} else {
		b.ins[ref.insIdx].B = val
	}
}

func (c *compiler) compileGuards(roomID, objNameID int, guards []ir.GuardBranch) int {
	if len(guards) == 0 {
		return -1
	}
	id := c.allocFunc()
	b := &fnBuilder{c: c}
	for _, g := range guards {
		for _, pf := range g.PriorFalse {
			b.emit(Instr{Op: OpClearStack})
			b.emitTokens(roomID, objNameID, pf)
			b.emit(Instr{Op: OpGuardNot})
		}
		if g.Cond != nil {
			b.emit(Instr{Op: OpClearStack})
			b.emitTokens(roomID, objNameID, g.Cond)
			b.emit(Instr{Op: OpGuardReq})
		}
	}
	c.funcs[id] = b.ins
	return id
}

func (c *compiler) compileFunction(roomID, objNameID int, nodes []ir.Node) int {
	id := c.allocFunc()
	c.compileFunctionInto(id, roomID, objNameID, nodes)
	return id
}

func (c *compiler) compileFunctionInto(id, roomID, objNameID int, nodes []ir.Node) {
	b := &fnBuilder{c: c}
	b.emitNodes(roomID, objNameID, nodes)
	c.funcs[id] = b.ins
}

func (b *fnBuilder) emitFlowCheck() {
	if len(b.loopStack) > 0 {
		top := b.loopStack[len(b.loopStack)-1]
		idx := b.emit(Instr{Op: OpFlowCheck, A: -1, B: -1, Flag: top.isIter})
		top.breakPatches = append(top.breakPatches, patchRef{insIdx: idx, field: 0})
		if top.isIter {
			top.contPatches = append(top.contPatches, patchRef{insIdx: idx, field: 1})
		} else {
			b.ins[idx].B = top.contPC
		}
	} else {
		b.emit(Instr{Op: OpFlowCheck, A: -1, B: -1, Flag: false})
	}
}

func (b *fnBuilder) emitNodes(roomID, objNameID int, nodes []ir.Node) {
	for _, n := range nodes {
		switch x := n.(type) {
		case ir.TextNode:
			b.emit(Instr{Op: OpLineStart})
			for _, p := range x.Parts {
				switch p.Kind {
				case ir.TextLit:
					b.emit(Instr{Op: OpText, Str: p.Value})
				case ir.TextNewline:
					b.emit(Instr{Op: OpNewline, A: p.Count})
				case ir.TextVar:
					b.emitPushVarRef(roomID, objNameID, p.Value)
					b.emit(Instr{Op: OpPrintPop})
				case ir.TextStylePart:
					if b.c.opts.Tags {
						b.emit(Instr{Op: OpText, Str: p.Value})
					}
				}
			}
			b.emit(Instr{Op: OpLineEnd, Flag: x.SuppressNewline})

		case ir.ScriptNode:
			if x.ClearStack {
				b.emit(Instr{Op: OpClearStack})
			}
			b.emitTokens(roomID, objNameID, x.Tokens)

		case ir.VarDefNode:
			if strings.EqualFold(x.Name, "_location") {
				continue
			}
			b.emitPushToken(roomID, objNameID, x.Value, false)
			slot := b.c.internPersistSlot(roomID, objNameID, x.Name)
			b.emit(Instr{Op: OpPushRef, A: TyVarRef, B: slot})
			b.emit(Instr{Op: OpWord, Str: "set"})

		case ir.TempVarDefNode:
			b.emitPushToken(roomID, objNameID, x.Value, true)
			b.emitPushVarRef(roomID, objNameID, "&"+x.Name)
			b.emit(Instr{Op: OpWord, Str: "set"})

		case ir.IfChainNode:
			var endJumps []int
			for idx, br := range x.Branches {
				if br.CondTokens == nil {
					b.emitNodes(roomID, objNameID, br.Body)
					break
				}
				b.emit(Instr{Op: OpClearStack})
				b.emitTokens(roomID, objNameID, br.CondTokens)
				jzIdx := b.emit(Instr{Op: OpJz, A: -1})
				b.emitNodes(roomID, objNameID, br.Body)
				if idx+1 < len(x.Branches) {
					endJumps = append(endJumps, b.emit(Instr{Op: OpJmp, A: -1}))
				}
				b.ins[jzIdx].A = len(b.ins)
			}
			endPC := len(b.ins)
			for _, ji := range endJumps {
				b.ins[ji].A = endPC
			}

		case ir.WhileNode:
			topPC := len(b.ins)
			ctx := &loopCtx{isIter: false, contPC: topPC}
			b.loopStack = append(b.loopStack, ctx)
			b.emit(Instr{Op: OpClearStack})
			b.emitTokens(roomID, objNameID, x.CondTokens)
			jzIdx := b.emit(Instr{Op: OpJz, A: -1})
			b.emitNodes(roomID, objNameID, x.Body)
			b.emit(Instr{Op: OpJmp, A: topPC})
			endPC := len(b.ins)
			b.ins[jzIdx].A = endPC
			for _, p := range ctx.breakPatches {
				b.patch(p, endPC)
			}
			b.loopStack = b.loopStack[:len(b.loopStack)-1]

		case ir.IterLoopNode:
			vID := b.c.internVarName(x.VarName)
			b.emit(Instr{Op: OpClearStack})
			b.emitTokens(roomID, objNameID, x.ExprTokens)
			enterIdx := b.emit(Instr{Op: OpIterEnter, A: vID, B: -1})
			topPC := len(b.ins)
			ctx := &loopCtx{isIter: true}
			b.loopStack = append(b.loopStack, ctx)
			b.emitNodes(roomID, objNameID, x.Body)
			contPC := len(b.ins)
			b.emit(Instr{Op: OpIterNext, A: topPC})
			endPC := len(b.ins)
			b.ins[enterIdx].B = endPC
			for _, p := range ctx.breakPatches {
				b.patch(p, endPC)
			}
			for _, p := range ctx.contPatches {
				b.patch(p, contPC)
			}
			b.loopStack = b.loopStack[:len(b.loopStack)-1]

		case ir.InputNode:
			if x.Prompt != nil {
				b.emitNodes(roomID, objNameID, []ir.Node{*x.Prompt})
			}
			b.emit(Instr{Op: OpClearStack})
			switch x.Spec.Type {
			case "text":
				b.emit(Instr{Op: OpWord, Str: "input"})
			case "word":
				b.emit(Instr{Op: OpWord, Str: "input_word"})
			case "number":
				minTok := "-2147483647"
				if x.Spec.HasMin {
					minTok = x.Spec.MinExpr
				}
				maxTok := "2147483647"
				if x.Spec.HasMax {
					maxTok = x.Spec.MaxExpr
				}
				b.emitPushToken(roomID, objNameID, minTok, false)
				b.emitPushToken(roomID, objNameID, maxTok, false)
				b.emit(Instr{Op: OpWord, Str: "input_number"})
			case "float":
				minTok := "-1e30"
				if x.Spec.HasMin {
					minTok = x.Spec.MinExpr
				}
				maxTok := "1e30"
				if x.Spec.HasMax {
					maxTok = x.Spec.MaxExpr
				}
				b.emitPushToken(roomID, objNameID, minTok, false)
				b.emitPushToken(roomID, objNameID, maxTok, false)
				b.emit(Instr{Op: OpWord, Str: "input_float"})
			case "password":
				b.emit(Instr{Op: OpWord, Str: "input_password"})
			default:
				b.emit(Instr{Op: OpWord, Str: "input"})
			}
			b.emitPushVarRef(roomID, objNameID, x.Spec.VarRef)
			b.emit(Instr{Op: OpWord, Str: "set"})

		case ir.ChoiceNode:
			ch := Choice{Prompt: x.Prompt}
			for _, opt := range x.Options {
				condFn := -1
				if len(opt.CondTokens) > 0 {
					condFn = b.c.allocFunc()
					cb := &fnBuilder{c: b.c}
					cb.emitTokens(roomID, objNameID, opt.CondTokens)
					b.c.funcs[condFn] = cb.ins
				}
				bodyFn := b.c.compileFunction(roomID, objNameID, opt.Body)
				hdr := opt.Header
				key := strings.ToLower(opt.Key)
				val := opt.Key
				full := strings.ToLower(opt.FullText)
				if opt.AutoNum {
					hdr = opt.Description
					key = "0"
					val = opt.Value
					full = ""
				}
				ch.Options = append(ch.Options, ChoiceOpt{
					Header:  hdr,
					Key:     key,
					Value:   val,
					AutoNum: opt.AutoNum,
					Full:    full,
					Desc:    strings.ToLower(opt.Description),
					CondFn:  condFn,
					BodyFn:  bodyFn,
				})
			}
			chIdx := len(b.c.choices)
			b.c.choices = append(b.c.choices, ch)
			b.emit(Instr{Op: OpChoice, A: chIdx})
			b.emitFlowCheck()
		}
	}
}

func (b *fnBuilder) emitTokens(roomID, objNameID int, tokens []string) {
	blockDepth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		word := tokens[i]
		if word == ")" {
			b.emit(Instr{Op: OpBlockOpen})
			blockDepth++
			continue
		}
		if word == "(" {
			b.emit(Instr{Op: OpBlockClose})
			blockDepth--
			continue
		}
		b.emitWord(roomID, objNameID, word, blockDepth)
	}
}

func (b *fnBuilder) emitWord(roomID, objNameID int, word string, blockDepth int) {
	if strings.Contains(word, "..") {
		parts := strings.Split(word, "..")
		if len(parts) == 2 {
			start, err1 := strconv.Atoi(parts[0])
			end, err2 := strconv.Atoi(parts[1])
			if err1 == nil && err2 == nil {
				var seq []int
				curr := start
				if start <= end {
					for curr <= end {
						seq = append(seq, curr)
						curr++
					}
				} else {
					for curr >= end {
						seq = append(seq, curr)
						curr--
					}
				}
				for k := len(seq) - 1; k >= 0; k-- {
					b.emit(Instr{Op: OpPushLit, A: TyNum, Num: float64(seq[k])})
				}
				return
			}
		}
	}

	if ir.IsValueOrRefLiteral(word) {
		b.emitPushToken(roomID, objNameID, word, false)
		return
	}

	switch word {
	case "stack_clear":
		b.emit(Instr{Op: OpClearStack})
	case "break":
		if blockDepth > 0 {
			b.emit(Instr{Op: OpBlockUnwind, A: blockDepth})
		}
		if len(b.loopStack) > 0 {
			top := b.loopStack[len(b.loopStack)-1]
			if top.isIter {
				b.emit(Instr{Op: OpIterPop})
			}
			j := b.emit(Instr{Op: OpJmp, A: -1})
			top.breakPatches = append(top.breakPatches, patchRef{insIdx: j, field: 0})
		} else {
			b.emit(Instr{Op: OpFlow, A: 1})
		}
	case "continue":
		if blockDepth > 0 {
			b.emit(Instr{Op: OpBlockUnwind, A: blockDepth})
		}
		if len(b.loopStack) > 0 {
			top := b.loopStack[len(b.loopStack)-1]
			if top.isIter {
				j := b.emit(Instr{Op: OpJmp, A: -1})
				top.contPatches = append(top.contPatches, patchRef{insIdx: j, field: 0})
			} else {
				b.emit(Instr{Op: OpJmp, A: top.contPC})
			}
		} else {
			b.emit(Instr{Op: OpFlow, A: 2})
		}
	case "return":
		if blockDepth > 0 {
			b.emit(Instr{Op: OpBlockUnwind, A: blockDepth})
		}
		b.emit(Instr{Op: OpFlow, A: 3})
	case "goto", "look", "reset", "quit", "save", "load",
		"stack", "stack_size", "dup", "drop", "swap", "over", "print",
		"not", "and", "or", "and_all", "or_all", "and_n", "or_n",
		"+", "-", "*", "/", "mod", "min", "max", "floor", "abs", "time_ms", "random", "pick",
		"str_concat", "str_contains", "str_len", "str_lower", "str_upper",
		"str_trim", "str_starts_with", "str_ends_with", "str_split", "to_number",
		"=", "!=", ">", "<", ">=", "<=",
		"player_inventory", "player_inventory_print", "ambiguous_objects", "player_set", "player_take", "player_drop", "player_use", "player_has",
		"object_move", "object_hide", "object_show",
		"object_parent", "object_inside", "object_count", "object_children", "object_children_print",
		"object_moved", "object_describe",
		"objects_here",
		"room_name", "object_name", "current_room_name", "current_object_name",
		"set", "get", "unset", "exists", "call", "word_of":
		b.emit(Instr{Op: OpWord, Str: word})
	case "object_holder":
		if b.c.opts.AllowMudWords {
			b.emit(Instr{Op: OpWord, Str: "object_holder"})
		} else {
			b.emit(Instr{Op: OpWord, Str: "drop"})
			b.emit(Instr{Op: OpPushLit, A: TyStr, Str: ""})
		}
	case "mud_say", "mud_emote", "mud_broadcast", "mud_whisper", "mud_give", "mud_online", "mud_players_here",
		"mud_login", "mud_logout", "mud_create_user", "mud_delete_user",
		"mud_change_username", "mud_change_password":
		if b.c.opts.AllowMudWords {
			b.emit(Instr{Op: OpWord, Str: word})
		} else {
			b.c.warnOnce("mud_word_"+word, fmt.Sprintf("MUD word %q is not supported in %s mode", word, b.c.opts.TargetName))
			b.emit(Instr{Op: OpWord, Str: "mud_unsupported"})
		}
	default:
		curRoomName := ""
		if roomID > 0 && roomID <= len(b.c.proj.RoomOrder) {
			curRoomName = b.c.proj.RoomOrder[roomID-1]
		}
		curObjName := ""
		if objNameID > 0 && objNameID < len(b.c.objNames) {
			curObjName = b.c.objNames[objNameID]
		}
		if pt, ok := ir.ParseWordCallTarget(word); ok {
			if pt.Kind == ir.WordTargetBare {
				if b.c.wordReg.HasScoped[pt.WordName] {
					nid := b.c.wordReg.InternName(pt.WordName)
					b.emit(Instr{Op: OpCallBubble, A: nid})
					return
				}
				if did := b.c.wordReg.GlobalDispatch[pt.WordName]; did > 0 {
					b.emit(Instr{Op: OpCallDispatch, A: did})
					return
				}
			} else if did := b.c.wordReg.ResolveTarget(curRoomName, curObjName, pt); did > 0 {
				b.emit(Instr{Op: OpCallDispatch, A: did})
				return
			}
			b.c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found", word))
			b.emit(Instr{Op: OpErr, Str: fmt.Sprintf("ERROR: Word '%s' not found.", word)})
			return
		}
		wLower := strings.ToLower(ir.NormalizeNFC(word))
		if b.c.wordReg.HasScoped[wLower] {
			nid := b.c.wordReg.InternName(wLower)
			b.emit(Instr{Op: OpCallBubble, A: nid})
			return
		}
		if did := b.c.wordReg.GlobalDispatch[wLower]; did > 0 {
			b.emit(Instr{Op: OpCallDispatch, A: did})
			return
		}
		b.c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found in built-ins or ^ definitions", word))
		b.emit(Instr{Op: OpErr, Str: fmt.Sprintf("ERROR: Word '%s' not found.", word)})
	}
}

func (b *fnBuilder) emitPushToken(roomID, objNameID int, tok string, resolveNow bool) {
	if ir.IsWordRefToken(tok) {
		curRoomName := ""
		if roomID > 0 && roomID <= len(b.c.proj.RoomOrder) {
			curRoomName = b.c.proj.RoomOrder[roomID-1]
		}
		curObjName := ""
		if objNameID > 0 && objNameID < len(b.c.objNames) {
			curObjName = b.c.objNames[objNameID]
		}
		if pt, ok := ir.ParseWordRefTarget(tok); ok && pt.Kind == ir.WordTargetBare && b.c.wordReg.HasScoped[pt.WordName] {
			nid := b.c.wordReg.InternName(pt.WordName)
			b.emit(Instr{Op: OpPushBubbleRef, A: nid})
			return
		}
		val := b.c.wordReg.ResolveRefValue(curRoomName, curObjName, tok)
		b.emit(Instr{Op: OpPushLit, A: TyWordRef, B: val})
		return
	}
	if ir.IsVariableRefToken(tok) || ir.IsTempVariableRefToken(tok) {
		b.emitPushVarRef(roomID, objNameID, tok)
		if resolveNow {
			b.emit(Instr{Op: OpResolveTop})
		}
		return
	}
	lv := b.c.parseLiteral(tok)
	b.emit(Instr{Op: OpPushLit, A: lv.Ty, Num: lv.Num, B: lv.ID, Str: lv.Str})
}

func (b *fnBuilder) emitPushVarRef(roomID, objNameID int, tok string) {
	if strings.HasPrefix(tok, "&") {
		slot := b.c.internTempSlot(tok)
		b.emit(Instr{Op: OpPushRef, A: TyTempVarRef, B: slot})
		return
	}
	if tok == "$_ai_mode" || tok == "$$_ai_mode" {
		b.emit(Instr{Op: OpPushLit, A: TyStr, Str: "off"})
		return
	}
	if tok == "$_player" || tok == "$$_player" {
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysPlayer << 16})
		return
	}
	if tok == "$_player_name" || tok == "$$_player_name" {
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysPlayerName << 16})
		return
	}
	if tok == "$_mud_user" || tok == "$$_mud_user" {
		if b.c.opts.AllowMudWords {
			b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysMudUser << 16})
		} else {
			b.emit(Instr{Op: OpPushLit, A: TyStr, Str: ""})
		}
		return
	}
	switch tok {
	case "$_mud":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysMud << 16})
		return
	case "$_go":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysGo << 16})
		return
	case "$_js":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysJS << 16})
		return
	case "$_c":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysC << 16})
		return
	case "$_z":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysZ << 16})
		return
	case "$_glulx":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysGlulx << 16})
		return
	case "$_php":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysPHP << 16})
		return
	case "$_room":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysRoom << 16})
		return
	case "$_input":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysInput << 16})
		return
	case "$_object":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysObject << 16})
		return
	case "$_focus":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysFocus << 16})
		return
	case "$_name":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysName << 16})
		return
	case "$_room_name":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysRoomName << 16})
		return
	case "$_object_name":
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: SysObjectName << 16})
		return
	}
	if strings.HasSuffix(tok, "$_name") {
		prefix := strings.TrimSuffix(tok, "$_name")
		name := ""
		if strings.HasPrefix(prefix, "#") {
			if at := strings.LastIndex(prefix, "@"); at >= 0 {
				name = b.c.proj.ObjectDisplayNameByName(prefix[:at], prefix[at+1:])
			} else {
				name = b.c.proj.RoomDisplayName(prefix)
			}
		} else if strings.HasPrefix(prefix, "@") {
			globalOnly := strings.HasPrefix(prefix, "@@")
			roomName := ""
			if !globalOnly && roomID > 0 && roomID <= len(b.c.proj.RoomOrder) {
				roomName = b.c.proj.RoomOrder[roomID-1]
			}
			clean := strings.TrimPrefix(strings.TrimPrefix(prefix, "@"), "@")
			name = b.c.proj.ObjectDisplayNameByName(roomName, clean)
		} else {
			name = b.c.proj.ObjectDisplayNameByName("", prefix)
		}
		b.emit(Instr{Op: OpPushLit, A: TyStr, Str: name})
		return
	}
	if strings.HasSuffix(tok, "$_amount") || strings.HasSuffix(tok, "$_location") {
		var sysKind int
		var suffix string
		if strings.HasSuffix(tok, "$_amount") {
			sysKind = SysAmount
			suffix = "$_amount"
		} else {
			sysKind = SysLocation
			suffix = "$_location"
		}
		prefix := strings.TrimSuffix(tok, suffix)
		var stateID int
		if prefix == "" {
			stateID = 0xFFFF
		} else if strings.HasPrefix(prefix, "@@") {
			stateID = b.c.internObjState(0, prefix[2:])
		} else if strings.HasPrefix(prefix, "@") {
			stateID = b.c.internObjState(roomID, prefix[1:])
		} else if strings.HasPrefix(prefix, "#") && strings.Contains(prefix, "@") {
			p := strings.SplitN(prefix, "@", 2)
			rid := b.c.roomIDMap[ir.NormalizeNFC(p[0][1:])]
			stateID = b.c.internObjState(rid, p[1])
		}
		b.emit(Instr{Op: OpPushRef, A: TySysVar, B: (sysKind << 16) | stateID})
		return
	}
	if strings.HasPrefix(tok, "$$") {
		slot := b.c.lookupPersistSlot(0, 0, tok[2:])
		b.emit(Instr{Op: OpPushRef, A: TyVarRef, B: slot})
		return
	}
	if strings.HasPrefix(tok, "@@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[2:], "$", 2)
		slot := b.c.lookupPersistSlot(0, b.c.internObjName(parts[0]), parts[1])
		b.emit(Instr{Op: OpPushRef, A: TyVarRef, B: slot})
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok, "$", 2)
		path, vname := parts[0], parts[1]
		var slot int
		if strings.Contains(path, "@") {
			sp := strings.SplitN(path, "@", 2)
			rid := b.c.roomIDMap[ir.NormalizeNFC(sp[0][1:])]
			slot = b.c.lookupPersistSlot(rid, b.c.internObjName(sp[1]), vname)
		} else {
			rid := b.c.roomIDMap[ir.NormalizeNFC(path[1:])]
			slot = b.c.lookupPersistSlot(rid, 0, vname)
		}
		b.emit(Instr{Op: OpPushRef, A: TyVarRef, B: slot})
		return
	}
	if strings.HasPrefix(tok, "@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[1:], "$", 2)
		refID := b.c.internObjVarRef(parts[0], parts[1])
		b.emit(Instr{Op: OpPushRef, A: TyObjVarRef, B: refID})
		return
	}
	vnID := b.c.internVarName(tok[1:])
	b.emit(Instr{Op: OpPushRef, A: TyDynVarRef, B: vnID})
}

func (c *compiler) buildProgram() *Program {
	startRoomName := c.proj.ResolveStartRoom(c.opts.MudMode)
	startRoomID := c.roomIDMap[startRoomName]
	if startRoomID == 0 && c.opts.MudMode {
		startRoomID = c.roomIDMap["_main"]
	}
	if startRoomID == 0 && len(c.rooms) > 0 {
		startRoomID = 1
	}

	playerObjID := c.internObjName("_player")
	playerStateID := c.internObjState(0, "_player")
	c.objStates[playerStateID].InitLoc = startRoomID
	c.sortObjStates()

	promptStr := "> "
	if p, ok := c.proj.Config["_prompt"]; ok {
		promptStr = p
	}
	_, hasEmpty := c.proj.Config["_message_empty_input"]
	describeRoomObjects := true
	if val, ok := c.proj.Config["_describe_room_objects"]; ok {
		describeRoomObjects = strings.EqualFold(strings.TrimSpace(val), "true") || strings.TrimSpace(val) == "1"
	}
	describeDroppedObjects := false
	if val, ok := c.proj.Config["_describe_dropped_objects"]; ok {
		describeDroppedObjects = strings.EqualFold(strings.TrimSpace(val), "true") || strings.TrimSpace(val) == "1"
	}
	describeRoomPlayers := true
	if val, ok := c.proj.Config["_mud_describe_room_players"]; ok {
		describeRoomPlayers = strings.EqualFold(strings.TrimSpace(val), "true") || strings.TrimSpace(val) == "1"
	}
	sharedDropOnLogout := false
	if val, ok := c.proj.Config["_mud_shared_drop_on_logout"]; ok {
		sharedDropOnLogout = strings.EqualFold(strings.TrimSpace(val), "true") || strings.TrimSpace(val) == "1"
	}
	statusEnabled := false
	if val, ok := c.proj.Config["_status"]; ok {
		statusEnabled = strings.EqualFold(strings.TrimSpace(val), "true")
	}

	roomWordID := c.internWord("room")
	if len(c.wordCanon) < len(c.words) {
		newCanon := make([]int, len(c.words))
		copy(newCanon, c.wordCanon)
		for id := 1; id < len(c.words); id++ {
			if newCanon[id] == 0 {
				if canon, ok := c.proj.Aliases[c.words[id]]; ok {
					newCanon[id] = c.wordMap[canon]
				} else {
					newCanon[id] = id
				}
			}
		}
		c.wordCanon = newCanon
	}
	roomCanonID := c.wordCanon[roomWordID]

	wordIgnore := make([]int, len(c.words))
	for id, w := range c.words {
		if c.proj.IgnoreSet[w] {
			wordIgnore[id] = 1
		}
	}
	objCmdCanons := make(map[int]bool)
	for _, w := range c.proj.ObjectCommandWords {
		if wid := c.wordMap[w]; wid != 0 {
			cw := c.wordCanon[wid]
			if cw == 0 {
				cw = wid
			}
			objCmdCanons[cw] = true
		}
	}
	wordIsObjCmd := make([]int, len(c.words))
	for id := range c.words {
		if id == 0 {
			continue
		}
		cw := c.wordCanon[id]
		if cw == 0 {
			cw = id
		}
		if objCmdCanons[cw] {
			wordIsObjCmd[id] = 1
		}
	}

	phraseAliases := make([]PhraseAlias, 0, len(c.proj.PhraseAliases))
	for _, pa := range c.proj.PhraseAliases {
		pat := make([]int, len(pa.Pattern))
		for i, w := range pa.Pattern {
			pat[i] = c.wordMap[w]
		}
		canon := make([]int, len(pa.Canonical))
		for i, w := range pa.Canonical {
			canon[i] = c.wordMap[w]
		}
		phraseAliases = append(phraseAliases, PhraseAlias{Pattern: pat, Canonical: canon})
	}
	splitAliases := make([]SplitAlias, 0, len(c.proj.SplitAliases))
	for _, sa := range c.proj.SplitAliases {
		canon := make([]int, len(sa.Canonical))
		for i, w := range sa.Canonical {
			canon[i] = c.wordMap[w]
		}
		splitAliases = append(splitAliases, SplitAlias{
			First:     c.wordMap[sa.First],
			Last:      c.wordMap[sa.Last],
			Canonical: canon,
		})
	}

	var wordParams []WordParam
	wordDispatches := make([]WordDispatch, len(c.wordReg.Dispatches)+1)
	for i, d := range c.wordReg.Dispatches {
		fnIdx := c.wordBodyFns[d.BodyID-1]
		rid := 0
		if d.RoomName != "" {
			rid = c.roomIDMap[d.RoomName]
		}
		oid := 0
		if d.ObjName != "" {
			oid = c.internObjName(d.ObjName)
		}
		wb := c.wordReg.Bodies[d.BodyID-1]
		pstart := len(wordParams)
		for _, p := range wb.Params {
			wordParams = append(wordParams, WordParam{
				TempSlot: c.internTempSlot(p.VarName),
				Type:     int(p.Type),
			})
		}
		wordDispatches[i+1] = WordDispatch{
			FnIdx:      fnIdx,
			ScopeKind:  int(d.ScopeKind),
			RoomID:     rid,
			ObjNameID:  oid,
			NameID:     d.NameID,
			SwitchCtx:  d.SwitchCtx,
			ParamStart: pstart,
			ParamCount: len(wb.Params),
			Variadic:   wb.Variadic,
		}
	}

	implicitParentID := -1
	if id, ok := c.globalObjMap[ir.ImplicitObjectParent]; ok {
		implicitParentID = id
	}

	return &Program{
		Proj:                   c.proj,
		Warnings:               c.warnings,
		ID:                     ir.EffectiveGameID(c.proj),
		Language:               c.proj.Language,
		StartRoomID:            startRoomID,
		PlayerStateID:          playerStateID,
		PlayerObjID:            playerObjID,
		RoomCanonID:            roomCanonID,
		ImplicitParentID:       implicitParentID,
		HasEmptyCfg:            hasEmpty,
		HasIgnore:              c.proj.HasIgnore,
		DescribeRoomObjects:    describeRoomObjects,
		DescribeDroppedObjects: describeDroppedObjects,
		DescribeRoomPlayers:    describeRoomPlayers,
		SharedDropOnLogout:     sharedDropOnLogout,
		Prompt:                 promptStr,
		StatusEnabled:          statusEnabled,
		TempSlotCmd:            c.tempMap["_command"],
		TempSlotObj:            c.tempMap["_object"],
		TempSlotObjs:           c.tempMap["_objects"],
		VarOpenID:              c.varOpenID,
		VarSysOpenID:           c.varSysOpenID,
		VarNames:               c.varNames,
		ObjNames:               c.objNames,
		PersistSpecs:           c.persistSpecs,
		PersistInit:            c.persistInit,
		ObjVarRefs:             c.objVarRefs,
		TempList:               c.tempList,
		Words:                  c.words,
		WordCanon:              c.wordCanon,
		WordIgnore:             wordIgnore,
		WordIsObjCmd:           wordIsObjCmd,
		PhraseAliases:          phraseAliases,
		SplitAliases:           splitAliases,
		WordIDList:             c.wordIDList,
		ObjStates:              c.objStates,
		ObjStateSort:           c.objStateSort,
		Objs:                   c.objs,
		RoomObjList:            c.roomObjIndices,
		Rooms:                  c.rooms,
		Patterns:               c.patterns,
		Cmds:                   c.cmds,
		GlobalCmdStart:         c.globalCmdStart,
		GlobalCmdCount:         c.globalCmdCount,
		Choices:                c.choices,
		Callbacks:              c.callbackFns,
		MsgFns:                 c.msgFns,
		WordParams:             wordParams,
		WordDispatches:         wordDispatches,
		Funcs:                  c.funcs,
	}
}
