package cgen

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/tagreg"
)

// CompileOptions configures compiling a .if game directory to ANSI C89 source.
type CompileOptions struct {
	GameDir    string
	OutputPath string
	WarnWriter io.Writer
	Tags       *bool // override $ _tags (default true)
}

// CompileResult describes the generated C source output.
type CompileResult struct {
	CSource    string
	Warnings   []string
	OutputPath string
	NumRooms   int
	NumObjects int
}

const (
	tyUnset      = 0
	tyNum        = 1
	tyBool       = 2
	tyStr        = 3
	tyRoom       = 4
	tyObj        = 5
	tyVarRef     = 6
	tyTempVarRef = 7
	tyDynVarRef  = 8
	tySysVar     = 9
	tyError      = 10
	tyObjVarRef  = 11
	tyWordRef    = 12
)

type objVarRefSpec struct {
	objNameID int
	varNameID int
}

const (
	sysMud        = 0
	sysRoom       = 1
	sysAmount     = 2
	sysLocation   = 3
	sysTaken      = 4
	sysInput      = 5
	sysObject     = 6
	sysFocus      = 7
	sysName       = 8
	sysRoomName   = 9
	sysObjectName = 10
	sysGo         = 11
	sysJS         = 12
	sysC          = 13
	sysZ          = 14
	sysGlulx      = 15
)

type varScopeSpec struct {
	roomID    int
	objNameID int
	varNameID int
}

type objStateSpec struct {
	roomID    int
	objNameID int
	display   string
	label     string
	initLoc   int
}

type patItem struct {
	kind int // 0=wordID, 1=<word$varNameID>, 2=<number$varNameID>, 3=<object$varNameID>, 4=<text$varNameID>
	val  int
}

type cCmd struct {
	patStart  int
	patLen    int
	guardFn   string
	bodyFn    string
	roomID    int
	objNameID int
}

type cObj struct {
	nameID      int
	nameWordID  int
	stateID     int
	roomID      int
	descFn      string
	guardFn     string
	parentObjID int
	mandStart   int
	mandCount   int
	optStart    int
	optCount    int
	cmdStart    int
	cmdCount    int
}

type cRoom struct {
	id         int
	name       string
	label      string
	enterFn    string
	exitFn     string
	descFn     string
	seedTempFn string
	objStart   int
	objCount   int
	cmdStart   int
	cmdCount   int
}

type cChoiceOpt struct {
	header  string
	key     string
	value   string
	autoNum int
	full    string
	desc    string
	condFn  string
	bodyFn  string
}

type cChoice struct {
	sym     string
	prompt  string
	options []cChoiceOpt
}

type cLiteralVal struct {
	ty  int
	num float64
	id  int
	str string
}

type compiler struct {
	proj     *ir.GameProject
	warnings []string
	warnSeen map[string]bool
	tags     bool

	varNameMap map[string]int
	varNames   []string

	objNameMap map[string]int
	objNames   []string // 1-based; 0 = ""

	persistMap   map[varScopeSpec]int
	persistSpecs []varScopeSpec
	persistInit  []cLiteralVal

	objVarRefMap map[string]int
	objVarRefs   []objVarRefSpec

	tempMap  map[string]int
	tempList []string

	objStateMap  map[objStateKey]int
	objStates    []objStateSpec
	objStateSort []int
	globalObjMap map[string]int

	varOpenID    int
	varSysOpenID int

	wordMap   map[string]int // 1-based lowercase surface word
	words     []string
	wordCanon []int

	roomIDMap map[string]int
	rooms     []cRoom

	objs           []cObj
	roomObjIndices []int
	cmds           []cCmd
	patterns       []patItem
	wordIDList     []int
	globalCmdStart int
	globalCmdCount int

	customWordFns map[string]string
	wordReg       *ir.WordRegistry
	wordBodyFns   []string // 1-indexed via wordBodyFns[bodyID-1]
	callbackFns   map[string]string
	msgFns        map[string]string
	choices       []cChoice

	fnDecls strings.Builder
	fnDefs  strings.Builder

	fnCounter      int
	guardCounter   int
	cmdBodyCounter int
	choiceCounter  int
	lblCounter     int
	loopStack      []*cLoopCtx
}

type cLoopCtx struct {
	isIter    bool
	contLbl   string
	breakLbl  string
	contUsed  bool
	breakUsed bool
}

type objStateKey struct {
	roomID    int
	objNameID int
}

