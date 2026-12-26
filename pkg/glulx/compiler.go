package glulx

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/tagreg"
)

// CompileOptions configures Glulx (.ulx) compilation.
type CompileOptions struct {
	GameDir    string
	OutputPath string
	WarnWriter io.Writer
	Tags       *bool // override $ _tags (default true)
}

// CompileResult reports generated Glulx binary artifacts and metadata.
type CompileResult struct {
	OutputPath string
	StoryBytes []byte
	Warnings   []string
	NumRooms   int
	NumObjects int
	NumDict    int
}

// Runtime IF value types.
const (
	tyUnset      = 0
	tyBool       = 1
	tyNum        = 2
	tyFloat      = 3
	tyStr        = 4
	tyObjRef     = 5
	tyRoomRef    = 6
	tyVarRef     = 7
	tyDynVarRef  = 8
	tyTempVarRef = 9
	tySysVar     = 10
	tyError      = 11
	tyObjVarRef  = 12
	tyWordRef    = 13
)

type objVarRefSpec struct {
	objNameID int
	varNameID int
}

// System variable kinds (packed in high 16 bits of tySysVar value; low 16 bits = objStateID).
const (
	sysAmount     = 1
	sysLocation   = 2
	sysMud        = 3
	sysRoom       = 4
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
	sysPlayer     = 16
	sysPlayerName = 17
	sysMudUser    = 18
)

// Memory pool capacities for BSS arrays.
const (
	stackCap     = 256
	loopDepthCap = 8
	loopPoolCap  = 256
	inpWordsCap  = 64
	lineBufCap   = 256
	dynStrSlots  = 128
	dynStrMaxLen = 256
	dynStrStride = dynStrMaxLen + 2 // [len, runes..., 0]
	frameCap     = 64
)

type litVal struct {
	ty  uint32
	val uint32
}

type persistSpec struct {
	roomID    int
	objNameID int
	varNameID int
	hasInit   bool
	init      litVal
}

type objStateSpec struct {
	roomID     int
	name       string
	displayStr int
	initLoc    int
}

type cmdPatItem struct {
	kind int // 0=WORD, 1=VAR(<word$), 2=NUMBER(<number$), 3=OBJECT(<object$), 4=TEXT(<text$)
	val  int // wordID or varNameID
}

type compiledCmd struct {
	patStart  int
	patLen    int
	guardFn   string
	bodyFn    string
	sourceObj int
	rank      int
}

type compiledObj struct {
	nameID      int
	nameWordID  int
	stateID     int
	cmdStart    int
	cmdCount    int
	parentObjID int
	guardFn     string
	descFn      string
	roomID      int
	isGlobal    int
	mandStart   int
	mandCount   int
	optStart    int
	optCount    int
}

type compiledRoom struct {
	nameStrID  int
	refStrID   int
	labelStrID int
	cmdStart   int
	cmdCount   int
	objStart   int
	objCount   int
	enterFn    string
	descFn     string
	onEnterFn  string
	onExitFn   string
	seedTempFn string
}

type compiledChoiceOpt struct {
	hdrStrID  int
	keyStrID  int
	valStrID  int
	fullStrID int
	descStrID int
	condFn    string
	bodyFn    string
}

type glLoopCtx struct {
	breakLbl   string
	contLbl    string
	exitPopLbl string
	isIter     bool
}

type compiler struct {
	proj     *ir.GameProject
	asm      *StoryAssembler
	opts     CompileOptions
	warnings []string
	warnSeen map[string]bool
	tags     bool

	staticStrs   []string       // index 1..N; index 0 unused
	staticStrMap map[string]int // content -> strID

	words     []string       // 1..N; index 0 unused
	wordIDMap map[string]int // lower string -> wordID
	wordCanon []int          // wordID -> canonWordID

	roomIDMap map[string]int // room name -> roomID (1..N)
	rooms     []compiledRoom // 1-indexed (index 0 unused)
	roomObjs  []int

	varNames   []string
	varNameMap map[string]int

	objNames   []string
	objNameMap map[string]int

	persistSpecs []persistSpec
	persistMap   map[string]int // "room:obj:var" -> slot

	objVarRefs   []objVarRefSpec
	objVarRefMap map[string]int

	tempList []string
	tempMap  map[string]int

	objStates    []objStateSpec
	objStateMap  map[string]int // "room:lowerObjName" -> stateID
	objStateSort []int

	varOpenID    int
	varSysOpenID int

	cmdPats  []cmdPatItem
	cmds     []compiledCmd
	objs     []compiledObj
	objWords []int

	globalCmdStart int
	globalCmdCount int
	globalObjMap   map[string]int

	choices []compiledChoiceOpt

	customWordFns map[string]string
	wordReg       *ir.WordRegistry
	wordBodyFns   []string
	callbackFns   map[string]string
	msgFns        map[string]string

	guardCounter int
	fnCounter    int

	glCurLoop *glLoopCtx
	glRetLbl  string

	// Special ROM string IDs
	strEmpty      int
	strTrue       int
	strFalse      int
	strCfgPrompt  int
	hasEmptyCfg   bool
	startRoomID   int
	playerStateID int
	roomCanonID   int
	tempSlotCmd   int
	tempSlotObj   int
	tempSlotObjs  int
	wordStrIDs    []uint32
	objNameStrIDs []uint32
	varNameStrIDs []uint32
}

// Compile parses the game directory via pkg/ir and outputs a Glulx 3.1.2 (.ulx) binary.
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
		asm:           NewStoryAssembler(),
		opts:          opts,
		warnSeen:      make(map[string]bool),
		staticStrs:    []string{""},
		staticStrMap:  make(map[string]int),
		words:         []string{""},
		wordIDMap:     make(map[string]int),
		wordCanon:     []int{0},
		roomIDMap:     make(map[string]int),
		varNames:      []string{""},
		varNameMap:    make(map[string]int),
		objNames:      []string{""},
		objNameMap:    make(map[string]int),
		persistMap:    make(map[string]int),
		objVarRefMap:  make(map[string]int),
		tempMap:       make(map[string]int),
		objStateMap:   make(map[string]int),
		globalObjMap:  make(map[string]int),
		customWordFns: make(map[string]string),
		wordReg:       ir.BuildWordRegistry(proj),
		callbackFns:   make(map[string]string),
		msgFns:        make(map[string]string),
	}

	for _, w := range ir.ValidateForTarget(proj, ir.CapsGlulx) {
		msg := strings.TrimRight(strings.TrimPrefix(ir.FormatWarnings(proj, []ir.TargetWarning{w}), "[warning] "), "\n")
		c.warnOnce(w.Key, msg)
	}

	story, err := c.compile()
	if err != nil {
		return nil, err
	}

	if opts.OutputPath != "" {
		if dir := filepath.Dir(opts.OutputPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, fmt.Errorf("create output dir: %w", err)
			}
		}
		if err := os.WriteFile(opts.OutputPath, story, 0644); err != nil {
			return nil, fmt.Errorf("write output: %w", err)
		}
	}

	return &CompileResult{
		OutputPath: opts.OutputPath,
		StoryBytes: story,
		Warnings:   c.warnings,
		NumRooms:   len(proj.RoomOrder),
		NumObjects: len(c.objs),
		NumDict:    len(c.words) - 1,
	}, nil
}

func (c *compiler) warnOnce(key, msg string) {
	if c.warnSeen[key] {
		return
	}
	c.warnSeen[key] = true
	c.warnings = append(c.warnings, msg)
	if c.opts.WarnWriter != nil {
		fmt.Fprintf(c.opts.WarnWriter, "glulx warning: %s\n", msg)
	}
}

func (c *compiler) internStr(s string) int {
	s = strings.ReplaceAll(ir.NormalizeNFC(s), "\r\n", "\n")
	if id, ok := c.staticStrMap[s]; ok {
		return id
	}
	id := len(c.staticStrs)
	c.staticStrs = append(c.staticStrs, s)
	c.staticStrMap[s] = id
	return id
}

func (c *compiler) internWord(w string) int {
	wl := strings.ToLower(ir.NormalizeNFC(strings.TrimSpace(w)))
	if wl == "" {
		return 0
	}
	if id, ok := c.wordIDMap[wl]; ok {
		return id
	}
	id := len(c.words)
	c.words = append(c.words, wl)
	c.wordIDMap[wl] = id
	c.wordCanon = append(c.wordCanon, id)
	return id
}

func (c *compiler) internVarName(name string) int {
	if id, ok := c.varNameMap[name]; ok {
		return id
	}
	id := len(c.varNames)
	c.varNames = append(c.varNames, name)
	c.varNameMap[name] = id
	return id
}

func (c *compiler) internObjName(name string) int {
	low := strings.ToLower(ir.NormalizeNFC(name))
	if canon, ok := c.proj.ObjectAliases[low]; ok {
		low = canon
		name = canon
	}
	if id, ok := c.objNameMap[low]; ok {
		return id
	}
	id := len(c.objNames)
	c.objNames = append(c.objNames, name)
	c.objNameMap[low] = id
	return id
}

func (c *compiler) internPersistSlot(roomID, objNameID int, varName string) int {
	vid := c.internVarName(varName)
	key := fmt.Sprintf("%d:%d:%d", roomID, objNameID, vid)
	if slot, ok := c.persistMap[key]; ok {
		return slot
	}
	slot := len(c.persistSpecs)
	c.persistMap[key] = slot
	c.persistSpecs = append(c.persistSpecs, persistSpec{
		roomID:    roomID,
		objNameID: objNameID,
		varNameID: vid,
	})
	return slot
}

func (c *compiler) lookupPersistSlot(roomID, objNameID int, varName string) int {
	vid, ok := c.varNameMap[varName]
	if !ok {
		return -1
	}
	key := fmt.Sprintf("%d:%d:%d", roomID, objNameID, vid)
	if slot, ok := c.persistMap[key]; ok {
		return slot
	}
	return -1
}

func (c *compiler) internObjVarRef(objName, varName string) int {
	oid := c.internObjName(objName)
	vid := c.internVarName(varName)
	key := fmt.Sprintf("%d:%d", oid, vid)
	if id, ok := c.objVarRefMap[key]; ok {
		return id
	}
	id := len(c.objVarRefs)
	c.objVarRefMap[key] = id
	c.objVarRefs = append(c.objVarRefs, objVarRefSpec{objNameID: oid, varNameID: vid})
	return id
}

func (c *compiler) internTempSlot(name string) int {
	name = strings.TrimPrefix(name, "&")
	if slot, ok := c.tempMap[name]; ok {
		return slot
	}
	slot := len(c.tempList)
	c.tempList = append(c.tempList, name)
	c.tempMap[name] = slot
	return slot
}