// Compile transpiles a .if project directory into a self-contained ANSI C89 source file.
func Compile(opts CompileOptions) (*CompileResult, error) {
	if opts.GameDir == "" {
		opts.GameDir = "data"
	}
	proj, err := ir.LoadProject(opts.GameDir)
	if err != nil {
		return nil, err
	}
	tags := proj.TagsEnabled()
	if opts.Tags != nil {
		tags = *opts.Tags
	}

	c := &compiler{
		proj:          proj,
		tags:          tags,
		warnSeen:      make(map[string]bool),
		varNameMap:    make(map[string]int),
		objNameMap:    make(map[string]int),
		objNames:      []string{""},
		persistMap:    make(map[varScopeSpec]int),
		objVarRefMap:  make(map[string]int),
		tempMap:       make(map[string]int),
		objStateMap:   make(map[objStateKey]int),
		globalObjMap:  make(map[string]int),
		wordMap:       make(map[string]int),
		words:         []string{""},
		roomIDMap:     make(map[string]int),
		customWordFns: make(map[string]string),
		wordReg:       ir.BuildWordRegistry(proj),
		callbackFns:   make(map[string]string),
		msgFns:        make(map[string]string),
	}

	for _, w := range ir.ValidateForTarget(proj, ir.CapsCGen) {
		msg := strings.TrimRight(strings.TrimPrefix(ir.FormatWarnings(proj, []ir.TargetWarning{w}), "[warning] "), "\n")
		c.warnOnce(w.Key, msg)
	}

	c.collectAll()
	c.compileRoutines()
	src := c.renderC()

	if opts.WarnWriter != nil {
		for _, w := range c.warnings {
			fmt.Fprintf(opts.WarnWriter, "warning: %s\n", w)
		}
	}

	if opts.OutputPath != "" {
		if err := os.MkdirAll(filepath.Dir(opts.OutputPath), 0755); err != nil && filepath.Dir(opts.OutputPath) != "." {
			return nil, err
		}
		if err := os.WriteFile(opts.OutputPath, []byte(src), 0644); err != nil {
			return nil, err
		}
	}

	return &CompileResult{
		CSource:    src,
		Warnings:   c.warnings,
		OutputPath: opts.OutputPath,
		NumRooms:   len(c.rooms),
		NumObjects: len(c.objs),
	}, nil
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
	spec := varScopeSpec{roomID: roomID, objNameID: objNameID, varNameID: vnID}
	if id, ok := c.persistMap[spec]; ok {
		return id
	}
	id := len(c.persistSpecs)
	c.persistMap[spec] = id
	c.persistSpecs = append(c.persistSpecs, spec)
	c.persistInit = append(c.persistInit, cLiteralVal{ty: tyUnset})
	return id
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
	c.objVarRefs = append(c.objVarRefs, objVarRefSpec{objNameID: oid, varNameID: vid})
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
	for k := range c.proj.GlobalObjects {
		if strings.EqualFold(k, cleanDisplay) {
			roomID = 0
			isGlobal = true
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
		return id
	}
	roomName := ""
	if roomID > 0 && roomID <= len(c.proj.RoomOrder) {
		roomName = c.proj.RoomOrder[roomID-1]
	}
	label := c.proj.ObjectDisplayNameByName(roomName, cleanDisplay)
	id := len(c.objStates)
	c.objStateMap[key] = id
	c.objStates = append(c.objStates, objStateSpec{
		roomID:    roomID,
		objNameID: oid,
		display:   cleanDisplay,
		label:     label,
	})
	return id
}

func (c *compiler) parseLiteral(raw string) cLiteralVal {
	if raw == "ERROR" {
		return cLiteralVal{ty: tyError}
	}
	if raw == "true" {
		return cLiteralVal{ty: tyBool, id: 1}
	}
	if raw == "false" {
		return cLiteralVal{ty: tyBool, id: 0}
	}
	if fv, err := strconv.ParseFloat(raw, 64); err == nil {
		return cLiteralVal{ty: tyNum, num: fv}
	}
	if ir.IsWordRefToken(raw) {
		val := c.wordReg.ResolveRefValue("", "", raw)
		return cLiteralVal{ty: tyWordRef, id: val}
	}
	if strings.HasPrefix(raw, "#") && !strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		rName := ir.NormalizeNFC(strings.TrimPrefix(raw, "#"))
		if strings.EqualFold(rName, "_hidden") {
			return cLiteralVal{ty: tyRoom, id: -2, str: "#_hidden"}
		}
		if rid, ok := c.roomIDMap[rName]; ok {
			return cLiteralVal{ty: tyRoom, id: rid, str: "#" + rName}
		}
		return cLiteralVal{ty: tyStr, str: raw}
	}
	if strings.HasPrefix(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "^") {
		oid := c.internObjName(raw)
		return cLiteralVal{ty: tyObj, id: oid, str: "@" + strings.TrimPrefix(raw, "@")}
	}
	if strings.HasPrefix(raw, "#") && strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		parts := strings.SplitN(raw, "@", 2)
		oid := c.internObjName(parts[1])
		return cLiteralVal{ty: tyObj, id: oid, str: "@" + strings.TrimPrefix(parts[1], "@")}
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return cLiteralVal{ty: tyStr, str: unq}
	}
	return cLiteralVal{ty: tyStr, str: raw}
}

func (c *compiler) collectAll() {
	for _, rName := range c.proj.RoomOrder {
		rid := len(c.rooms) + 1
		c.roomIDMap[rName] = rid
		c.rooms = append(c.rooms, cRoom{id: rid, name: rName, label: c.proj.RoomDisplayName(rName)})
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

	// Config-backed system variable defaults, then global variables, then
	// explicit config keys: precedence matches the Go engine.
	for _, d := range ir.ScriptConfigDefaults {
		slot := c.internPersistSlot(0, 0, d.Name)
		c.persistInit[slot] = cLiteralVal{ty: tyStr, str: d.Value}
	}
	for k, v := range c.proj.GlobalVars {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = c.parseLiteral(v)
	}
	for k, v := range c.proj.Config {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = cLiteralVal{ty: tyStr, str: v}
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
	for _, mh := range c.proj.MessageHandlers {
		c.collectFromNodes(0, 0, mh)
	}

	// Ensure wordCanon covers all interned words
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
			c.objStates[sid].initLoc = c.resolveAuthoredLocation(0, raw)
		}
	}
	for idx, rName := range c.proj.RoomOrder {
		rid := idx + 1
		r := c.proj.Rooms[rName]
		for i := range r.Objects {
			obj := &r.Objects[i]
			if raw, ok := obj.Variables["_location"]; ok {
				sid := c.internObjState(rid, obj.Name)
				c.objStates[sid].initLoc = c.resolveAuthoredLocation(rid, raw)
			}
		}
	}

	// Deterministic display-name sort order for inventory and object_children
	c.objStateSort = make([]int, len(c.objStates))
	for i := range c.objStateSort {
		c.objStateSort[i] = i
	}
	sort.Slice(c.objStateSort, func(a, b int) bool {
		ia, ib := c.objStateSort[a], c.objStateSort[b]
		da := strings.ToLower(c.objStates[ia].label)
		db := strings.ToLower(c.objStates[ib].label)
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

func (c *compiler) objStateCanonicalKey(sid int) string {
	os := c.objStates[sid]
	if os.roomID > 0 && os.roomID <= len(c.rooms) {
		return "#" + strings.ToLower(c.rooms[os.roomID-1].name) + "@" + strings.ToLower(os.display)
	}
	return "@" + strings.ToLower(os.display)
}

func (c *compiler) resolveAuthoredLocation(roomID int, raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		raw = strings.TrimSpace(unq)
	}
	if strings.EqualFold(raw, "_inventory") {
		return -1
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
	if tok == "$_mud" || tok == "$_go" || tok == "$_js" || tok == "$_c" || tok == "$_z" || tok == "$_glulx" || tok == "$_room" || tok == "$_input" || tok == "$_object" || tok == "$_focus" || tok == "$_name" || tok == "$_room_name" || tok == "$_object_name" || tok == "$_ai_mode" || tok == "$$_ai_mode" {
		return
	}
	if strings.HasSuffix(tok, "$_name") {
		return
	}
	if strings.HasSuffix(tok, "$_amount") || strings.HasSuffix(tok, "$_location") || strings.HasSuffix(tok, "$_taken") {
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
		c.internPersistSlot(0, 0, tok[2:])
		return
	}
	if strings.HasPrefix(tok, "@@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[2:], "$", 2)
		c.internPersistSlot(0, c.internObjName(parts[0]), parts[1])
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok, "$", 2)
		path, vname := parts[0], parts[1]
		if strings.Contains(path, "@") {
			sp := strings.SplitN(path, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(sp[0][1:])]
			c.internPersistSlot(rid, c.internObjName(sp[1]), vname)
		} else {
			rid := c.roomIDMap[ir.NormalizeNFC(path[1:])]
			c.internPersistSlot(rid, 0, vname)
		}
		return
	}
	if strings.HasPrefix(tok, "@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[1:], "$", 2)
		oid := c.internObjName(parts[0])
		c.internPersistSlot(roomID, oid, parts[1])
		c.internPersistSlot(0, oid, parts[1])
		return
	}
	if strings.HasPrefix(tok, "$") {
		vname := tok[1:]
		c.internVarName(vname)
		_, isGlob := c.proj.GlobalVars[vname]
		_, isCfg := c.proj.Config[vname]
		if !isGlob && !isCfg {
			c.internPersistSlot(roomID, objNameID, vname)
			c.internPersistSlot(0, 0, vname)
		}
	}
}

func (c *compiler) compileRoutines() {
	// Pre-assign custom word body function names before emitting bodies so mutual/forward calls resolve
	c.wordBodyFns = make([]string, len(c.wordReg.Bodies))
	for i, wb := range c.wordReg.Bodies {
		sym := fmt.Sprintf("if_word_custom_%d", wb.BodyID)
		c.wordBodyFns[i] = sym
		if wb.RoomName == "" && wb.ObjName == "" {
			c.customWordFns[wb.Name] = sym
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
		c.emitFunction(c.wordBodyFns[i], rid, oid, wb.Body, true)
	}

	for cbName, body := range c.proj.Callbacks {
		sym := fmt.Sprintf("if_cb_%s", sanitizeCSym(cbName))
		c.callbackFns[cbName] = sym
		c.emitFunction(sym, 0, 0, body, false)
	}
	var msgKeys []string
	for k := range c.proj.MessageHandlers {
		msgKeys = append(msgKeys, k)
	}
	sort.Strings(msgKeys)
	for _, k := range msgKeys {
		sym := fmt.Sprintf("if_msg_%s", sanitizeCSym(k))
		c.msgFns[k] = sym
		c.emitFunction(sym, 0, 0, c.proj.MessageHandlers[k], false)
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
					c.objs[idx].parentObjID = pIdx
				}
			}
		}
	}

	for idx, rName := range c.proj.RoomOrder {
		rid := idx + 1
		r := c.proj.Rooms[rName]

		if len(r.OnEnter) > 0 {
			enterFn := fmt.Sprintf("if_room_enter_%d", rid)
			c.emitFunction(enterFn, rid, 0, r.OnEnter, false)
			c.rooms[idx].enterFn = enterFn
		}
		if len(r.OnExit) > 0 {
			exitFn := fmt.Sprintf("if_room_exit_%d", rid)
			c.emitFunction(exitFn, rid, 0, r.OnExit, false)
			c.rooms[idx].exitFn = exitFn
		}

		descFn := fmt.Sprintf("if_room_desc_%d", rid)
		c.emitFunction(descFn, rid, 0, r.Body, false)
		c.rooms[idx].descFn = descFn

		var tempEntries []struct{ name, val string }
		for k, v := range r.TempVariables {
			tempEntries = append(tempEntries, struct{ name, val string }{k, v})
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
						tempEntries = append(tempEntries, struct{ name, val string }{k, v})
					}
				}
			}
			for k, v := range obj.TempVariables {
				tempEntries = append(tempEntries, struct{ name, val string }{k, v})
			}
		}
		if len(tempEntries) > 0 {
			seedFn := fmt.Sprintf("if_room_seed_temp_%d", rid)
			c.fnDecls.WriteString("void " + seedFn + "(void);\n")
			c.fnDefs.WriteString("void " + seedFn + "(void) {\n")
			for _, ent := range tempEntries {
				slot := c.internTempSlot(ent.name)
				lv := c.parseLiteral(ent.val)
				c.fnDefs.WriteString("    temp_vars[" + strconv.Itoa(slot) + "] = " + cLitExpr(lv) + ";\n")
			}
			c.fnDefs.WriteString("}\n\n")
			c.rooms[idx].seedTempFn = seedFn
		}

		c.rooms[idx].objStart = len(c.roomObjIndices)
		for i := range r.Objects {
			obj := &r.Objects[i]
			entries := c.expandObjectAlts(rid, obj)
			for _, co := range entries {
				if obj.Parent != "" {
					if pIdx, ok := c.globalObjMap[strings.ToLower(obj.Parent)]; ok {
						co.parentObjID = pIdx
					}
				}
				oidx := len(c.objs)
				c.objs = append(c.objs, co)
				c.roomObjIndices = append(c.roomObjIndices, oidx)
			}
		}
		c.rooms[idx].objCount = len(c.roomObjIndices) - c.rooms[idx].objStart

		c.rooms[idx].cmdStart = len(c.cmds)
		for i := range r.Commands {
			c.compileCommand(rid, 0, &r.Commands[i])
		}
		c.rooms[idx].cmdCount = len(c.cmds) - c.rooms[idx].cmdStart
		if c.rooms[idx].cmdCount > 1 {
			rseg := c.cmds[c.rooms[idx].cmdStart : c.rooms[idx].cmdStart+c.rooms[idx].cmdCount]
			sort.SliceStable(rseg, func(i, j int) bool { return rseg[i].patLen > rseg[j].patLen })
		}
	}

	c.globalCmdStart = len(c.cmds)
	for i := range c.proj.GlobalCommands {
		c.compileCommand(0, 0, &c.proj.GlobalCommands[i])
	}
	c.globalCmdCount = len(c.cmds) - c.globalCmdStart

	// Global scoring: longest (most specific) patterns first, so
	// runtime first-match equals best-match. Stable: earliest
	// definition wins ties (mirrors the Go engine's global stage).
	seg := c.cmds[c.globalCmdStart : c.globalCmdStart+c.globalCmdCount]
	sort.SliceStable(seg, func(i, j int) bool { return seg[i].patLen > seg[j].patLen })
}

// expandObjectAlts compiles the canonical entry once, then clones it per
// stacked-@ alternative with that alternative's own mandatory/optional word
// ranges. All entries share name/state/commands/parent identity.
func (c *compiler) expandObjectAlts(roomID int, obj *ir.ObjectDef) []cObj {
	base := c.compileObject(roomID, obj)
	if len(obj.Alts) <= 1 {
		return []cObj{base}
	}
	ci := obj.CanonAlt
	if ci < 0 || ci >= len(obj.Alts) {
		ci = 0
	}
	entries := make([]cObj, len(obj.Alts))
	for i := range obj.Alts {
		if i == ci {
			entries[i] = base
			continue
		}
		e := base
		e.mandStart = len(c.wordIDList)
		for _, w := range obj.Alts[i] {
			if wid := c.internWord(w); wid != 0 {
				c.wordIDList = append(c.wordIDList, wid)
			}
		}
		e.mandCount = len(c.wordIDList) - e.mandStart
		var opts []string
		if i < len(obj.AltOptionals) {
			opts = obj.AltOptionals[i]
		}
		e.optStart = len(c.wordIDList)
		for _, w := range opts {
			if wid := c.internWord(w); wid != 0 {
				c.wordIDList = append(c.wordIDList, wid)
			}
		}
		e.optCount = len(c.wordIDList) - e.optStart
		entries[i] = e
	}
	return entries
}