func (c *compiler) internObjState(roomID int, objName string) int {
	clean := ir.NormalizeNFC(strings.TrimPrefix(objName, "@"))
	if canon, ok := c.proj.ObjectAliases[strings.ToLower(clean)]; ok {
		clean = canon
	}
	low := strings.ToLower(clean)
	isGlobal := false
	for k := range c.proj.GlobalObjects {
		if strings.EqualFold(k, clean) {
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
				if strings.EqualFold(obj.Name, clean) {
					inGivenRoom = true
					break
				}
			}
		}
		if !inGivenRoom {
			for idx, rName := range c.proj.RoomOrder {
				found := false
				for _, obj := range c.proj.Rooms[rName].Objects {
					if strings.EqualFold(obj.Name, clean) {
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
	key := fmt.Sprintf("%d:%s", roomID, low)
	if id, ok := c.objStateMap[key]; ok {
		return id
	}
	id := len(c.objStates)
	c.objStateMap[key] = id
	roomName := ""
	if roomID > 0 && roomID <= len(c.proj.RoomOrder) {
		roomName = c.proj.RoomOrder[roomID-1]
	}
	c.objStates = append(c.objStates, objStateSpec{
		roomID:     roomID,
		name:       clean,
		displayStr: c.internStr(c.proj.ObjectDisplayNameByName(roomName, clean)),
	})
	return id
}

func (c *compiler) parseLiteral(valStr string) litVal {
	valStr = ir.NormalizeNFC(strings.TrimSpace(valStr))
	if valStr == "ERROR" {
		return litVal{ty: tyError, val: 0}
	}
	if ir.IsWordRefToken(valStr) {
		val := c.wordReg.ResolveRefValue("", "", valStr)
		return litVal{ty: tyWordRef, val: uint32(int32(val))}
	}
	if strings.HasPrefix(valStr, "#") && strings.Contains(valStr, "@") && !strings.Contains(valStr, "$") && !strings.Contains(valStr, "!") && !strings.Contains(valStr, "^") {
		parts := strings.SplitN(valStr, "@", 2)
		return litVal{ty: tyObjRef, val: uint32(c.internObjName(parts[1]))}
	}
	if strings.HasPrefix(valStr, "#") && !strings.Contains(valStr, "^") {
		rn := strings.TrimPrefix(valStr, "#")
		if strings.EqualFold(rn, "_hidden") {
			return litVal{ty: tyRoomRef, val: 0xFFFFFFFE}
		}
		if rid, ok := c.roomIDMap[rn]; ok {
			return litVal{ty: tyRoomRef, val: uint32(rid)}
		}
		return litVal{ty: tyStr, val: uint32(c.internStr(valStr))}
	}
	if strings.HasPrefix(valStr, "@@") && !strings.Contains(valStr, "^") {
		return litVal{ty: tyObjRef, val: uint32(c.internObjName(valStr[2:]))}
	}
	if strings.HasPrefix(valStr, "@") && !strings.Contains(valStr, "^") {
		return litVal{ty: tyObjRef, val: uint32(c.internObjName(valStr[1:]))}
	}
	if valStr == "true" {
		return litVal{ty: tyBool, val: 1}
	}
	if valStr == "false" {
		return litVal{ty: tyBool, val: 0}
	}
	if !strings.ContainsAny(valStr, ".eE") {
		if iv, err := strconv.ParseInt(valStr, 10, 32); err == nil {
			return litVal{ty: tyNum, val: uint32(int32(iv))}
		}
	}
	if fv, err := strconv.ParseFloat(valStr, 32); err == nil {
		return litVal{ty: tyFloat, val: math.Float32bits(float32(fv))}
	}
	unq := valStr
	if len(unq) >= 2 && unq[0] == '"' && unq[len(unq)-1] == '"' {
		unq = unq[1 : len(unq)-1]
	}
	return litVal{ty: tyStr, val: uint32(c.internStr(unq))}
}

func (c *compiler) compile() ([]byte, error) {
	// 1. Seed system strings
	c.strEmpty = c.internStr("")
	c.strTrue = c.internStr("true")
	c.strFalse = c.internStr("false")

	promptStr := "> "
	if p, ok := c.proj.Config["_prompt"]; ok {
		promptStr = p
	}
	c.strCfgPrompt = c.internStr(promptStr)

	_, hasEmpty := c.proj.Config["_message_empty_input"]
	c.hasEmptyCfg = hasEmpty

	// 2. Register room IDs (1..N)
	c.rooms = make([]compiledRoom, len(c.proj.RoomOrder)+1)
	for i, rn := range c.proj.RoomOrder {
		c.roomIDMap[rn] = i + 1
	}
	startRoomName := c.proj.ResolveStartRoom(false)
	c.startRoomID = c.roomIDMap[startRoomName]
	if c.startRoomID == 0 && len(c.proj.RoomOrder) > 0 {
		c.startRoomID = 1
	}

	// 3. Vocabulary & Aliases
	c.internWord("room")
	c.internWord("raum")
	for _, grp := range c.proj.AliasGroups {
		if len(grp) == 0 {
			continue
		}
		canonID := c.internWord(grp[0])
		for _, aw := range grp {
			wid := c.internWord(aw)
			c.wordCanon[wid] = canonID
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
	c.roomCanonID = c.wordCanon[c.internWord("room")]

	// 4. Pre-intern variables and scan references
	c.varOpenID = c.internVarName("open")
	c.varSysOpenID = c.internVarName("_open")
	c.tempSlotCmd = c.internTempSlot("_command")
	c.tempSlotObj = c.internTempSlot("_object")
	c.tempSlotObjs = c.internTempSlot("_objects")
	for _, d := range ir.ScriptConfigDefaults {
		slot := c.internPersistSlot(0, 0, d.Name)
		c.persistSpecs[slot].hasInit = true
		c.persistSpecs[slot].init = litVal{ty: tyStr, val: uint32(c.internStr(d.Value))}
	}
	varNames := make([]string, 0, len(c.proj.GlobalVars))
	for k := range c.proj.GlobalVars {
		varNames = append(varNames, k)
	}
	sort.Strings(varNames)
	for _, vn := range varNames {
		slot := c.internPersistSlot(0, 0, vn)
		c.persistSpecs[slot].hasInit = true
		c.persistSpecs[slot].init = c.parseLiteral(c.proj.GlobalVars[vn])
	}
	// Config keys are exposed as global string variables and win on collision
	// with variables.if, matching the Go engine.
	cfgNames := make([]string, 0, len(c.proj.Config))
	for k := range c.proj.Config {
		cfgNames = append(cfgNames, k)
	}
	sort.Strings(cfgNames)
	for _, cn := range cfgNames {
		slot := c.internPersistSlot(0, 0, cn)
		c.persistSpecs[slot].hasInit = true
		c.persistSpecs[slot].init = litVal{ty: tyStr, val: uint32(c.internStr(c.proj.Config[cn]))}
	}
	c.scanProjectForVars()

	// 5. Compile custom words, callbacks, objects, rooms
	c.compileRoutines()

	// Freeze all static string IDs before emitting runtime functions
	c.wordStrIDs = make([]uint32, len(c.words))
	for i := 1; i < len(c.words); i++ {
		c.wordStrIDs[i] = uint32(c.internStr(c.words[i]))
	}
	c.objNameStrIDs = make([]uint32, len(c.objNames))
	for i := 1; i < len(c.objNames); i++ {
		c.objNameStrIDs[i] = uint32(c.internStr(c.objNames[i]))
	}
	c.varNameStrIDs = make([]uint32, len(c.varNames))
	for i := range c.varNames {
		c.varNameStrIDs[i] = uint32(c.internStr(c.varNames[i]))
	}

	// 6. Emit runtime support & VM tables
	c.emitRuntime()
	c.emitParserRuntime()
	c.emitDataTables()

	return c.asm.Build("rt_main")
}

func (c *compiler) scanProjectForVars() {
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
		c.scanNodesForVars(rid, oid, wb.Body)
	}
	cbNames := make([]string, 0, len(c.proj.Callbacks))
	for k := range c.proj.Callbacks {
		cbNames = append(cbNames, k)
	}
	sort.Strings(cbNames)
	for _, cb := range cbNames {
		c.scanNodesForVars(0, 0, c.proj.Callbacks[cb])
	}
	mhNames := make([]string, 0, len(c.proj.MessageHandlers))
	for k := range c.proj.MessageHandlers {
		mhNames = append(mhNames, k)
	}
	sort.Strings(mhNames)
	for _, mk := range mhNames {
		c.scanNodesForVars(0, 0, c.proj.MessageHandlers[mk])
	}
	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		onameID := c.internObjName(obj.Name)
		c.internObjState(0, obj.Name)
		c.scanObjectVars(0, onameID, obj)
	}
	for _, cmd := range c.proj.GlobalCommands {
		c.scanCommandVars(0, 0, cmd)
	}
	for _, rn := range c.proj.RoomOrder {
		rm := c.proj.Rooms[rn]
		rid := c.roomIDMap[rn]
		vnames := make([]string, 0, len(rm.Variables))
		for k := range rm.Variables {
			vnames = append(vnames, k)
		}
		sort.Strings(vnames)
		for _, k := range vnames {
			slot := c.internPersistSlot(rid, 0, k)
			c.persistSpecs[slot].hasInit = true
			c.persistSpecs[slot].init = c.parseLiteral(rm.Variables[k])
		}
		tvnames := make([]string, 0, len(rm.TempVariables))
		for k := range rm.TempVariables {
			tvnames = append(tvnames, k)
		}
		sort.Strings(tvnames)
		for _, k := range tvnames {
			c.internTempSlot(k)
		}
		c.scanNodesForVars(rid, 0, rm.Body)
		for _, cmd := range rm.Commands {
			c.scanCommandVars(rid, 0, cmd)
		}
		for i := range rm.Objects {
			obj := &rm.Objects[i]
			onameID := c.internObjName(obj.Name)
			c.internObjState(rid, obj.Name)
			c.scanObjectVars(rid, onameID, obj)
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
	for _, rn := range c.proj.RoomOrder {
		rm := c.proj.Rooms[rn]
		rid := c.roomIDMap[rn]
		for i := range rm.Objects {
			obj := &rm.Objects[i]
			if raw, ok := obj.Variables["_location"]; ok {
				sid := c.internObjState(rid, obj.Name)
				c.objStates[sid].initLoc = c.resolveAuthoredLocation(rid, raw)
			}
		}
	}

	// Ensure @_player has its starting room resolved
	c.playerStateID = c.internObjState(0, "_player")
	c.objStates[c.playerStateID].initLoc = c.startRoomID

	// Deterministic display-name sort order
	c.objStateSort = make([]int, len(c.objStates))
	for i := range c.objStateSort {
		c.objStateSort[i] = i
	}
	sort.Slice(c.objStateSort, func(a, b int) bool {
		ia, ib := c.objStateSort[a], c.objStateSort[b]
		da := strings.ToLower(c.staticStrs[c.objStates[ia].displayStr])
		db := strings.ToLower(c.staticStrs[c.objStates[ib].displayStr])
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
	if os.roomID > 0 && os.roomID <= len(c.proj.RoomOrder) {
		return "#" + strings.ToLower(c.proj.RoomOrder[os.roomID-1]) + "@" + strings.ToLower(os.name)
	}
	return "@" + strings.ToLower(os.name)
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

func (c *compiler) scanObjectVars(roomID, objNameID int, obj *ir.ObjectDef) {
	vnames := make([]string, 0, len(obj.Variables))
	for k := range obj.Variables {
		vnames = append(vnames, k)
	}
	sort.Strings(vnames)
	for _, k := range vnames {
		if strings.EqualFold(k, "_location") {
			continue
		}
		slot := c.internPersistSlot(roomID, objNameID, k)
		c.persistSpecs[slot].hasInit = true
		c.persistSpecs[slot].init = c.parseLiteral(obj.Variables[k])
	}
	for _, k := range c.proj.InheritedVariableNames(obj) {
		c.internPersistSlot(roomID, objNameID, k)
	}
	tvnames := make([]string, 0, len(obj.TempVariables))
	for k := range obj.TempVariables {
		tvnames = append(tvnames, k)
	}
	sort.Strings(tvnames)
	for _, k := range tvnames {
		c.internTempSlot(k)
	}
	for _, g := range obj.Guards {
		for _, pf := range g.PriorFalse {
			c.scanTokensForVars(roomID, objNameID, pf)
		}
		c.scanTokensForVars(roomID, objNameID, g.Cond)
	}
	c.scanNodesForVars(roomID, objNameID, obj.Body)
	for _, cmd := range obj.Commands {
		c.scanCommandVars(roomID, objNameID, cmd)
	}
}

func (c *compiler) scanCommandVars(roomID, objNameID int, cmd ir.CommandDef) {
	for _, g := range cmd.Guards {
		for _, pf := range g.PriorFalse {
			c.scanTokensForVars(roomID, objNameID, pf)
		}
		c.scanTokensForVars(roomID, objNameID, g.Cond)
	}
	c.scanNodesForVars(roomID, objNameID, cmd.Body)
}

func (c *compiler) scanNodesForVars(roomID, objNameID int, nodes []ir.Node) {
	for _, n := range nodes {
		switch x := n.(type) {
		case ir.TextNode:
			for _, p := range x.Parts {
				if p.Kind == ir.TextVar {
					c.scanVarToken(roomID, objNameID, p.Value)
				}
			}
		case ir.ScriptNode:
			c.scanTokensForVars(roomID, objNameID, x.Tokens)
		case ir.IfChainNode:
			for _, br := range x.Branches {
				c.scanTokensForVars(roomID, objNameID, br.CondTokens)
				c.scanNodesForVars(roomID, objNameID, br.Body)
			}
		case ir.WhileNode:
			c.scanTokensForVars(roomID, objNameID, x.CondTokens)
			c.scanNodesForVars(roomID, objNameID, x.Body)
		case ir.IterLoopNode:
			c.internVarName(x.VarName)
			c.scanTokensForVars(roomID, objNameID, x.ExprTokens)
			c.scanNodesForVars(roomID, objNameID, x.Body)
		case ir.ChoiceNode:
			for _, opt := range x.Options {
				c.scanNodesForVars(roomID, objNameID, opt.Body)
			}
		case ir.InputNode:
			if x.Prompt != nil {
				c.scanNodesForVars(roomID, objNameID, []ir.Node{*x.Prompt})
			}
			c.scanVarToken(roomID, objNameID, x.Spec.VarRef)
			if x.Spec.HasMin {
				c.scanTokensForVars(roomID, objNameID, []string{x.Spec.MinExpr})
			}
			if x.Spec.HasMax {
				c.scanTokensForVars(roomID, objNameID, []string{x.Spec.MaxExpr})
			}
		case ir.VarDefNode:
			if !strings.EqualFold(x.Name, "_location") {
				c.internPersistSlot(roomID, objNameID, x.Name)
			}
		case ir.TempVarDefNode:
			c.internTempSlot(x.Name)
		}
	}
}

func (c *compiler) scanTokensForVars(roomID, objNameID int, tokens []string) {
	for _, tok := range tokens {
		if ir.IsVariableRefToken(tok) || ir.IsTempVariableRefToken(tok) {
			c.scanVarToken(roomID, objNameID, tok)
			continue
		}
		if strings.HasPrefix(tok, "@") && !strings.Contains(tok, "$") {
			if strings.HasPrefix(tok, "@@") {
				c.internObjState(0, tok[2:])
			} else {
				c.internObjState(roomID, tok[1:])
			}
			continue
		}
		if strings.HasPrefix(tok, "#") && strings.Contains(tok, "@") && !strings.Contains(tok, "$") && !strings.Contains(tok, "!") {
			parts := strings.SplitN(tok, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(parts[0][1:])]
			c.internObjState(rid, parts[1])
		}
	}
}

func (c *compiler) scanVarToken(roomID, objNameID int, tok string) {
	if strings.HasPrefix(tok, "&") {
		c.internTempSlot(tok)
		return
	}
	if tok == "$_mud" || tok == "$_go" || tok == "$_js" || tok == "$_c" || tok == "$_z" || tok == "$_glulx" || tok == "$_php" || tok == "$_room" || tok == "$_input" || tok == "$_object" || tok == "$_focus" || tok == "$_name" || tok == "$_room_name" || tok == "$_object_name" || tok == "$_ai_mode" || tok == "$$_ai_mode" || tok == "$_player" || tok == "$$_player" || tok == "$_player_name" || tok == "$$_player_name" || tok == "$_mud_user" || tok == "$$_mud_user" {
		return
	}
	if strings.HasSuffix(tok, "$_name") {
		return
	}
	if strings.HasSuffix(tok, "$_amount") || strings.HasSuffix(tok, "$_location") {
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

func (c *compiler) compileRoutines() {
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
		c.emitFunction(c.wordBodyFns[i], rid, oid, wb.Body)
	}

	cbNames := make([]string, 0, len(c.proj.Callbacks))
	for k := range c.proj.Callbacks {
		cbNames = append(cbNames, k)
	}
	sort.Strings(cbNames)
	for _, cbName := range cbNames {
		sym := fmt.Sprintf("if_cb_%s", sanitizeGlulxSym(cbName))
		c.callbackFns[cbName] = sym
		c.emitFunction(sym, 0, 0, c.proj.Callbacks[cbName])
	}
	mhNames := make([]string, 0, len(c.proj.MessageHandlers))
	for k := range c.proj.MessageHandlers {
		mhNames = append(mhNames, k)
	}
	sort.Strings(mhNames)
	for _, mk := range mhNames {
		nodes := c.proj.MessageHandlers[mk]
		if len(nodes) > 0 {
			sym := fmt.Sprintf("if_msg_%s", sanitizeGlulxSym(mk))
			c.msgFns[mk] = sym
			c.emitFunction(sym, 0, 0, nodes)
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
					c.objs[idx].parentObjID = pIdx
				}
			}
		}
	}

	c.globalCmdStart = len(c.cmds)
	for _, cmd := range c.proj.GlobalCommands {
		c.compileCommand(0, 0, -1, cmd)
	}
	c.globalCmdCount = len(c.cmds) - c.globalCmdStart

	// Global scoring: longest (most specific) patterns first, so
	// runtime first-match equals best-match. Stable: earliest
	// definition wins ties (mirrors the Go engine's global stage).
	seg := c.cmds[c.globalCmdStart : c.globalCmdStart+c.globalCmdCount]
	sort.SliceStable(seg, func(i, j int) bool { return seg[i].patLen > seg[j].patLen })

	for _, rn := range c.proj.RoomOrder {
		rm := c.proj.Rooms[rn]
		rid := c.roomIDMap[rn]

		var cr compiledRoom
		cr.nameStrID = c.internStr(rn)
		cr.refStrID = c.internStr("#" + rn)
		cr.labelStrID = c.internStr(c.proj.RoomDisplayName(rn))

		// Room temp seeding function
		var tempEntries []struct{ name, val string }
		for k, v := range rm.TempVariables {
			tempEntries = append(tempEntries, struct{ name, val string }{k, v})
		}
		sort.Slice(tempEntries, func(i, j int) bool { return tempEntries[i].name < tempEntries[j].name })
		for i := range rm.Objects {
			o := &rm.Objects[i]
			if o.Parent != "" {
				var chain []*ir.ObjectDef
				visited := make(map[string]bool)
				curr := strings.ToLower(o.Parent)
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
				for j := len(chain) - 1; j >= 0; j-- {
					var pTemps []struct{ name, val string }
					for k, v := range chain[j].TempVariables {
						pTemps = append(pTemps, struct{ name, val string }{k, v})
					}
					sort.Slice(pTemps, func(a, b int) bool { return pTemps[a].name < pTemps[b].name })
					tempEntries = append(tempEntries, pTemps...)
				}
			}
			var oTemps []struct{ name, val string }
			for k, v := range o.TempVariables {
				oTemps = append(oTemps, struct{ name, val string }{k, v})
			}
			sort.Slice(oTemps, func(a, b int) bool { return oTemps[a].name < oTemps[b].name })
			tempEntries = append(tempEntries, oTemps...)
		}
		if len(tempEntries) > 0 {
			seedFn := fmt.Sprintf("if_room_seed_temp_%d", rid)
			fb := NewFuncBuilder(seedFn, 0)
			for _, ent := range tempEntries {
				slot := c.internTempSlot(ent.name)
				lv := c.parseLiteral(ent.val)
				fb.AStore(Sym("temp_ty"), Imm(int32(slot)), ImmU32(lv.ty))
				fb.AStore(Sym("temp_val"), Imm(int32(slot)), ImmU32(lv.val))
			}
			fb.ReturnZero()
			c.asm.AddFunc(fb)
			cr.seedTempFn = seedFn
		}

		// Room desc & enter callbacks
		var descNodes, otherNodes []ir.Node
		for _, n := range rm.Body {
			if tn, ok := n.(ir.TextNode); ok {
				descNodes = append(descNodes, tn)
			} else {
				otherNodes = append(otherNodes, n)
			}
		}
		if len(descNodes) > 0 {
			fn := fmt.Sprintf("if_room_desc_%d", rid)
			c.emitFunction(fn, rid, 0, descNodes)
			cr.descFn = fn
		}
		if len(rm.Body) > 0 {
			if len(otherNodes) == 0 && cr.descFn != "" {
				cr.enterFn = cr.descFn
			} else {
				fn := fmt.Sprintf("if_room_enter_%d", rid)
				c.emitFunction(fn, rid, 0, rm.Body)
				cr.enterFn = fn
			}
		}
		if len(rm.OnEnter) > 0 {
			fn := fmt.Sprintf("if_room_on_enter_%d", rid)
			c.emitFunction(fn, rid, 0, rm.OnEnter)
			cr.onEnterFn = fn
		}
		if len(rm.OnExit) > 0 {
			fn := fmt.Sprintf("if_room_on_exit_%d", rid)
			c.emitFunction(fn, rid, 0, rm.OnExit)
			cr.onExitFn = fn
		}

		cr.cmdStart = len(c.cmds)
		for _, cmd := range rm.Commands {
			c.compileCommand(rid, 0, -1, cmd)
		}
		cr.cmdCount = len(c.cmds) - cr.cmdStart
		if cr.cmdCount > 1 {
			rseg := c.cmds[cr.cmdStart : cr.cmdStart+cr.cmdCount]
			sort.SliceStable(rseg, func(i, j int) bool { return rseg[i].patLen > rseg[j].patLen })
		}

		cr.objStart = len(c.roomObjs)
		for i := range rm.Objects {
			obj := &rm.Objects[i]
			for _, co := range c.expandObjectAlts(rid, obj) {
				oid := len(c.objs)
				c.objs = append(c.objs, co)
				c.roomObjs = append(c.roomObjs, oid)
			}
		}
		cr.objCount = len(c.roomObjs) - cr.objStart
		c.rooms[rid] = cr
	}
}

func isInternalObjectWord(w string) bool {
	return strings.HasPrefix(w, "_") || strings.Contains(w, ":")
}

func (c *compiler) compileObject(roomID int, obj *ir.ObjectDef) compiledObj {
	onameID := c.internObjName(obj.Name)
	stateID := c.internObjState(roomID, obj.Name)

	parentID := -1
	if obj.Parent != "" {
		if pid, ok := c.globalObjMap[strings.ToLower(obj.Parent)]; ok {
			parentID = pid
		}
	}

	ms := len(c.objWords)
	internalBase := isInternalObjectWord(obj.Name)
	for _, w := range obj.Names {
		if isInternalObjectWord(w) {
			internalBase = true
			break
		}
	}
	mc := 0
	os := len(c.objWords)
	oc := 0
	nameWordID := 0
	if !internalBase {
		nameWordID = c.internWord(obj.Name)
		for _, w := range obj.Names {
			if wid := c.internWord(w); wid != 0 {
				c.objWords = append(c.objWords, wid)
			}
		}
		mc = len(c.objWords) - ms
		os = len(c.objWords)
		for _, w := range obj.OptionalNames {
			if wid := c.internWord(w); wid != 0 {
				c.objWords = append(c.objWords, wid)
			}
		}
		oc = len(c.objWords) - os
	}

	guardFn := c.emitBoolGuard(roomID, onameID, obj.Guards)
	var descFn string
	if len(obj.Body) > 0 {
		c.fnCounter++
		descFn = fmt.Sprintf("if_obj_desc_%d", c.fnCounter)
		c.emitFunction(descFn, roomID, onameID, obj.Body)
	}

	cs := len(c.cmds)
	objIdx := len(c.objs)
	for _, cmd := range obj.Commands {
		c.compileCommand(roomID, onameID, objIdx, cmd)
	}
	cc := len(c.cmds) - cs

	isGlob := 0
	if obj.IsGlobal {
		isGlob = 1
	}

	return compiledObj{
		nameID:      onameID,
		nameWordID:  nameWordID,
		stateID:     stateID,
		cmdStart:    cs,
		cmdCount:    cc,
		parentObjID: parentID,
		guardFn:     guardFn,
		descFn:      descFn,
		roomID:      roomID,
		isGlobal:    isGlob,
		mandStart:   ms,
		mandCount:   mc,
		optStart:    os,
		optCount:    oc,
	}
}

// expandObjectAlts compiles the canonical entry once, then clones it per
// stacked-@ alternative with that alternative's own mandatory/optional word
// ranges. All entries share name/state/commands/parent identity.
func (c *compiler) expandObjectAlts(roomID int, obj *ir.ObjectDef) []compiledObj {
	base := c.compileObject(roomID, obj)
	if len(obj.Alts) <= 1 {
		return []compiledObj{base}
	}
	ci := obj.CanonAlt
	if ci < 0 || ci >= len(obj.Alts) {
		ci = 0
	}
	entries := make([]compiledObj, len(obj.Alts))
	for i := range obj.Alts {
		if i == ci {
			entries[i] = base
			continue
		}
		e := base
		e.mandStart = len(c.objWords)
		internalAlt := false
		for _, w := range obj.Alts[i] {
			if isInternalObjectWord(w) {
				internalAlt = true
				break
			}
		}
		if internalAlt {
			e.nameWordID = 0
			e.mandCount = 0
			e.optStart = len(c.objWords)
			e.optCount = 0
		} else {
			for _, w := range obj.Alts[i] {
				if wid := c.internWord(w); wid != 0 {
					c.objWords = append(c.objWords, wid)
				}
			}
			e.mandCount = len(c.objWords) - e.mandStart
			var opts []string
			if i < len(obj.AltOptionals) {
				opts = obj.AltOptionals[i]
			}
			e.optStart = len(c.objWords)
			for _, w := range opts {
				if wid := c.internWord(w); wid != 0 {
					c.objWords = append(c.objWords, wid)
				}
			}
			e.optCount = len(c.objWords) - e.optStart
		}
		entries[i] = e
	}
	return entries
}

func (c *compiler) compileCommand(roomID, objNameID, sourceObj int, cmd ir.CommandDef) {
	guardFn := c.emitBoolGuard(roomID, objNameID, cmd.Guards)
	var bodyFn string
	if len(cmd.Body) > 0 {
		c.fnCounter++
		bodyFn = fmt.Sprintf("if_cmd_body_%d", c.fnCounter)
		c.emitFunction(bodyFn, roomID, objNameID, cmd.Body)
	}

	for _, pat := range cmd.Aliases {
		if len(pat) == 0 {
			continue
		}
		ps := len(c.cmdPats)
		rank := 0
		for _, tok := range pat {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			if spec, ok := ir.ParsePlaceholderSpec(tok); ok {
				vID := c.internVarName(spec.VarName)
				switch spec.Type {
				case "number", "float":
					c.cmdPats = append(c.cmdPats, cmdPatItem{kind: 2, val: vID})
					rank += 5
				case "object":
					c.cmdPats = append(c.cmdPats, cmdPatItem{kind: 3, val: vID})
					rank += 10
				case "text":
					c.cmdPats = append(c.cmdPats, cmdPatItem{kind: 4, val: vID})
					rank += 1
				default:
					c.cmdPats = append(c.cmdPats, cmdPatItem{kind: 1, val: vID})
					rank += 10
				}
				continue
			}
			wid := c.internWord(tok)
			c.cmdPats = append(c.cmdPats, cmdPatItem{kind: 0, val: wid})
			rank += 100
		}
		pl := len(c.cmdPats) - ps
		if pl == 0 {
			continue
		}
		c.cmds = append(c.cmds, compiledCmd{
			patStart:  ps,
			patLen:    pl,
			guardFn:   guardFn,
			bodyFn:    bodyFn,
			sourceObj: sourceObj,
			rank:      rank,
		})
	}
}

func (c *compiler) emitBoolGuard(roomID, objNameID int, guards []ir.GuardBranch) string {
	if len(guards) == 0 {
		return ""
	}
	c.guardCounter++
	sym := fmt.Sprintf("if_guard_%d", c.guardCounter)
	// Local 0 = loop/branch scratch
	fb := NewFuncBuilder(sym, 1)
	for _, g := range guards {
		for _, pf := range g.PriorFalse {
			fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
			c.emitTokens(fb, roomID, objNameID, pf)
			fb.CallF("rt_pop_bool", Local(0))
			ret0Lbl := fb.NewLabel("g_false")
			nextLbl := fb.NewLabel("g_next")
			fb.JNZ(Local(0), ret0Lbl)
			fb.Jump(nextLbl)
			fb.Mark(ret0Lbl)
			fb.ReturnZero()
			fb.Mark(nextLbl)
		}
		if len(g.Cond) > 0 {
			fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
			c.emitTokens(fb, roomID, objNameID, g.Cond)
			fb.CallF("rt_pop_bool", Local(0))
			ret0Lbl := fb.NewLabel("g_false2")
			nextLbl := fb.NewLabel("g_next2")
			fb.JZ(Local(0), ret0Lbl)
			fb.Jump(nextLbl)
			fb.Mark(ret0Lbl)
			fb.ReturnZero()
			fb.Mark(nextLbl)
		}
	}
	fb.ReturnOne()
	c.asm.AddFunc(fb)
	return sym
}

func (c *compiler) emitFunction(sym string, roomID, objNameID int, nodes []ir.Node) {
	// Locals:
	// L0: condition / scratch
	// L1: choice / loop temp
	// L2: loop temp
	// L3: loop temp
	fb := NewFuncBuilder(sym, 4)
	prevRet := c.glRetLbl
	prevLoop := c.glCurLoop
	c.glRetLbl = fb.NewLabel("fn_ret")
	c.glCurLoop = nil
	c.emitNodes(fb, roomID, objNameID, nodes)
	fb.Mark(c.glRetLbl)
	fb.ReturnZero()
	c.glRetLbl = prevRet
	c.glCurLoop = prevLoop
	c.asm.AddFunc(fb)
}

func (c *compiler) emitFlowCheck(fb *FuncBuilder) {
	okLbl := fb.NewLabel("fl_ok")
	fb.JZ(Addr("g_flow_sig"), okLbl)
	if c.glCurLoop != nil {
		notBrk := fb.NewLabel("fl_nb")
		notCont := fb.NewLabel("fl_nc")
		fb.JNE(Addr("g_flow_sig"), Imm(1), notBrk)
		fb.Copy(Zero(), Addr("g_flow_sig"))
		fb.Jump(c.glCurLoop.breakLbl)
		fb.Mark(notBrk)
		fb.JNE(Addr("g_flow_sig"), Imm(2), notCont)
		fb.Copy(Zero(), Addr("g_flow_sig"))
		fb.Jump(c.glCurLoop.contLbl)
		fb.Mark(notCont)
		if c.glCurLoop.isIter && c.glCurLoop.exitPopLbl != "" {
			fb.Jump(c.glCurLoop.exitPopLbl)
		} else {
			fb.Jump(c.glRetLbl)
		}
	} else {
		fb.Jump(c.glRetLbl)
	}
	fb.Mark(okLbl)
}

func emitGlulxStyleCall(fb *FuncBuilder, st tagreg.StyleTag) {
	channel := -1
	val := 0
	switch st.Kind {
	case tagreg.StyleFg:
		channel = 0
		val = tagreg.PaletteIndex(st.Color)
	case tagreg.StyleBg:
		channel = 1
		val = tagreg.PaletteIndex(st.Color)
	case tagreg.StyleBold:
		channel = 2
		val = 1
	case tagreg.StyleItalic:
		channel = 3
		val = 1
	case tagreg.StyleReverse:
		channel = 4
		val = 1
	case tagreg.StyleFixed:
		channel = 5
		val = 1
	case tagreg.StyleReset:
		fb.CallF("rt_style_reset", Discard())
		return
	}
	if channel < 0 {
		return
	}
	if st.Close {
		fb.CallFI("rt_style_close", Imm(int32(channel)), Discard())
	} else {
		fb.CallFII("rt_style_open", Imm(int32(channel)), Imm(int32(val)), Discard())
	}
}

func (c *compiler) emitNodes(fb *FuncBuilder, roomID, objNameID int, nodes []ir.Node) {
	for _, n := range nodes {
		switch x := n.(type) {
		case ir.TextNode:
			for _, p := range x.Parts {
				switch p.Kind {
				case ir.TextLit:
					if p.Value != "" {
						fb.Add(Addr("g_output_seq"), Imm(1), Addr("g_output_seq"))
						c.asm.EmitPrintLit(fb, p.Value)
					}
				case ir.TextVar:
					c.emitPushVarRef(fb, roomID, objNameID, p.Value)
					fb.CallF("rt_resolve_top", Discard())
					fb.CallF("rt_print_popped", Discard())
				case ir.TextNewline:
					cnt := p.Count
					if cnt < 1 {
						cnt = 1
					}
					for k := 0; k < cnt; k++ {
						fb.Add(Addr("g_output_seq"), Imm(1), Addr("g_output_seq"))
						fb.StreamChar(Imm('\n'))
					}
				case ir.TextStylePart:
					if c.tags {
						emitGlulxStyleCall(fb, p.Style)
					}
				}
			}
			if !x.SuppressNewline {
				fb.Add(Addr("g_output_seq"), Imm(1), Addr("g_output_seq"))
				fb.StreamChar(Imm('\n'))
			}

		case ir.ScriptNode:
			if x.ClearStack {
				fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
			}
			c.emitTokens(fb, roomID, objNameID, x.Tokens)

		case ir.IfChainNode:
			endLbl := fb.NewLabel("if_end")
			for _, br := range x.Branches {
				if len(br.CondTokens) > 0 {
					nextLbl := fb.NewLabel("if_else")
					fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
					c.emitTokens(fb, roomID, objNameID, br.CondTokens)
					fb.CallF("rt_pop_bool", Local(0))
					fb.JZ(Local(0), nextLbl)
					c.emitNodes(fb, roomID, objNameID, br.Body)
					fb.Jump(endLbl)
					fb.Mark(nextLbl)
				} else {
					c.emitNodes(fb, roomID, objNameID, br.Body)
				}
			}
			fb.Mark(endLbl)

		case ir.WhileNode:
			headLbl := fb.NewLabel("whl_top")
			endLbl := fb.NewLabel("whl_end")
			prevLoop := c.glCurLoop
			var parentExitPop string
			if prevLoop != nil {
				parentExitPop = prevLoop.exitPopLbl
			}
			c.glCurLoop = &glLoopCtx{breakLbl: endLbl, contLbl: headLbl, exitPopLbl: parentExitPop, isIter: false}
			fb.Mark(headLbl)
			fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
			c.emitTokens(fb, roomID, objNameID, x.CondTokens)
			fb.CallF("rt_pop_bool", Local(0))
			fb.JZ(Local(0), endLbl)
			c.emitNodes(fb, roomID, objNameID, x.Body)
			fb.Jump(headLbl)
			fb.Mark(endLbl)
			c.glCurLoop = prevLoop
			c.emitFlowCheck(fb)

		case ir.IterLoopNode:
			c.emitIterLoop(fb, roomID, objNameID, x)

		case ir.InputNode:
			if x.Prompt != nil {
				c.emitNodes(fb, roomID, objNameID, []ir.Node{*x.Prompt})
			}
			fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
			switch x.Spec.Type {
			case "text":
				fb.CallF("rt_word_input", Discard())
			case "word":
				fb.CallF("rt_word_input_word", Discard())
			case "number":
				minTok := "-2147483647"
				if x.Spec.HasMin {
					minTok = x.Spec.MinExpr
				}
				maxTok := "2147483647"
				if x.Spec.HasMax {
					maxTok = x.Spec.MaxExpr
				}
				c.emitPushToken(fb, roomID, objNameID, minTok, false)
				c.emitPushToken(fb, roomID, objNameID, maxTok, false)
				fb.CallFI("rt_word_input_number", Zero(), Discard())
			case "float":
				minTok := "-1e30"
				if x.Spec.HasMin {
					minTok = x.Spec.MinExpr
				}
				maxTok := "1e30"
				if x.Spec.HasMax {
					maxTok = x.Spec.MaxExpr
				}
				c.emitPushToken(fb, roomID, objNameID, minTok, false)
				c.emitPushToken(fb, roomID, objNameID, maxTok, false)
				fb.CallFI("rt_word_input_number", Imm(1), Discard())
			case "password":
				c.warnOnce("input_password", "password input is not supported in Glulx CLI mode")
				fb.CallF("rt_word_unsupported_mud", Discard())
			default:
				fb.CallF("rt_word_input", Discard())
			}
			c.emitPushVarRef(fb, roomID, objNameID, x.Spec.VarRef)
			fb.CallF("rt_word_set", Discard())

		case ir.ChoiceNode:
			opts := make([]compiledChoiceOpt, 0, len(x.Options))
			for _, opt := range x.Options {
				c.fnCounter++
				optFn := fmt.Sprintf("if_choice_%d", c.fnCounter)
				c.emitFunction(optFn, roomID, objNameID, opt.Body)
				var condFn string
				if len(opt.CondTokens) > 0 {
					c.fnCounter++
					condFn = fmt.Sprintf("if_choice_cond_%d", c.fnCounter)
					cfb := NewFuncBuilder(condFn, 3)
					cfb.Copy(Addr("g_sp"), Local(1))
					cfb.Copy(Addr("g_stack_base"), Local(2))
					cfb.Copy(Local(1), Addr("g_stack_base"))
					c.emitTokens(cfb, roomID, objNameID, opt.CondTokens)
					cfb.CallF("rt_pop_bool", Local(0))
					cfb.Copy(Local(1), Addr("g_sp"))
					cfb.Copy(Local(2), Addr("g_stack_base"))
					cfb.Return(Local(0))
					c.asm.AddFunc(cfb)
				}
				keyStr := strings.ToLower(opt.Key)
				valStrID := c.strEmpty
				if opt.AutoNum {
					keyStr = "0"
					if opt.Value != "" {
						valStrID = c.internStr(strings.ToLower(opt.Value))
					}
				}
				opts = append(opts, compiledChoiceOpt{
					hdrStrID:  c.internStr(opt.Header),
					keyStrID:  c.internStr(keyStr),
					valStrID:  valStrID,
					fullStrID: c.internStr(strings.ToLower(opt.FullText)),
					descStrID: c.internStr(opt.Description),
					condFn:    condFn,
					bodyFn:    optFn,
				})
			}
			optStart := len(c.choices)
			c.choices = append(c.choices, opts...)
			optCount := len(opts)
			promptID := c.strEmpty
			if x.Prompt != "" {
				promptID = c.internStr(x.Prompt)
			}
			fb.CallFIII("rt_present_choice", Imm(int32(optStart)), Imm(int32(optCount)), Imm(int32(promptID)), Discard())
			c.emitFlowCheck(fb)

		case ir.VarDefNode:
			if strings.EqualFold(x.Name, "_location") {
				continue
			}
			slot := c.internPersistSlot(roomID, objNameID, x.Name)
			c.emitPushToken(fb, roomID, objNameID, x.Value, false)
			fb.CallFII("rt_push", Imm(tyVarRef), Imm(int32(slot)), Discard())
			fb.CallF("rt_word_set", Discard())

		case ir.TempVarDefNode:
			c.internTempSlot(x.Name)
			c.emitPushToken(fb, roomID, objNameID, x.Value, true)
			c.emitPushVarRef(fb, roomID, objNameID, "&"+x.Name)
			fb.CallF("rt_word_set", Discard())
		}
	}
}

func (c *compiler) emitCheckNeedSpace(fb *FuncBuilder) {
	skipLbl := fb.NewLabel("no_sp")
	fb.JZ(Addr("g_need_space"), skipLbl)
	fb.StreamChar(Imm(' '))
	fb.Mark(skipLbl)
}

func (c *compiler) emitIterLoop(fb *FuncBuilder, roomID, objNameID int, loop ir.IterLoopNode) {
	vid := c.internVarName(loop.VarName)
	fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
	c.emitTokens(fb, roomID, objNameID, loop.ExprTokens)

	fb.CallFI("rt_loop_push", Imm(int32(vid)), Local(1)) // L1 = count
	endLbl := fb.NewLabel("iter_end")
	contLbl := fb.NewLabel("iter_cont")
	topLbl := fb.NewLabel("iter_top")
	fb.JZ(Local(1), endLbl)

	prevLoop := c.glCurLoop
	c.glCurLoop = &glLoopCtx{breakLbl: endLbl, contLbl: contLbl, exitPopLbl: endLbl, isIter: true}

	fb.Copy(Zero(), Local(2)) // L2 = iter index
	fb.Mark(topLbl)
	fb.JGE(Local(2), Local(1), endLbl)
	fb.CallFI("rt_loop_set_idx", Local(2), Discard())
	c.emitNodes(fb, roomID, objNameID, loop.Body)
	fb.Mark(contLbl)
	fb.Add(Local(2), Imm(1), Local(2))
	fb.Jump(topLbl)
	fb.Mark(endLbl)
	fb.CallF("rt_loop_pop", Discard())
	c.glCurLoop = prevLoop
	c.emitFlowCheck(fb)
}

func (c *compiler) emitTokens(fb *FuncBuilder, roomID, objNameID int, tokens []string) {
	blockDepth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		word := tokens[i]
		if word == ")" {
			fb.CallF("rt_block_open", Discard())
			blockDepth++
			continue
		}
		if word == "(" {
			fb.CallF("rt_block_close", Discard())
			blockDepth--
			continue
		}
		c.emitWord(fb, roomID, objNameID, word, blockDepth)
	}
}

func (c *compiler) emitWord(fb *FuncBuilder, roomID, objNameID int, word string, blockDepth int) {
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
					fb.CallFII("rt_push", Imm(tyNum), Imm(int32(seq[k])), Discard())
				}
				return
			}
		}
	}

	if ir.IsValueOrRefLiteral(word) {
		c.emitPushToken(fb, roomID, objNameID, word, false)
		return
	}

	switch word {
	case "goto":
		fb.CallF("rt_word_goto", Discard())
	case "look":
		fb.CallF("rt_word_look", Discard())
	case "stack_clear":
		fb.Copy(Addr("g_stack_base"), Addr("g_sp"))
	case "dup":
		fb.CallF("rt_word_dup", Discard())
	case "drop":
		fb.CallF("rt_word_stack_drop", Discard())
	case "swap":
		fb.CallF("rt_word_swap", Discard())
	case "over":
		fb.CallF("rt_word_over", Discard())
	case "break":
		if blockDepth > 0 {
			fb.CallFI("rt_block_unwind", Imm(int32(blockDepth)), Discard())
		}
		if c.glCurLoop != nil {
			fb.Copy(Zero(), Addr("g_flow_sig"))
			fb.Jump(c.glCurLoop.breakLbl)
		} else {
			fb.Copy(Imm(1), Addr("g_flow_sig"))
			fb.Jump(c.glRetLbl)
		}
	case "continue":
		if blockDepth > 0 {
			fb.CallFI("rt_block_unwind", Imm(int32(blockDepth)), Discard())
		}
		if c.glCurLoop != nil {
			fb.Copy(Zero(), Addr("g_flow_sig"))
			fb.Jump(c.glCurLoop.contLbl)
		} else {
			fb.Copy(Imm(2), Addr("g_flow_sig"))
			fb.Jump(c.glRetLbl)
		}
	case "return":
		if blockDepth > 0 {
			fb.CallFI("rt_block_unwind", Imm(int32(blockDepth)), Discard())
		}
		fb.Copy(Imm(3), Addr("g_flow_sig"))
		if c.glCurLoop != nil && c.glCurLoop.exitPopLbl != "" {
			fb.Jump(c.glCurLoop.exitPopLbl)
		} else {
			fb.Jump(c.glRetLbl)
		}
	case "call":
		fb.CallF("rt_word_call", Discard())
	case "word_of":
		fb.CallF("rt_word_of", Discard())
	case "reset":
		fb.CallF("rt_word_reset", Discard())
	case "quit":
		fb.Copy(Imm(1), Addr("g_quit"))
	case "save":
		fb.CallF("rt_word_save", Discard())
	case "load":
		fb.CallF("rt_word_load", Discard())
	case "stack":
		fb.CallF("rt_word_stack", Discard())
	case "stack_size":
		fb.CallF("rt_word_stack_size", Discard())
	case "print":
		fb.CallF("rt_print_popped", Discard())
	case "not":
		fb.CallF("rt_word_not", Discard())
	case "and":
		fb.CallF("rt_word_and", Discard())
	case "or":
		fb.CallF("rt_word_or", Discard())
	case "and_all":
		fb.CallF("rt_word_and_all", Discard())
	case "or_all":
		fb.CallF("rt_word_or_all", Discard())
	case "and_n":
		fb.CallF("rt_word_and_n", Discard())
	case "or_n":
		fb.CallF("rt_word_or_n", Discard())
	case "+":
		fb.CallF("rt_word_add", Discard())
	case "-":
		fb.CallF("rt_word_sub", Discard())
	case "*":
		fb.CallF("rt_word_mul", Discard())
	case "/":
		fb.CallF("rt_word_div", Discard())
	case "mod":
		fb.CallF("rt_word_mod", Discard())
	case "min":
		fb.CallF("rt_word_min", Discard())
	case "max":
		fb.CallF("rt_word_max", Discard())
	case "floor":
		fb.CallF("rt_word_floor", Discard())
	case "abs":
		fb.CallF("rt_word_abs", Discard())
	case "time_ms":
		fb.CallF("rt_word_time_ms", Discard())
	case "pick":
		fb.CallF("rt_word_pick", Discard())
	case "str_concat":
		fb.CallF("rt_word_str_concat", Discard())
	case "str_contains":
		fb.CallF("rt_word_str_contains", Discard())
	case "str_len":
		fb.CallF("rt_word_str_len", Discard())
	case "str_lower":
		fb.CallF("rt_word_str_lower", Discard())
	case "str_upper":
		fb.CallF("rt_word_str_upper", Discard())
	case "str_trim":
		fb.CallF("rt_word_str_trim", Discard())
	case "str_starts_with":
		fb.CallF("rt_word_str_starts_with", Discard())
	case "str_ends_with":
		fb.CallF("rt_word_str_ends_with", Discard())
	case "str_split":
		fb.CallF("rt_word_str_split", Discard())
	case "to_number":
		fb.CallF("rt_word_to_number", Discard())
	case "random":
		fb.CallF("rt_word_random", Discard())
	case "=":
		fb.CallF("rt_word_eq", Discard())
	case "!=":
		fb.CallF("rt_word_neq", Discard())
	case ">":
		fb.CallF("rt_word_gt", Discard())
	case "<":
		fb.CallF("rt_word_lt", Discard())
	case ">=":
		fb.CallF("rt_word_gte", Discard())
	case "<=":
		fb.CallF("rt_word_lte", Discard())
	case "player_inventory":
		fb.CallF("rt_word_inventory_push", Discard())
	case "player_inventory_print":
		fb.CallF("rt_word_inventory_print", Discard())
	case "ambiguous_objects":
		fb.CallF("rt_word_ambiguous_objects", Discard())
	case "player_take":
		fb.CallF("rt_word_take", Discard())
	case "player_drop":
		fb.CallF("rt_word_drop", Discard())
	case "player_use":
		fb.CallF("rt_word_use", Discard())
	case "player_has":
		fb.CallF("rt_word_has", Discard())
	case "player_set":
		fb.CallF("rt_word_player_set", Discard())
	case "object_move":
		fb.CallF("rt_word_object_move", Discard())
	case "object_hide":
		fb.CallF("rt_word_object_hide", Discard())
	case "object_show":
		fb.CallF("rt_word_object_show", Discard())
	case "object_parent":
		fb.CallF("rt_word_object_parent", Discard())
	case "object_inside":
		fb.CallF("rt_word_object_inside", Discard())
	case "object_count":
		fb.CallF("rt_word_object_count", Discard())
	case "object_children":
		fb.CallF("rt_word_object_children", Discard())
	case "object_children_print":
		fb.CallF("rt_word_object_children_print", Discard())
	case "objects_here":
		fb.CallF("rt_word_objects_here", Discard())
	case "object_moved":
		fb.CallF("rt_word_object_moved", Discard())
	case "object_describe":
		fb.CallF("rt_word_object_describe", Discard())
	case "room_name":
		fb.CallF("rt_word_room_name", Discard())
	case "object_name":
		fb.CallF("rt_word_object_name", Discard())
	case "current_room_name":
		fb.CallF("rt_word_current_room_name", Discard())
	case "current_object_name":
		fb.CallF("rt_word_current_object_name", Discard())
	case "set":
		fb.CallF("rt_word_set", Discard())
	case "get":
		fb.CallF("rt_word_get", Discard())
	case "unset":
		fb.CallF("rt_word_unset", Discard())
	case "exists":
		fb.CallF("rt_word_exists", Discard())
	case "object_holder":
		fb.CallF("rt_word_stack_drop", Discard())
		fb.CallFII("rt_push", Imm(tyStr), ImmU32(uint32(c.internStr(""))), Discard())
	case "mud_say", "mud_emote", "mud_broadcast", "mud_whisper", "mud_give", "mud_online", "mud_players_here", "mud_login", "mud_logout", "mud_create_user", "mud_delete_user", "mud_change_username", "mud_change_password":
		c.warnOnce("mud_word_"+word, fmt.Sprintf("MUD word %q is not supported in Glulx CLI mode", word))
		fb.CallF("rt_word_unsupported_mud", Discard())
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
					fb.CallFI("rt_call_bubble_word", Imm(int32(nid)), Discard())
					return
				}
				if did := c.wordReg.GlobalDispatch[pt.WordName]; did > 0 {
					fb.CallFI("rt_call_dispatch", Imm(int32(did)), Discard())
					return
				}
			} else if did := c.wordReg.ResolveTarget(curRoomName, curObjName, pt); did > 0 {
				fb.CallFI("rt_call_dispatch", Imm(int32(did)), Discard())
				return
			}
			c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found", word))
			c.asm.EmitPrintLit(fb, fmt.Sprintf("ERROR: Word '%s' not found.\n", word))
			return
		}
		wLower := strings.ToLower(ir.NormalizeNFC(word))
		if c.wordReg.HasScoped[wLower] {
			nid := c.wordReg.InternName(wLower)
			fb.CallFI("rt_call_bubble_word", Imm(int32(nid)), Discard())
			return
		}
		if did := c.wordReg.GlobalDispatch[wLower]; did > 0 {
			fb.CallFI("rt_call_dispatch", Imm(int32(did)), Discard())
			return
		}
		c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found in built-ins or ^ definitions", word))
		c.asm.EmitPrintLit(fb, fmt.Sprintf("ERROR: Word '%s' not found.\n", word))
	}
}