func (c *compiler) compileObject(roomID int, obj *ir.ObjectDef) cObj {
	oid := c.internObjName(obj.Name)
	stateID := c.internObjState(roomID, obj.Name)

	descFn := ""
	if len(obj.Body) > 0 {
		c.fnCounter++
		descFn = fmt.Sprintf("if_obj_desc_%d", c.fnCounter)
		c.emitFunction(descFn, roomID, oid, obj.Body, false)
	}
	guardFn := c.compileGuards(roomID, oid, obj.Guards)

	mandStart := len(c.wordIDList)
	for _, w := range obj.Names {
		if wid := c.internWord(w); wid != 0 {
			c.wordIDList = append(c.wordIDList, wid)
		}
	}
	mandCount := len(c.wordIDList) - mandStart

	optStart := len(c.wordIDList)
	for _, w := range obj.OptionalNames {
		if wid := c.internWord(w); wid != 0 {
			c.wordIDList = append(c.wordIDList, wid)
		}
	}
	optCount := len(c.wordIDList) - optStart

	cmdStart := len(c.cmds)
	for i := range obj.Commands {
		c.compileCommand(roomID, oid, &obj.Commands[i])
	}
	cmdCount := len(c.cmds) - cmdStart

	return cObj{
		nameID:      oid,
		nameWordID:  c.internWord(obj.Name),
		stateID:     stateID,
		roomID:      roomID,
		descFn:      descFn,
		guardFn:     guardFn,
		parentObjID: -1,
		mandStart:   mandStart,
		mandCount:   mandCount,
		optStart:    optStart,
		optCount:    optCount,
		cmdStart:    cmdStart,
		cmdCount:    cmdCount,
	}
}

func (c *compiler) compileCommand(roomID, objNameID int, cmd *ir.CommandDef) {
	c.cmdBodyCounter++
	bodyFn := fmt.Sprintf("if_cmd_body_%d", c.cmdBodyCounter)
	c.emitFunction(bodyFn, roomID, objNameID, cmd.Body, false)

	guardFn := c.compileGuards(roomID, objNameID, cmd.Guards)

	for _, aliasWords := range cmd.Aliases {
		patStart := len(c.patterns)
		for _, tok := range aliasWords {
			if spec, ok := ir.ParsePlaceholderSpec(tok); ok {
				vID := c.internVarName(spec.VarName)
				switch spec.Type {
				case "number", "float":
					c.patterns = append(c.patterns, patItem{kind: 2, val: vID})
				case "object":
					c.patterns = append(c.patterns, patItem{kind: 3, val: vID})
				case "text":
					c.patterns = append(c.patterns, patItem{kind: 4, val: vID})
				default:
					c.patterns = append(c.patterns, patItem{kind: 1, val: vID})
				}
				continue
			}
			wid := c.internWord(tok)
			c.patterns = append(c.patterns, patItem{kind: 0, val: wid})
		}
		c.cmds = append(c.cmds, cCmd{
			patStart:  patStart,
			patLen:    len(c.patterns) - patStart,
			guardFn:   guardFn,
			bodyFn:    bodyFn,
			roomID:    roomID,
			objNameID: objNameID,
		})
	}
}

func (c *compiler) compileGuards(roomID, objNameID int, guards []ir.GuardBranch) string {
	if len(guards) == 0 {
		return ""
	}
	c.guardCounter++
	sym := fmt.Sprintf("if_guard_%d", c.guardCounter)
	c.fnDecls.WriteString("int " + sym + "(void);\n")
	var b strings.Builder
	b.WriteString("int " + sym + "(void) {\n")
	for _, g := range guards {
		for _, pf := range g.PriorFalse {
			b.WriteString("    g_sp = g_stack_base;\n")
			c.emitTokens(&b, "    ", roomID, objNameID, pf)
			b.WriteString("    if (rt_pop_bool()) { return 0; }\n")
		}
		if g.Cond != nil {
			b.WriteString("    g_sp = g_stack_base;\n")
			c.emitTokens(&b, "    ", roomID, objNameID, g.Cond)
			b.WriteString("    if (!rt_pop_bool()) { return 0; }\n")
		}
	}
	b.WriteString("    return 1;\n}\n\n")
	c.fnDefs.WriteString(b.String())
	return sym
}

func (c *compiler) emitFunction(sym string, roomID, objNameID int, nodes []ir.Node, isCustomWord bool) {
	c.fnDecls.WriteString("void " + sym + "(void);\n")
	var b strings.Builder
	b.WriteString("void " + sym + "(void) {\n")
	b.WriteString("    int entry_ld = g_loop_depth;\n")
	b.WriteString("    (void)entry_ld;\n")
	savedLoops := c.loopStack
	c.loopStack = nil
	c.emitNodes(&b, "    ", roomID, objNameID, nodes)
	c.loopStack = savedLoops
	if isCustomWord {
		b.WriteString("    if (g_flow_sig == 3) { g_flow_sig = 0; }\n")
	}
	b.WriteString("}\n\n")
	c.fnDefs.WriteString(b.String())
}

func (c *compiler) emitFlowCheck(b *strings.Builder, indent string) {
	if len(c.loopStack) > 0 {
		top := c.loopStack[len(c.loopStack)-1]
		top.breakUsed = true
		top.contUsed = true
		if top.isIter {
			b.WriteString(indent + "if (g_flow_sig == 1) { g_flow_sig = 0; rt_loop_pop_one(); goto " + top.breakLbl + "; }\n")
		} else {
			b.WriteString(indent + "if (g_flow_sig == 1) { g_flow_sig = 0; goto " + top.breakLbl + "; }\n")
		}
		b.WriteString(indent + "if (g_flow_sig == 2) { g_flow_sig = 0; goto " + top.contLbl + "; }\n")
		b.WriteString(indent + "if (g_flow_sig == 3) { rt_unwind_loops(entry_ld); return; }\n")
	} else {
		b.WriteString(indent + "if (g_flow_sig != 0) { rt_unwind_loops(entry_ld); return; }\n")
	}
}

func (c *compiler) emitNodes(b *strings.Builder, indent string, roomID, objNameID int, nodes []ir.Node) {
	for _, n := range nodes {
		switch x := n.(type) {
		case ir.TextNode:
			for _, p := range x.Parts {
				switch p.Kind {
				case ir.TextLit:
					emitFputsChunked(b, indent, p.Value)
				case ir.TextNewline:
					emitFputsChunked(b, indent, strings.Repeat("\n", p.Count))
				case ir.TextVar:
					c.emitPushVarRef(b, indent, roomID, objNameID, p.Value)
					b.WriteString(indent + "rt_print_popped();\n")
				case ir.TextStylePart:
					if c.tags {
						emitStyleCall(b, indent, p.Style)
					}
				}
			}
			if !x.SuppressNewline {
				b.WriteString(indent + "rt_emit_newline();\n")
			}

		case ir.ScriptNode:
			if x.ClearStack {
				b.WriteString(indent + "g_sp = g_stack_base;\n")
			}
			c.emitTokens(b, indent, roomID, objNameID, x.Tokens)

		case ir.VarDefNode:
			if strings.EqualFold(x.Name, "_location") {
				continue
			}
			c.emitPushToken(b, indent, roomID, objNameID, x.Value, false)
			c.emitPushVarRef(b, indent, roomID, objNameID, "$"+x.Name)
			b.WriteString(indent + "rt_word_set();\n")

		case ir.TempVarDefNode:
			c.emitPushToken(b, indent, roomID, objNameID, x.Value, true)
			c.emitPushVarRef(b, indent, roomID, objNameID, "&"+x.Name)
			b.WriteString(indent + "rt_word_set();\n")

		case ir.IfChainNode:
			for idx, br := range x.Branches {
				if br.CondTokens == nil {
					if idx == 0 {
						b.WriteString(indent + "if (1) {\n")
					} else {
						b.WriteString(indent + "} else {\n")
					}
					c.emitNodes(b, indent+"    ", roomID, objNameID, br.Body)
					break
				}
				if idx == 0 {
					b.WriteString(indent + "g_sp = g_stack_base;\n")
					c.emitTokens(b, indent, roomID, objNameID, br.CondTokens)
					b.WriteString(indent + "if (rt_pop_bool()) {\n")
					c.emitNodes(b, indent+"    ", roomID, objNameID, br.Body)
				} else {
					b.WriteString(indent + "} else {\n")
					b.WriteString(indent + "    g_sp = g_stack_base;\n")
					c.emitTokens(b, indent+"    ", roomID, objNameID, br.CondTokens)
					b.WriteString(indent + "    if (rt_pop_bool()) {\n")
					c.emitNodes(b, indent+"        ", roomID, objNameID, br.Body)
					// Wrap remaining branches cleanly inside nested else
					if idx+1 < len(x.Branches) {
						rem := ir.IfChainNode{Branches: x.Branches[idx+1:]}
						b.WriteString(indent + "    } else {\n")
						c.emitNodes(b, indent+"        ", roomID, objNameID, []ir.Node{rem})
						b.WriteString(indent + "    }\n")
					} else {
						b.WriteString(indent + "    }\n")
					}
					break
				}
			}
			b.WriteString(indent + "}\n")

		case ir.WhileNode:
			c.lblCounter++
			topLbl := fmt.Sprintf("wtop_%d", c.lblCounter)
			endLbl := fmt.Sprintf("wend_%d", c.lblCounter)
			ctx := &cLoopCtx{isIter: false, contLbl: topLbl, breakLbl: endLbl}
			c.loopStack = append(c.loopStack, ctx)
			b.WriteString(indent + topLbl + ": ;\n")
			b.WriteString(indent + "g_sp = g_stack_base;\n")
			c.emitTokens(b, indent, roomID, objNameID, x.CondTokens)
			b.WriteString(indent + "if (rt_pop_bool()) {\n")
			c.emitNodes(b, indent+"    ", roomID, objNameID, x.Body)
			b.WriteString(indent + "    goto " + topLbl + ";\n")
			b.WriteString(indent + "}\n")
			if ctx.breakUsed {
				b.WriteString(indent + endLbl + ": ;\n")
			}
			c.loopStack = c.loopStack[:len(c.loopStack)-1]

		case ir.IterLoopNode:
			c.lblCounter++
			contLbl := fmt.Sprintf("icont_%d", c.lblCounter)
			endLbl := fmt.Sprintf("iend_%d", c.lblCounter)
			vID := c.internVarName(x.VarName)
			b.WriteString(indent + "g_sp = g_stack_base;\n")
			c.emitTokens(b, indent, roomID, objNameID, x.ExprTokens)
			b.WriteString(fmt.Sprintf("%sif (rt_loop_enter(%d)) {\n", indent, vID))
			ctx := &cLoopCtx{isIter: true, contLbl: contLbl, breakLbl: endLbl}
			c.loopStack = append(c.loopStack, ctx)
			b.WriteString(indent + "    do {\n")
			c.emitNodes(b, indent+"        ", roomID, objNameID, x.Body)
			if ctx.contUsed {
				b.WriteString(indent + "    " + contLbl + ": ;\n")
			}
			b.WriteString(indent + "    } while (rt_loop_next());\n")
			c.loopStack = c.loopStack[:len(c.loopStack)-1]
			b.WriteString(indent + "}\n")
			if ctx.breakUsed {
				b.WriteString(indent + endLbl + ": ;\n")
			}

		case ir.InputNode:
			if x.Prompt != nil {
				c.emitNodes(b, indent, roomID, objNameID, []ir.Node{*x.Prompt})
			}
			b.WriteString(indent + "g_sp = g_stack_base;\n")
			switch x.Spec.Type {
			case "text":
				b.WriteString(indent + "rt_word_input();\n")
			case "word":
				b.WriteString(indent + "rt_word_input_word();\n")
			case "number":
				maxTok := "2147483647"
				if x.Spec.HasMax {
					maxTok = x.Spec.MaxExpr
				}
				minTok := "-2147483647"
				if x.Spec.HasMin {
					minTok = x.Spec.MinExpr
				}
				c.emitPushToken(b, indent, roomID, objNameID, minTok, false)
				c.emitPushToken(b, indent, roomID, objNameID, maxTok, false)
				b.WriteString(indent + "rt_word_input_number(0);\n")
			case "float":
				maxTok := "1e30"
				if x.Spec.HasMax {
					maxTok = x.Spec.MaxExpr
				}
				minTok := "-1e30"
				if x.Spec.HasMin {
					minTok = x.Spec.MinExpr
				}
				c.emitPushToken(b, indent, roomID, objNameID, minTok, false)
				c.emitPushToken(b, indent, roomID, objNameID, maxTok, false)
				b.WriteString(indent + "rt_word_input_number(1);\n")
			case "password":
				c.warnOnce("input_password", "password input is not supported in C CLI mode")
				b.WriteString(indent + "rt_word_unsupported_mud();\n")
			default:
				b.WriteString(indent + "rt_word_input();\n")
			}
			c.emitPushVarRef(b, indent, roomID, objNameID, x.Spec.VarRef)
			b.WriteString(indent + "rt_word_set();\n")

		case ir.ChoiceNode:
			c.choiceCounter++
			sym := fmt.Sprintf("if_choice_%d", c.choiceCounter)
			ch := cChoice{sym: sym, prompt: x.Prompt}
			for _, opt := range x.Options {
				condFn := "NULL"
				if len(opt.CondTokens) > 0 {
					c.guardCounter++
					condFn = fmt.Sprintf("if_choice_cond_%d", c.guardCounter)
					c.fnDecls.WriteString("int " + condFn + "(void);\n")
					var cb strings.Builder
					cb.WriteString("int " + condFn + "(void) {\n")
					cb.WriteString("    int saved_sp = g_sp;\n    int saved_base = g_stack_base;\n    int res;\n    g_stack_base = g_sp;\n")
					c.emitTokens(&cb, "    ", roomID, objNameID, opt.CondTokens)
					cb.WriteString("    res = rt_pop_bool();\n    g_sp = saved_sp;\n    g_stack_base = saved_base;\n    return res;\n}\n\n")
					c.fnDefs.WriteString(cb.String())
				}
				c.fnCounter++
				bodyFn := fmt.Sprintf("if_choice_opt_%d", c.fnCounter)
				c.emitFunction(bodyFn, roomID, objNameID, opt.Body, false)
				hdr := opt.Header
				key := strings.ToLower(opt.Key)
				val := ""
				autoNum := 0
				full := strings.ToLower(opt.FullText)
				if opt.AutoNum {
					hdr = opt.Description
					key = "0"
					val = strings.ToLower(opt.Value)
					autoNum = 1
					full = ""
				}
				ch.options = append(ch.options, cChoiceOpt{
					header:  hdr,
					key:     key,
					value:   val,
					autoNum: autoNum,
					full:    full,
					desc:    strings.ToLower(opt.Description),
					condFn:  condFn,
					bodyFn:  bodyFn,
				})
			}
			c.choices = append(c.choices, ch)
			b.WriteString(fmt.Sprintf("%srt_run_choice(%s, %d, %s);\n",
				indent, cQuote(ch.prompt), len(ch.options), ch.sym))
			c.emitFlowCheck(b, indent)
		}
	}
}