func (c *compiler) emitPushToken(fb *FuncBuilder, roomID, objNameID int, tok string, resolveNow bool) {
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
			fb.CallFI("rt_push_bubble_word_ref", Imm(int32(nid)), Discard())
			return
		}
		val := c.wordReg.ResolveRefValue(curRoomName, curObjName, tok)
		fb.CallFII("rt_push", Imm(tyWordRef), Imm(int32(val)), Discard())
		return
	}
	if ir.IsVariableRefToken(tok) || ir.IsTempVariableRefToken(tok) {
		c.emitPushVarRef(fb, roomID, objNameID, tok)
		if resolveNow {
			fb.CallF("rt_resolve_top", Discard())
		}
		return
	}
	lv := c.parseLiteral(tok)
	fb.CallFII("rt_push", ImmU32(lv.ty), ImmU32(lv.val), Discard())
}

func (c *compiler) emitPushVarRef(fb *FuncBuilder, roomID, objNameID int, tok string) {
	if strings.HasPrefix(tok, "&") {
		slot := c.internTempSlot(tok)
		fb.CallFII("rt_push", Imm(tyTempVarRef), Imm(int32(slot)), Discard())
		return
	}
	if tok == "$_ai_mode" || tok == "$$_ai_mode" {
		fb.CallFII("rt_push", Imm(tyStr), ImmU32(uint32(c.internStr("off"))), Discard())
		return
	}
	if tok == "$_player" || tok == "$$_player" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysPlayer<<16), Discard())
		return
	}
	if tok == "$_player_name" || tok == "$$_player_name" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysPlayerName<<16), Discard())
		return
	}
	if tok == "$_mud_user" || tok == "$$_mud_user" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysMudUser<<16), Discard())
		return
	}
	if tok == "$_mud" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysMud<<16), Discard())
		return
	}
	if tok == "$_go" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysGo<<16), Discard())
		return
	}
	if tok == "$_js" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysJS<<16), Discard())
		return
	}
	if tok == "$_c" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysC<<16), Discard())
		return
	}
	if tok == "$_z" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysZ<<16), Discard())
		return
	}
	if tok == "$_glulx" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysGlulx<<16), Discard())
		return
	}
	if tok == "$_php" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysZ<<16), Discard())
		return
	}
	if tok == "$_room" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysRoom<<16), Discard())
		return
	}
	if tok == "$_input" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysInput<<16), Discard())
		return
	}
	if tok == "$_object" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysObject<<16), Discard())
		return
	}
	if tok == "$_focus" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysFocus<<16), Discard())
		return
	}
	if tok == "$_name" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysName<<16), Discard())
		return
	}
	if tok == "$_room_name" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysRoomName<<16), Discard())
		return
	}
	if tok == "$_object_name" {
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(sysObjectName<<16), Discard())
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
		fb.CallFII("rt_push", Imm(tyStr), ImmU32(uint32(c.internStr(name))), Discard())
		return
	}
	if strings.HasSuffix(tok, "$_amount") || strings.HasSuffix(tok, "$_location") {
		var sysKind int
		var suffix string
		if strings.HasSuffix(tok, "$_amount") {
			sysKind = sysAmount
			suffix = "$_amount"
		} else {
			sysKind = sysLocation
			suffix = "$_location"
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
		fb.CallFII("rt_push", Imm(tySysVar), ImmU32(uint32((sysKind<<16)|stateID)), Discard())
		return
	}
	if strings.HasPrefix(tok, "$$") {
		slot := c.lookupPersistSlot(0, 0, tok[2:])
		fb.CallFII("rt_push", Imm(tyVarRef), Imm(int32(slot)), Discard())
		return
	}
	if strings.HasPrefix(tok, "@@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[2:], "$", 2)
		slot := c.lookupPersistSlot(0, c.internObjName(parts[0]), parts[1])
		fb.CallFII("rt_push", Imm(tyVarRef), Imm(int32(slot)), Discard())
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok, "$", 2)
		path, vname := parts[0], parts[1]
		var slot int
		if strings.Contains(path, "@") {
			sp := strings.SplitN(path, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(sp[0][1:])]
			slot = c.lookupPersistSlot(rid, c.internObjName(sp[1]), vname)
		} else {
			rid := c.roomIDMap[ir.NormalizeNFC(path[1:])]
			slot = c.lookupPersistSlot(rid, 0, vname)
		}
		fb.CallFII("rt_push", Imm(tyVarRef), Imm(int32(slot)), Discard())
		return
	}
	if strings.HasPrefix(tok, "@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[1:], "$", 2)
		refID := c.internObjVarRef(parts[0], parts[1])
		fb.CallFII("rt_push", Imm(tyObjVarRef), Imm(int32(refID)), Discard())
		return
	}
	if strings.HasPrefix(tok, "$") {
		vid := c.internVarName(tok[1:])
		fb.CallFII("rt_push", Imm(tyDynVarRef), Imm(int32(vid)), Discard())
		return
	}
	lv := c.parseLiteral(tok)
	fb.CallFII("rt_push", ImmU32(lv.ty), ImmU32(lv.val), Discard())
}