func (c *compiler) emitTokens(b *strings.Builder, indent string, roomID, objNameID int, tokens []string) {
	blockDepth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		word := tokens[i]
		if word == ")" {
			b.WriteString(indent + "rt_block_open();\n")
			blockDepth++
			continue
		}
		if word == "(" {
			b.WriteString(indent + "rt_block_close();\n")
			blockDepth--
			continue
		}
		c.emitWord(b, indent, roomID, objNameID, word, blockDepth)
	}
}

func (c *compiler) emitWord(b *strings.Builder, indent string, roomID, objNameID int, word string, blockDepth int) {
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
					b.WriteString(fmt.Sprintf("%srt_push_num((double)%d);\n", indent, seq[k]))
				}
				return
			}
		}
	}

	if ir.IsValueOrRefLiteral(word) {
		c.emitPushToken(b, indent, roomID, objNameID, word, false)
		return
	}

	switch word {
	case "goto":
		b.WriteString(indent + "rt_word_goto();\n")
	case "look":
		b.WriteString(indent + "rt_word_look();\n")
	case "stack_clear":
		b.WriteString(indent + "g_sp = g_stack_base;\n")
	case "break":
		if blockDepth > 0 {
			b.WriteString(fmt.Sprintf("%srt_block_unwind(%d);\n", indent, blockDepth))
		}
		if len(c.loopStack) > 0 {
			top := c.loopStack[len(c.loopStack)-1]
			top.breakUsed = true
			if top.isIter {
				b.WriteString(indent + "rt_loop_pop_one();\n")
			}
			b.WriteString(indent + "goto " + top.breakLbl + ";\n")
		} else {
			b.WriteString(indent + "g_flow_sig = 1; return;\n")
		}
	case "continue":
		if blockDepth > 0 {
			b.WriteString(fmt.Sprintf("%srt_block_unwind(%d);\n", indent, blockDepth))
		}
		if len(c.loopStack) > 0 {
			top := c.loopStack[len(c.loopStack)-1]
			top.contUsed = true
			b.WriteString(indent + "goto " + top.contLbl + ";\n")
		} else {
			b.WriteString(indent + "g_flow_sig = 2; return;\n")
		}
	case "return":
		if blockDepth > 0 {
			b.WriteString(fmt.Sprintf("%srt_block_unwind(%d);\n", indent, blockDepth))
		}
		b.WriteString(indent + "g_flow_sig = 3; rt_unwind_loops(entry_ld); return;\n")
	case "call":
		b.WriteString(indent + "rt_word_call();\n")
	case "word_of":
		b.WriteString(indent + "rt_word_of();\n")
	case "reset":
		b.WriteString(indent + "rt_word_reset();\n")
	case "quit":
		b.WriteString(indent + "g_quit = 1;\n")
	case "save":
		b.WriteString(indent + "rt_word_save();\n")
	case "load":
		b.WriteString(indent + "rt_word_load();\n")
	case "stack":
		b.WriteString(indent + "rt_word_stack();\n")
	case "stack_size":
		b.WriteString(indent + "rt_push_num((double)(g_sp - g_stack_base));\n")
	case "dup":
		b.WriteString(indent + "rt_word_dup();\n")
	case "drop":
		b.WriteString(indent + "rt_pop_raw();\n")
	case "swap":
		b.WriteString(indent + "rt_word_swap();\n")
	case "over":
		b.WriteString(indent + "rt_word_over();\n")
	case "print":
		b.WriteString(indent + "rt_print_popped();\n")
	case "not":
		b.WriteString(indent + "rt_word_not();\n")
	case "and":
		b.WriteString(indent + "rt_word_and();\n")
	case "or":
		b.WriteString(indent + "rt_word_or();\n")
	case "and_all":
		b.WriteString(indent + "rt_word_and_all();\n")
	case "or_all":
		b.WriteString(indent + "rt_word_or_all();\n")
	case "and_n":
		b.WriteString(indent + "rt_word_and_n();\n")
	case "or_n":
		b.WriteString(indent + "rt_word_or_n();\n")
	case "+":
		b.WriteString(indent + "rt_word_add();\n")
	case "-":
		b.WriteString(indent + "rt_word_sub();\n")
	case "*":
		b.WriteString(indent + "rt_word_mul();\n")
	case "/":
		b.WriteString(indent + "rt_word_div();\n")
	case "mod":
		b.WriteString(indent + "rt_word_mod();\n")
	case "min":
		b.WriteString(indent + "rt_word_min();\n")
	case "max":
		b.WriteString(indent + "rt_word_max();\n")
	case "floor":
		b.WriteString(indent + "rt_word_floor();\n")
	case "abs":
		b.WriteString(indent + "rt_word_abs();\n")
	case "time_ms":
		b.WriteString(indent + "rt_word_time_ms();\n")
	case "random":
		b.WriteString(indent + "rt_word_random();\n")
	case "pick":
		b.WriteString(indent + "rt_word_pick();\n")
	case "str_concat":
		b.WriteString(indent + "rt_word_str_concat();\n")
	case "str_contains":
		b.WriteString(indent + "rt_word_str_contains();\n")
	case "str_len":
		b.WriteString(indent + "rt_word_str_len();\n")
	case "str_lower":
		b.WriteString(indent + "rt_word_str_lower();\n")
	case "str_upper":
		b.WriteString(indent + "rt_word_str_upper();\n")
	case "str_trim":
		b.WriteString(indent + "rt_word_str_trim();\n")
	case "str_starts_with":
		b.WriteString(indent + "rt_word_str_starts_with();\n")
	case "str_ends_with":
		b.WriteString(indent + "rt_word_str_ends_with();\n")
	case "str_split":
		b.WriteString(indent + "rt_word_str_split();\n")
	case "to_number":
		b.WriteString(indent + "rt_word_to_number();\n")
	case "=":
		b.WriteString(indent + "rt_word_eq();\n")
	case "!=":
		b.WriteString(indent + "rt_word_neq();\n")
	case ">":
		b.WriteString(indent + "rt_word_gt();\n")
	case "<":
		b.WriteString(indent + "rt_word_lt();\n")
	case ">=":
		b.WriteString(indent + "rt_word_gte();\n")
	case "<=":
		b.WriteString(indent + "rt_word_lte();\n")
	case "player_inventory":
		b.WriteString(indent + "rt_word_inventory_push();\n")
	case "ambiguous_objects":
		b.WriteString(indent + "rt_word_ambiguous_objects();\n")
	case "player_inventory_print":
		b.WriteString(indent + "rt_word_inventory_print();\n")
	case "player_take":
		b.WriteString(indent + "rt_word_take();\n")
	case "player_drop":
		b.WriteString(indent + "rt_word_drop();\n")
	case "player_use":
		b.WriteString(indent + "rt_word_use();\n")
	case "player_has":
		b.WriteString(indent + "rt_word_has();\n")
	case "object_move":
		b.WriteString(indent + "rt_word_object_move();\n")
	case "object_hide":
		b.WriteString(indent + "rt_word_object_hide();\n")
	case "object_show":
		b.WriteString(indent + "rt_word_object_show();\n")
	case "object_parent":
		b.WriteString(indent + "rt_word_object_parent();\n")
	case "object_inside":
		b.WriteString(indent + "rt_word_object_inside();\n")
	case "object_count":
		b.WriteString(indent + "rt_word_object_count();\n")
	case "object_children":
		b.WriteString(indent + "rt_word_object_children();\n")
	case "object_children_print":
		b.WriteString(indent + "rt_word_object_children_print();\n")
	case "objects_here":
		b.WriteString(indent + "rt_word_objects_here();\n")
	case "object_moved":
		b.WriteString(indent + "rt_word_object_moved();\n")
	case "object_describe":
		b.WriteString(indent + "rt_word_object_describe();\n")
	case "room_name":
		b.WriteString(indent + "rt_word_room_name();\n")
	case "object_name":
		b.WriteString(indent + "rt_word_object_name();\n")
	case "current_room_name":
		b.WriteString(indent + "rt_word_current_room_name();\n")
	case "current_object_name":
		b.WriteString(indent + "rt_word_current_object_name();\n")
	case "set":
		b.WriteString(indent + "rt_word_set();\n")
	case "get":
		b.WriteString(indent + "rt_word_get();\n")
	case "unset":
		b.WriteString(indent + "rt_word_unset();\n")
	case "exists":
		b.WriteString(indent + "rt_word_exists();\n")
	case "mud_say", "mud_emote", "mud_whisper", "mud_give", "mud_online", "mud_login", "mud_logout", "mud_create_user", "mud_delete_user", "mud_change_username", "mud_change_password":
		c.warnOnce("mud_word_"+word, fmt.Sprintf("MUD word %q is not supported in C CLI mode", word))
		b.WriteString(indent + "rt_word_unsupported_mud();\n")
	default:
		curRoomName := ""
		if roomID > 0 && roomID <= len(c.proj.RoomOrder) {
			curRoomName = c.proj.RoomOrder[roomID-1]
		}
		curObjName := ""
		if objNameID > 0 && objNameID < len(c.objNames) {
			curObjName = c.objNames[objNameID]
		}
		if pt, ok := ir.ParseWordCallTarget(word); ok {
			if pt.Kind == ir.WordTargetBare {
				if c.wordReg.HasScoped[pt.WordName] {
					nid := c.wordReg.InternName(pt.WordName)
					b.WriteString(fmt.Sprintf("%srt_call_bubble_word(%d);\n", indent, nid))
					return
				}
				if did := c.wordReg.GlobalDispatch[pt.WordName]; did > 0 {
					b.WriteString(fmt.Sprintf("%srt_call_dispatch(%d);\n", indent, did))
					return
				}
			} else if did := c.wordReg.ResolveTarget(curRoomName, curObjName, pt); did > 0 {
				b.WriteString(fmt.Sprintf("%srt_call_dispatch(%d);\n", indent, did))
				return
			}
			c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found", word))
			b.WriteString(fmt.Sprintf("%sfputs(%s, stdout); putchar('\\n');\n", indent, cQuote(fmt.Sprintf("ERROR: Word '%s' not found.", word))))
			return
		}
		wLower := strings.ToLower(ir.NormalizeNFC(word))
		if c.wordReg.HasScoped[wLower] {
			nid := c.wordReg.InternName(wLower)
			b.WriteString(fmt.Sprintf("%srt_call_bubble_word(%d);\n", indent, nid))
			return
		}
		if did := c.wordReg.GlobalDispatch[wLower]; did > 0 {
			b.WriteString(fmt.Sprintf("%srt_call_dispatch(%d);\n", indent, did))
			return
		}
		c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found in built-ins or ^ definitions", word))
		b.WriteString(fmt.Sprintf("%sfputs(%s, stdout); putchar('\\n');\n", indent, cQuote(fmt.Sprintf("ERROR: Word '%s' not found.", word))))
	}
}

func (c *compiler) emitPushToken(b *strings.Builder, indent string, roomID, objNameID int, tok string, resolveNow bool) {
	if ir.IsWordRefToken(tok) {
		curRoomName := ""
		if roomID > 0 && roomID <= len(c.proj.RoomOrder) {
			curRoomName = c.proj.RoomOrder[roomID-1]
		}
		curObjName := ""
		if objNameID > 0 && objNameID < len(c.objNames) {
			curObjName = c.objNames[objNameID]
		}
		if pt, ok := ir.ParseWordRefTarget(tok); ok && pt.Kind == ir.WordTargetBare && c.wordReg.HasScoped[pt.WordName] {
			nid := c.wordReg.InternName(pt.WordName)
			b.WriteString(fmt.Sprintf("%srt_push_bubble_word_ref(%d);\n", indent, nid))
			return
		}
		val := c.wordReg.ResolveRefValue(curRoomName, curObjName, tok)
		b.WriteString(fmt.Sprintf("%srt_push(make_val(TY_WORDREF, 0, %d, NULL));\n", indent, val))
		return
	}
	if ir.IsVariableRefToken(tok) || ir.IsTempVariableRefToken(tok) {
		c.emitPushVarRef(b, indent, roomID, objNameID, tok)
		if resolveNow {
			b.WriteString(indent + "rt_resolve_top();\n")
		}
		return
	}
	lv := c.parseLiteral(tok)
	b.WriteString(indent + "rt_push(" + cLitExpr(lv) + ");\n")
}