func (c *compiler) emitDataTables() {
	wordCanonU := make([]uint32, len(c.words))
	for i := 1; i < len(c.words); i++ {
		wordCanonU[i] = uint32(c.wordCanon[i])
	}

	// 1. Static UTF-32 string values & table
	strSyms := make([]string, len(c.staticStrs))
	strSyms[0] = "sstr_0"
	c.asm.AddROMWords("sstr_0", PackUTF32String(""))
	for i := 1; i < len(c.staticStrs); i++ {
		sym := fmt.Sprintf("sstr_%d", i)
		strSyms[i] = sym
		c.asm.AddROMWords(sym, PackUTF32String(c.staticStrs[i]))
	}
	c.asm.AddROMSymTable("static_str_ptr", strSyms)

	// 2. Dictionary word tables
	c.asm.AddROMWords("word_str_id", c.wordStrIDs)
	c.asm.AddROMWords("word_canon", wordCanonU)
	wordIgnoreU := make([]uint32, len(c.words))
	for i, w := range c.words {
		if c.proj.IgnoreSet[w] {
			wordIgnoreU[i] = 1
		}
	}
	c.asm.AddROMWords("word_ignore", wordIgnoreU)
	objCmdCanons := make(map[int]bool)
	for _, w := range c.proj.ObjectCommandWords {
		if wid := c.wordIDMap[w]; wid != 0 {
			cw := c.wordCanon[wid]
			if cw == 0 {
				cw = wid
			}
			objCmdCanons[cw] = true
		}
	}
	wordIsObjCmdU := make([]uint32, len(c.words))
	for i := range c.words {
		if i == 0 {
			continue
		}
		cw := c.wordCanon[i]
		if cw == 0 {
			cw = i
		}
		if objCmdCanons[cw] {
			wordIsObjCmdU[i] = 1
		}
	}
	c.asm.AddROMWords("word_is_obj_cmd", wordIsObjCmdU)

	var pPatW, pCanW, pPS, pPL, pCS, pCL []uint32
	for _, pa := range c.proj.PhraseAliases {
		pPS = append(pPS, uint32(len(pPatW)))
		pPL = append(pPL, uint32(len(pa.Pattern)))
		for _, w := range pa.Pattern {
			pPatW = append(pPatW, uint32(c.wordIDMap[w]))
		}
		pCS = append(pCS, uint32(len(pCanW)))
		pCL = append(pCL, uint32(len(pa.Canonical)))
		for _, w := range pa.Canonical {
			pCanW = append(pCanW, uint32(c.wordIDMap[w]))
		}
	}
	if len(pPatW) == 0 {
		pPatW = []uint32{0}
	}
	if len(pCanW) == 0 {
		pCanW = []uint32{0}
	}
	if len(pPS) == 0 {
		pPS = []uint32{0}
		pPL = []uint32{0}
		pCS = []uint32{0}
		pCL = []uint32{0}
	}
	c.asm.AddROMWords("phrase_pat_words", pPatW)
	c.asm.AddROMWords("phrase_canon_words", pCanW)
	c.asm.AddROMWords("phrase_pat_start", pPS)
	c.asm.AddROMWords("phrase_pat_len", pPL)
	c.asm.AddROMWords("phrase_canon_start", pCS)
	c.asm.AddROMWords("phrase_canon_len", pCL)

	var sCanW, sFirst, sLast, sCS, sCL []uint32
	for _, sa := range c.proj.SplitAliases {
		sFirst = append(sFirst, uint32(c.wordIDMap[sa.First]))
		sLast = append(sLast, uint32(c.wordIDMap[sa.Last]))
		sCS = append(sCS, uint32(len(sCanW)))
		sCL = append(sCL, uint32(len(sa.Canonical)))
		for _, w := range sa.Canonical {
			sCanW = append(sCanW, uint32(c.wordIDMap[w]))
		}
	}
	if len(sCanW) == 0 {
		sCanW = []uint32{0}
	}
	if len(sFirst) == 0 {
		sFirst = []uint32{0}
		sLast = []uint32{0}
		sCS = []uint32{0}
		sCL = []uint32{0}
	}
	c.asm.AddROMWords("split_canon_words", sCanW)
	c.asm.AddROMWords("split_first_wid", sFirst)
	c.asm.AddROMWords("split_last_wid", sLast)
	c.asm.AddROMWords("split_canon_start", sCS)
	c.asm.AddROMWords("split_canon_len", sCL)

	c.asm.AddROMWords("obj_name_str", c.objNameStrIDs)
	if len(c.varNameStrIDs) == 0 {
		c.asm.AddROMWords("var_name_str", []uint32{0})
	} else {
		c.asm.AddROMWords("var_name_str", c.varNameStrIDs)
	}

	// 3. Persistent variable scope specs & initializers
	np := len(c.persistSpecs)
	if np == 0 {
		c.asm.AddROMWords("var_scope_room", []uint32{0})
		c.asm.AddROMWords("var_scope_obj", []uint32{0})
		c.asm.AddROMWords("var_scope_name", []uint32{0})
		c.asm.AddROMWords("persist_init_ty", []uint32{0})
		c.asm.AddROMWords("persist_init_val", []uint32{0})
	} else {
		vr := make([]uint32, np)
		vo := make([]uint32, np)
		vn := make([]uint32, np)
		pt := make([]uint32, np)
		pv := make([]uint32, np)
		for i, ps := range c.persistSpecs {
			vr[i] = uint32(ps.roomID)
			vo[i] = uint32(ps.objNameID)
			vn[i] = uint32(ps.varNameID)
			if ps.hasInit {
				pt[i] = ps.init.ty
				pv[i] = ps.init.val
			}
		}
		c.asm.AddROMWords("var_scope_room", vr)
		c.asm.AddROMWords("var_scope_obj", vo)
		c.asm.AddROMWords("var_scope_name", vn)
		c.asm.AddROMWords("persist_init_ty", pt)
		c.asm.AddROMWords("persist_init_val", pv)
	}

	if len(c.objVarRefs) == 0 {
		c.asm.AddROMWords("obj_var_ref_obj", []uint32{0})
		c.asm.AddROMWords("obj_var_ref_name", []uint32{0})
	} else {
		ovro := make([]uint32, len(c.objVarRefs))
		ovrn := make([]uint32, len(c.objVarRefs))
		for i, r := range c.objVarRefs {
			ovro[i] = uint32(r.objNameID)
			ovrn[i] = uint32(r.varNameID)
		}
		c.asm.AddROMWords("obj_var_ref_obj", ovro)
		c.asm.AddROMWords("obj_var_ref_name", ovrn)
	}

	// 4. Object state display/scope tables
	nos := len(c.objStates)
	if nos == 0 {
		c.asm.AddROMWords("obj_state_room", []uint32{0})
		c.asm.AddROMWords("obj_state_name_id", []uint32{0})
		c.asm.AddROMWords("obj_state_display", []uint32{uint32(c.strEmpty)})
		c.asm.AddROMWords("obj_state_init_loc", []uint32{0})
		c.asm.AddROMWords("obj_state_sort_order", []uint32{0})
	} else {
		osr := make([]uint32, nos)
		osn := make([]uint32, nos)
		osd := make([]uint32, nos)
		osi := make([]uint32, nos)
		oss := make([]uint32, nos)
		for i, os := range c.objStates {
			osr[i] = uint32(os.roomID)
			osn[i] = uint32(c.internObjName(os.name))
			osd[i] = uint32(os.displayStr)
			osi[i] = uint32(int32(os.initLoc))
		}
		for i, s := range c.objStateSort {
			oss[i] = uint32(s)
		}
		c.asm.AddROMWords("obj_state_room", osr)
		c.asm.AddROMWords("obj_state_name_id", osn)
		c.asm.AddROMWords("obj_state_display", osd)
		c.asm.AddROMWords("obj_state_init_loc", osi)
		c.asm.AddROMWords("obj_state_sort_order", oss)
	}

	// 5. Command pattern items & command table
	npat := len(c.cmdPats)
	if npat == 0 {
		c.asm.AddROMWords("cmd_pat_kind", []uint32{0})
		c.asm.AddROMWords("cmd_pat_val", []uint32{0})
	} else {
		pk := make([]uint32, npat)
		pv := make([]uint32, npat)
		for i, p := range c.cmdPats {
			pk[i] = uint32(p.kind)
			pv[i] = uint32(p.val)
		}
		c.asm.AddROMWords("cmd_pat_kind", pk)
		c.asm.AddROMWords("cmd_pat_val", pv)
	}

	ncmd := len(c.cmds)
	if ncmd == 0 {
		c.asm.AddROMWords("cmd_pat_start", []uint32{0})
		c.asm.AddROMWords("cmd_pat_len", []uint32{0})
		c.asm.AddROMSymTable("cmd_guard_fn", []string{""})
		c.asm.AddROMSymTable("cmd_body_fn", []string{""})
		c.asm.AddROMWords("cmd_rank", []uint32{0})
	} else {
		cps := make([]uint32, ncmd)
		cpl := make([]uint32, ncmd)
		cg := make([]string, ncmd)
		cb := make([]string, ncmd)
		cr := make([]uint32, ncmd)
		for i, cmd := range c.cmds {
			cps[i] = uint32(cmd.patStart)
			cpl[i] = uint32(cmd.patLen)
			cg[i] = cmd.guardFn
			cb[i] = cmd.bodyFn
			cr[i] = uint32(cmd.rank)
		}
		c.asm.AddROMWords("cmd_pat_start", cps)
		c.asm.AddROMWords("cmd_pat_len", cpl)
		c.asm.AddROMSymTable("cmd_guard_fn", cg)
		c.asm.AddROMSymTable("cmd_body_fn", cb)
		c.asm.AddROMWords("cmd_rank", cr)
	}

	// 6. Object words & Object table
	if len(c.objWords) == 0 {
		c.asm.AddROMWords("obj_word_list", []uint32{0})
	} else {
		ow := make([]uint32, len(c.objWords))
		for i, w := range c.objWords {
			ow[i] = uint32(w)
		}
		c.asm.AddROMWords("obj_word_list", ow)
	}

	nobj := len(c.objs)
	if nobj == 0 {
		c.asm.AddROMWords("obj_name_id", []uint32{0})
		c.asm.AddROMWords("obj_name_word_id", []uint32{0})
		c.asm.AddROMWords("obj_state_id", []uint32{0})
		c.asm.AddROMWords("obj_cmd_start", []uint32{0})
		c.asm.AddROMWords("obj_cmd_count", []uint32{0})
		c.asm.AddROMWords("obj_parent_id", []uint32{uint32(0xFFFFFFFF)})
		c.asm.AddROMSymTable("obj_guard_fn", []string{""})
		c.asm.AddROMSymTable("obj_desc_fn", []string{""})
		c.asm.AddROMWords("obj_mand_start", []uint32{0})
		c.asm.AddROMWords("obj_mand_count", []uint32{0})
		c.asm.AddROMWords("obj_opt_start", []uint32{0})
		c.asm.AddROMWords("obj_opt_count", []uint32{0})
		c.asm.AddROMWords("obj_room_id", []uint32{0})
		c.asm.AddROMWords("obj_is_global", []uint32{0})
	} else {
		onid := make([]uint32, nobj)
		onwid := make([]uint32, nobj)
		osid := make([]uint32, nobj)
		ocs := make([]uint32, nobj)
		occ := make([]uint32, nobj)
		opar := make([]uint32, nobj)
		og := make([]string, nobj)
		od := make([]string, nobj)
		oms := make([]uint32, nobj)
		omc := make([]uint32, nobj)
		oos := make([]uint32, nobj)
		ooc := make([]uint32, nobj)
		oroom := make([]uint32, nobj)
		oglob := make([]uint32, nobj)
		for i, o := range c.objs {
			onid[i] = uint32(o.nameID)
			onwid[i] = uint32(o.nameWordID)
			osid[i] = uint32(o.stateID)
			ocs[i] = uint32(o.cmdStart)
			occ[i] = uint32(o.cmdCount)
			opar[i] = uint32(int32(o.parentObjID))
			og[i] = o.guardFn
			od[i] = o.descFn
			oms[i] = uint32(o.mandStart)
			omc[i] = uint32(o.mandCount)
			oos[i] = uint32(o.optStart)
			ooc[i] = uint32(o.optCount)
			oroom[i] = uint32(o.roomID)
			oglob[i] = uint32(o.isGlobal)
		}
		c.asm.AddROMWords("obj_name_id", onid)
		c.asm.AddROMWords("obj_name_word_id", onwid)
		c.asm.AddROMWords("obj_state_id", osid)
		c.asm.AddROMWords("obj_cmd_start", ocs)
		c.asm.AddROMWords("obj_cmd_count", occ)
		c.asm.AddROMWords("obj_parent_id", opar)
		c.asm.AddROMSymTable("obj_guard_fn", og)
		c.asm.AddROMSymTable("obj_desc_fn", od)
		c.asm.AddROMWords("obj_mand_start", oms)
		c.asm.AddROMWords("obj_mand_count", omc)
		c.asm.AddROMWords("obj_opt_start", oos)
		c.asm.AddROMWords("obj_opt_count", ooc)
		c.asm.AddROMWords("obj_room_id", oroom)
		c.asm.AddROMWords("obj_is_global", oglob)
	}

	// 7. Room objects & Room table (1..N)
	if len(c.roomObjs) == 0 {
		c.asm.AddROMWords("room_obj_list", []uint32{0})
	} else {
		ro := make([]uint32, len(c.roomObjs))
		for i, v := range c.roomObjs {
			ro[i] = uint32(v)
		}
		c.asm.AddROMWords("room_obj_list", ro)
	}

	nr := len(c.rooms)
	rns := make([]uint32, nr)
	rrs := make([]uint32, nr)
	rlbl := make([]uint32, nr)
	rcs := make([]uint32, nr)
	rcc := make([]uint32, nr)
	ros := make([]uint32, nr)
	roc := make([]uint32, nr)
	refn := make([]string, nr)
	rdfn := make([]string, nr)
	roenfn := make([]string, nr)
	roexfn := make([]string, nr)
	rstfn := make([]string, nr)
	for i := 1; i < nr; i++ {
		rm := c.rooms[i]
		rns[i] = uint32(rm.nameStrID)
		rrs[i] = uint32(rm.refStrID)
		rlbl[i] = uint32(rm.labelStrID)
		rcs[i] = uint32(rm.cmdStart)
		rcc[i] = uint32(rm.cmdCount)
		ros[i] = uint32(rm.objStart)
		roc[i] = uint32(rm.objCount)
		refn[i] = rm.enterFn
		rdfn[i] = rm.descFn
		roenfn[i] = rm.onEnterFn
		roexfn[i] = rm.onExitFn
		rstfn[i] = rm.seedTempFn
	}
	c.asm.AddROMWords("room_name_str", rns)
	c.asm.AddROMWords("room_ref_str", rrs)
	c.asm.AddROMWords("room_label_str", rlbl)
	c.asm.AddROMWords("room_cmd_start", rcs)
	c.asm.AddROMWords("room_cmd_count", rcc)
	c.asm.AddROMWords("room_obj_start", ros)
	c.asm.AddROMWords("room_obj_count", roc)
	c.asm.AddROMSymTable("room_enter_fn", refn)
	c.asm.AddROMSymTable("room_desc_fn", rdfn)
	c.asm.AddROMSymTable("room_on_enter_fn", roenfn)
	c.asm.AddROMSymTable("room_on_exit_fn", roexfn)
	c.asm.AddROMSymTable("room_seed_temp_fn", rstfn)

	// 7.5 Word dispatch tables (1-based: index 0 is sentinel)
	nd := len(c.wordReg.Dispatches)
	wdFn := make([]string, nd+1)
	wdScope := make([]uint32, nd+1)
	wdRoom := make([]uint32, nd+1)
	wdObj := make([]uint32, nd+1)
	wdName := make([]uint32, nd+1)
	wdSwitch := make([]uint32, nd+1)
	wdPStart := make([]uint32, nd+1)
	wdPCount := make([]uint32, nd+1)
	wdVariadic := make([]uint32, nd+1)
	var wpSlot []uint32
	var wpType []uint32
	for i, d := range c.wordReg.Dispatches {
		wdFn[i+1] = c.wordBodyFns[d.BodyID-1]
		wdScope[i+1] = uint32(d.ScopeKind)
		if d.RoomName != "" {
			wdRoom[i+1] = uint32(c.roomIDMap[d.RoomName])
		}
		if d.ObjName != "" {
			wdObj[i+1] = uint32(c.internObjName(d.ObjName))
		}
		wdName[i+1] = uint32(d.NameID)
		if d.SwitchCtx {
			wdSwitch[i+1] = 1
		}
		wb := c.wordReg.Bodies[d.BodyID-1]
		wdPStart[i+1] = uint32(len(wpSlot))
		wdPCount[i+1] = uint32(len(wb.Params))
		if wb.Variadic {
			wdVariadic[i+1] = 1
		}
		for _, p := range wb.Params {
			wpSlot = append(wpSlot, uint32(c.internTempSlot(p.VarName)))
			wpType = append(wpType, uint32(p.Type))
		}
	}
	if len(wpSlot) == 0 {
		wpSlot = []uint32{0}
		wpType = []uint32{0}
	}
	c.asm.AddROMSymTable("wd_fn", wdFn)
	c.asm.AddROMWords("wd_scope", wdScope)
	c.asm.AddROMWords("wd_room", wdRoom)
	c.asm.AddROMWords("wd_obj", wdObj)
	c.asm.AddROMWords("wd_name", wdName)
	c.asm.AddROMWords("wd_switch", wdSwitch)
	c.asm.AddROMWords("wd_pstart", wdPStart)
	c.asm.AddROMWords("wd_pcount", wdPCount)
	c.asm.AddROMWords("wd_variadic", wdVariadic)
	c.asm.AddROMWords("wp_slot", wpSlot)
	c.asm.AddROMWords("wp_type", wpType)

	// 8. Choice options
	if len(c.choices) == 0 {
		c.asm.AddROMWords("choice_hdr_str", []uint32{0})
		c.asm.AddROMWords("choice_key_str", []uint32{0})
		c.asm.AddROMWords("choice_val_str", []uint32{0})
		c.asm.AddROMWords("choice_full_str", []uint32{0})
		c.asm.AddROMWords("choice_desc_str", []uint32{0})
		c.asm.AddROMSymTable("choice_cond_fn", []string{""})
		c.asm.AddROMSymTable("choice_body_fn", []string{""})
	} else {
		ch := make([]uint32, len(c.choices))
		ck := make([]uint32, len(c.choices))
		cv := make([]uint32, len(c.choices))
		cfu := make([]uint32, len(c.choices))
		cd := make([]uint32, len(c.choices))
		cc := make([]string, len(c.choices))
		cf := make([]string, len(c.choices))
		for i, o := range c.choices {
			ch[i] = uint32(o.hdrStrID)
			ck[i] = uint32(o.keyStrID)
			cv[i] = uint32(o.valStrID)
			cfu[i] = uint32(o.fullStrID)
			cd[i] = uint32(o.descStrID)
			cc[i] = o.condFn
			cf[i] = o.bodyFn
		}
		c.asm.AddROMWords("choice_hdr_str", ch)
		c.asm.AddROMWords("choice_key_str", ck)
		c.asm.AddROMWords("choice_val_str", cv)
		c.asm.AddROMWords("choice_full_str", cfu)
		c.asm.AddROMWords("choice_desc_str", cd)
		c.asm.AddROMSymTable("choice_cond_fn", cc)
		c.asm.AddROMSymTable("choice_body_fn", cf)
	}

	// 9. Mutable BSS state (zeroed on load and @restart, snapshot by @save)
	scalars := []string{
		"g_sp", "g_stack_base", "g_param_sp", "g_cur_room", "g_cur_player", "g_ctx_room", "g_ctx_obj", "g_focus_obj", "g_flow_sig",
		"g_loop_depth", "g_loop_pool_top", "g_frame_depth",
		"g_need_space", "g_has_choice", "g_choice_start", "g_choice_count",
		"g_quit", "g_main_win", "g_status_win", "g_inp_count", "g_inp_raw_str",
		"g_ret_ty", "g_ret_val", "g_dyn_str_next",
		"g_best_score", "g_best_cmd", "g_best_obj", "g_tmp_cmp",
		"g_ambig_count", "g_last_exact", "g_last_inorder", "g_last_obj_exact",
		"g_mp_prev", "g_mp_ord", "g_mp_cnt",
		"g_bare_count", "g_best_bare_score", "g_valid_count",
		"g_best_rm_score", "g_best_rm_cmd", "g_look_depth", "g_output_seq",
	}
	for _, s := range scalars {
		c.asm.AddBSSWords(s, 1)
	}
	c.asm.AddBSSWords("g_frame_bases", frameCap)
	c.asm.AddBSSWords("g_ambig_sids", 32)
	c.asm.AddBSSWords("g_bare_oids", 32)
	c.asm.AddBSSWords("g_bare_sids", 32)
	c.asm.AddBSSWords("g_valid_oids", 32)
	c.asm.AddBSSWords("g_valid_sids", 32)
	c.asm.AddBSSWords("g_look_room", 16)
	c.asm.AddBSSWords("g_look_done", 16)

	c.asm.AddBSSWords("if_stack_ty", stackCap)
	c.asm.AddBSSWords("if_stack_val", stackCap)
	c.asm.AddBSSWords("param_save_ty", 256)
	c.asm.AddBSSWords("param_save_val", 256)
	c.asm.AddBSSWords("persist_ty", maxInt(1, len(c.persistSpecs)))
	c.asm.AddBSSWords("persist_val", maxInt(1, len(c.persistSpecs)))
	c.asm.AddBSSWords("temp_ty", maxInt(1, len(c.tempList)))
	c.asm.AddBSSWords("temp_val", maxInt(1, len(c.tempList)))
	c.asm.AddBSSWords("cmd_var_set", maxInt(1, len(c.varNames)))
	c.asm.AddBSSWords("cmd_var_ty", maxInt(1, len(c.varNames)))
	c.asm.AddBSSWords("cmd_var_val", maxInt(1, len(c.varNames)))

	c.asm.AddBSSWords("obj_amount", maxInt(1, len(c.objStates)))
	c.asm.AddBSSWords("obj_loc", maxInt(1, len(c.objStates)))

	c.asm.AddBSSWords("loop_var_name", loopDepthCap)
	c.asm.AddBSSWords("loop_val_base", loopDepthCap)
	c.asm.AddBSSWords("loop_val_count", loopDepthCap)
	c.asm.AddBSSWords("loop_val_idx", loopDepthCap)
	c.asm.AddBSSWords("loop_pool_ty", loopPoolCap)
	c.asm.AddBSSWords("loop_pool_val", loopPoolCap)

	c.asm.AddBSSWords("g_tok_word_id", inpWordsCap)
	c.asm.AddBSSWords("g_tok_str_id", inpWordsCap)
	c.asm.AddBSSWords("g_tok_used", inpWordsCap)
	c.asm.AddBSSWords("g_tok_used_tmp", inpWordsCap)
	c.asm.AddBSSWords("g_tok_used_pool", inpWordsCap)
	c.asm.AddBSSWords("g_choice_vis", 64)
	c.asm.AddBSSWords("g_choice_autonum", 64)
	c.asm.AddBSSWords("g_tok_num_ok", inpWordsCap)
	c.asm.AddBSSWords("g_tok_num_ty", inpWordsCap)
	c.asm.AddBSSWords("g_tok_num_val", inpWordsCap)
	c.asm.AddBSSWords("g_tok_start", inpWordsCap)
	c.asm.AddBSSWords("g_tok_len", inpWordsCap)
	c.asm.AddBSSWords("g_tok_quoted", inpWordsCap)
	c.asm.AddBSSWords("g_out_word_id", inpWordsCap)
	c.asm.AddBSSWords("g_out_str_id", inpWordsCap)
	c.asm.AddBSSWords("g_out_num_ok", inpWordsCap)
	c.asm.AddBSSWords("g_out_num_ty", inpWordsCap)
	c.asm.AddBSSWords("g_out_num_val", inpWordsCap)
	c.asm.AddBSSWords("g_out_quoted", inpWordsCap)
	c.asm.AddBSSWords("g_line_buf", lineBufCap)
	c.asm.AddBSSWords("g_glk_event", 4)
	c.asm.AddBSSWords("g_dyn_str_pool", dynStrSlots*dynStrStride)
	c.asm.AddBSSWords("g_style_state", 6)
	c.asm.AddBSSWords("g_style_depth", 6)
	c.asm.AddBSSWords("g_style_stack", 6*16)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func sanitizeGlulxSym(s string) string {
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