func (c *compiler) emitPushVarRef(b *strings.Builder, indent string, roomID, objNameID int, tok string) {
	if strings.HasPrefix(tok, "&") {
		slot := c.internTempSlot(tok)
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tyTempVarRef, slot))
		return
	}
	if tok == "$_ai_mode" || tok == "$$_ai_mode" {
		b.WriteString(fmt.Sprintf("%srt_push(%s);\n", indent, cLitExpr(cLiteralVal{ty: tyStr, str: "off"})))
		return
	}
	if tok == "$_mud" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysMud<<16))
		return
	}
	if tok == "$_go" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysGo<<16))
		return
	}
	if tok == "$_js" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysJS<<16))
		return
	}
	if tok == "$_c" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysC<<16))
		return
	}
	if tok == "$_z" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysZ<<16))
		return
	}
	if tok == "$_glulx" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysGlulx<<16))
		return
	}
	if tok == "$_room" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysRoom<<16))
		return
	}
	if tok == "$_input" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysInput<<16))
		return
	}
	if tok == "$_object" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysObject<<16))
		return
	}
	if tok == "$_focus" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysFocus<<16))
		return
	}
	if tok == "$_name" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysName<<16))
		return
	}
	if tok == "$_room_name" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysRoomName<<16))
		return
	}
	if tok == "$_object_name" {
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, sysObjectName<<16))
		return
	}
	if strings.HasSuffix(tok, "$_name") {
		prefix := strings.TrimSuffix(tok, "$_name")
		name := ""
		if strings.HasPrefix(prefix, "#") {
			if at := strings.LastIndex(prefix, "@"); at >= 0 {
				name = c.proj.ObjectDisplayNameByName(prefix[:at], prefix[at+1:])
			} else {
				name = c.proj.RoomDisplayName(prefix)
			}
		} else if strings.HasPrefix(prefix, "@") {
			globalOnly := strings.HasPrefix(prefix, "@@")
			roomName := ""
			if !globalOnly && roomID > 0 && roomID <= len(c.proj.RoomOrder) {
				roomName = c.proj.RoomOrder[roomID-1]
			}
			clean := strings.TrimPrefix(strings.TrimPrefix(prefix, "@"), "@")
			name = c.proj.ObjectDisplayNameByName(roomName, clean)
		} else {
			name = c.proj.ObjectDisplayNameByName("", prefix)
		}
		b.WriteString(fmt.Sprintf("%srt_push(make_val(TY_STR, 0, 0, %s));\n", indent, cQuote(name)))
		return
	}
	if strings.HasSuffix(tok, "$_amount") || strings.HasSuffix(tok, "$_location") || strings.HasSuffix(tok, "$_taken") {
		var sysKind int
		var suffix string
		switch {
		case strings.HasSuffix(tok, "$_amount"):
			sysKind = sysAmount
			suffix = "$_amount"
		case strings.HasSuffix(tok, "$_location"):
			sysKind = sysLocation
			suffix = "$_location"
		default:
			sysKind = sysTaken
			suffix = "$_taken"
		}
		prefix := strings.TrimSuffix(tok, suffix)
		var stateID int
		if prefix == "" {
			stateID = 0xFFFF
		} else if strings.HasPrefix(prefix, "@@") {
			stateID = c.internObjState(0, prefix[2:])
		} else if strings.HasPrefix(prefix, "@") {
			stateID = c.internObjState(roomID, prefix[1:])
		} else if strings.HasPrefix(prefix, "#") && strings.Contains(prefix, "@") {
			p := strings.SplitN(prefix, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(p[0][1:])]
			stateID = c.internObjState(rid, p[1])
		}
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tySysVar, (sysKind<<16)|stateID))
		return
	}
	if strings.HasPrefix(tok, "$$") {
		slot := c.internPersistSlot(0, 0, tok[2:])
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tyVarRef, slot))
		return
	}
	if strings.HasPrefix(tok, "@@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[2:], "$", 2)
		slot := c.internPersistSlot(0, c.internObjName(parts[0]), parts[1])
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tyVarRef, slot))
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok, "$", 2)
		path, vname := parts[0], parts[1]
		var slot int
		if strings.Contains(path, "@") {
			sp := strings.SplitN(path, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(sp[0][1:])]
			slot = c.internPersistSlot(rid, c.internObjName(sp[1]), vname)
		} else {
			rid := c.roomIDMap[ir.NormalizeNFC(path[1:])]
			slot = c.internPersistSlot(rid, 0, vname)
		}
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tyVarRef, slot))
		return
	}
	if strings.HasPrefix(tok, "@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[1:], "$", 2)
		refID := c.internObjVarRef(parts[0], parts[1])
		b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tyObjVarRef, refID))
		return
	}
	vnID := c.internVarName(tok[1:])
	b.WriteString(fmt.Sprintf("%srt_push_ref(%d, %d);\n", indent, tyDynVarRef, vnID))
}

func sanitizeCSym(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func cQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if ch >= 32 && ch <= 126 {
				b.WriteByte(ch)
			} else {
				fmt.Fprintf(&b, `\%03o`, ch)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func emitStyleCall(b *strings.Builder, indent string, st tagreg.StyleTag) {
	switch st.Kind {
	case tagreg.StyleFg:
		if st.Close {
			b.WriteString(indent + "rt_style_fg_close();\n")
		} else {
			b.WriteString(fmt.Sprintf("%srt_style_fg_open(%d);\n", indent, tagreg.PaletteIndex(st.Color)))
		}
	case tagreg.StyleBg:
		if st.Close {
			b.WriteString(indent + "rt_style_bg_close();\n")
		} else {
			b.WriteString(fmt.Sprintf("%srt_style_bg_open(%d);\n", indent, tagreg.PaletteIndex(st.Color)))
		}
	case tagreg.StyleBold:
		emitStyleAttrCall(b, indent, 0, st.Close)
	case tagreg.StyleItalic:
		emitStyleAttrCall(b, indent, 1, st.Close)
	case tagreg.StyleReverse:
		emitStyleAttrCall(b, indent, 2, st.Close)
	case tagreg.StyleFixed:
		emitStyleAttrCall(b, indent, 3, st.Close)
	case tagreg.StyleReset:
		b.WriteString(indent + "rt_style_reset();\n")
	}
}

func emitStyleAttrCall(b *strings.Builder, indent string, idx int, close bool) {
	if close {
		b.WriteString(fmt.Sprintf("%srt_style_attr_close(%d);\n", indent, idx))
	} else {
		b.WriteString(fmt.Sprintf("%srt_style_attr_open(%d);\n", indent, idx))
	}
}

func emitFputsChunked(b *strings.Builder, indent, s string) {
	if s == "" {
		return
	}
	const chunkBytes = 350
	for len(s) > 0 {
		n := len(s)
		if n > chunkBytes {
			n = chunkBytes
			// Avoid splitting inside a UTF-8 multi-byte rune
			for n > 0 && (s[n]&0xC0) == 0x80 {
				n--
			}
			if n == 0 {
				n = chunkBytes
			}
		}
		b.WriteString(indent + "rt_emit_str(" + cQuote(s[:n]) + ");\n")
		s = s[n:]
	}
}

func cLitExpr(lv cLiteralVal) string {
	strLit := "NULL"
	if lv.ty == tyStr || lv.ty == tyRoom || lv.ty == tyObj {
		strLit = cQuote(lv.str)
	}
	return fmt.Sprintf("make_val(%d, %.17g, %d, %s)", lv.ty, lv.num, lv.id, strLit)
}
