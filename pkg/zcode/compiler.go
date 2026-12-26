package zcode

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

// CompileOptions configures compiling a .if game directory to Z-machine bytecode.
type CompileOptions struct {
	GameDir    string
	OutputPath string
	Version    int       // 0 = auto (prefer v5, fallback to v8 if >256KB), 5 = .z5, 8 = .z8
	WarnWriter io.Writer // optional; defaults to io.Discard
	Tags       *bool     // override $ _tags (default true)
}

// CompileResult describes the compiled story artifact.
type CompileResult struct {
	Version    int
	StoryBytes []byte
	Warnings   []string
	OutputPath string
	StaticEnd  int
	HighBase   int
	NumRooms   int
	NumObjects int
	NumDict    int
}

const (
	tyUnset      = 0
	tyInt        = 1
	tyBool       = 2
	tyStr        = 3
	tyDynStr     = 4
	tyRoom       = 5
	tyObj        = 6
	tyVarRef     = 7
	tyTempVarRef = 8
	tyDynVarRef  = 9
	tySysVar     = 10
	tyError      = 11
	tyObjVarRef  = 12
	tyWordRef    = 13
)

type objVarRefSpec struct {
	objNameID uint16
	varNameID uint16
}

const (
	sysFalseFlag  = 0
	sysRoom       = 1
	sysAmount     = 2
	sysLocation   = 3
	sysInput      = 4
	sysObject     = 5
	sysFocus      = 6
	sysName       = 7
	sysRoomName   = 8
	sysObjectName = 9
	sysZ          = 10
	sysPlayer     = 11
	sysPlayerName = 12
	sysMudUser    = 13
)

const (
	dynStrSlots  = 48
	dynStrStride = 80
	stackCap     = 128
	loopMaxDepth = 16
	loopPoolCap  = 128
	frameCap     = 64
	lookMaxDepth = 16
)

// Global variable indices (G0..G239)
const (
	gSP             = 0
	gTmpType        = 1
	gTmpVal         = 2
	gTmpType2       = 3
	gTmpVal2        = 4
	gCurRoom        = 5
	gCtxRoom        = 6
	gCtxObj         = 7
	gQuit           = 8
	gInpCount       = 9
	gDynStrNext     = 10
	gLoopDepth      = 11
	gLoopPoolTop    = 12
	gScratch1       = 14
	gScratch2       = 15
	gScratch3       = 16
	gScratch4       = 17
	gBestScore      = 18
	gBestCmdIdx     = 19
	gBestObjID      = 20
	gBestIsGlobal   = 21
	gPromptStrID    = 22
	gUnknownMsgID   = 23
	gEmptyMsgID     = 24
	gInvEmptyMsgID  = 25
	gInvHdrMsgID    = 26
	gHasEmptyMsgCfg = 27
	gHasUnknownCfg  = 28
	gRoomWordID     = 29
	gRoomCanonID    = 30
	gStartRoomID    = 31
	gFlowSig        = 32
	gLastInputSlot  = 33
	gFocusObj       = 34
	gContEmptyMsgID = 35
	gAmbigCount     = 36
	gLastExact      = 37
	gLastInOrder    = 38
	gLastObjExact   = 39
	gMpPrev         = 40
	gMpOrd          = 41
	gMpCnt          = 42
	gBareCount      = 43
	gBestBareScore  = 44
	gValidCount     = 45
	gBestRmScore    = 46
	gBestRmCmd      = 47
	gStackBase      = 48
	gParamSP        = 49
	gFrameDepth     = 50
	gLookDepth      = 51
	gOutputSeq      = 52
	gCurPlayer      = 53
)

type varScopeSpec struct {
	roomID    uint16
	objNameID uint16
	varNameID uint16
}

type objStateSpec struct {
	roomID    uint16
	objNameID uint16
	nameStrID uint16
	dispStrID uint16
	initLoc   int16
}

type patItem struct {
	kind uint8 // 0=wordID, 1=<word$varNameID>, 2=<number$varNameID>, 3=<object$varNameID>, 4=<text$varNameID>
	val  uint16
}

type compiledCmd struct {
	patStart  int
	patLen    int
	guardSym  string
	bodySym   string
	roomID    uint16
	objNameID uint16
}

type compiledObj struct {
	nameID      uint16
	nameWordID  uint16
	stateID     uint16
	roomID      uint16
	descSym     string
	guardSym    string
	parentObjID int16 // -1 if none
	mandStart   int
	mandCount   int
	optStart    int
	optCount    int
	cmdStart    int
	cmdCount    int
}

type compiledRoom struct {
	id          uint16
	name        string
	enterSym    string
	exitSym     string
	descSym     string
	seedTempSym string
	nameStrID   uint16
	objStart    int
	objCount    int
	cmdStart    int
	cmdCount    int
}

type choiceOptionMeta struct {
	headerStrID uint16
	keyStrID    uint16
	fullStrID   uint16
	descStrID   uint16
	valStrID    uint16
	condSym     string
	bodySym     string
}

type choiceMeta struct {
	promptStrID uint16
	options     []choiceOptionMeta
	sym         string
}

type compiler struct {
	proj     *ir.GameProject
	version  int
	zscii    *ZSCIITable
	asm      *StoryAssembler
	warnings []string
	warnSeen map[string]bool
	tags     bool

	// String pool
	strMap       map[string]uint16
	strings      []string
	strIsValue   []bool // if true, emit raw ZSCII bytes in static RAM for equality/lookup
	strNeedPAddr []bool

	// Identifiers
	varNameMap    map[string]uint16
	varNames      []string
	varNameStrIDs []uint16

	objNameMap map[string]uint16
	objNames   []string // 1-indexed (index 0 unused = "")

	// Persistent variables (roomID, objNameID, varNameID) -> slotID
	persistMap   map[varScopeSpec]uint16
	persistSpecs []varScopeSpec
	persistInit  []typedVal

	objVarRefMap map[string]uint16
	objVarRefs   []objVarRefSpec

	// Temp variables (&name) -> slotID
	tempMap  map[string]uint16
	tempList []string

	// Object state slots
	objStateMap   map[objStateKey]uint16
	objStates     []objStateSpec
	objStateSort  []int
	playerStateID uint16
	globalObjMap  map[string]int // lowercase obj name -> global compiledObj index

	varOpenID    uint16
	varSysOpenID uint16

	// Vocabulary & aliases
	surfaceWordMap map[string]uint16 // lowercase word -> 1-based wordID
	surfaceWords   []string          // 1-based (index 0 = "")
	wordCanon      []uint16          // surfaceWordID -> canonical surfaceWordID

	// Rooms, objects, commands, patterns, choices
	roomIDMap      map[string]uint16
	rooms          []compiledRoom
	compiledObjs   []compiledObj
	roomObjIndices []uint16
	compiledCmds   []compiledCmd
	cmdPatterns    []patItem
	wordIDList     []uint16
	globalCmdStart int
	globalCmdCount int
	customWordSyms map[string]string
	wordReg        *ir.WordRegistry
	wordBodySyms   []string
	callbackSyms   map[string]string
	msgFns         map[string]string
	choices        []choiceMeta
	routines       []*RoutineBuilder
	routineCounter int
	guardCounter   int
	cmdBodyCounter int
	choiceCounter  int
	loopStack      []*zLoopCtx
	tempSlotCmd    uint16
	tempSlotObj    uint16
	tempSlotObjs   uint16
	hasEmptyCfg    bool

	// Dynamic RAM addresses
	addrValType      int
	addrValData      int
	addrPersistType  int
	addrPersistData  int
	addrTempType     int
	addrTempData     int
	addrCmdVarType   int
	addrCmdVarData   int
	addrLoopVarName  int
	addrLoopValBase  int
	addrLoopValCount int
	addrLoopValIdx   int
	addrLoopPoolType int
	addrLoopPoolData int
	addrObjAmount    int
	addrObjLoc       int
	addrReadTextBuf  int
	addrReadParseBuf int
	addrInpWordID    int
	addrInpTokPos    int
	addrInpTokLen    int
	addrInpUsed      int
	addrInpUsedTmp   int
	addrInpUsedPool  int
	addrChoiceAuto   int
	addrInpNumValid  int
	addrInpNumVal    int
	addrDynStrPool   int
	addrStyleState   int
	addrStyleDepth   int
	addrStyleStacks  int

	// Static RAM offsets
	offStrPAddr      int
	offStrBytes      int
	offBucketAddrs   int
	offWordCanon     int
	offVarScopeTable int
	offVarNameStr    int
	offObjStateName  int
	offObjStateRoom  int
	offRoomTable     int
	offRoomLabelStr  int
	offRoomObjList   int
	offObjTable      int
	offObjRoomID     int
	offObjVarRefObj  int
	offObjVarRefName int
	offWordIDList    int
	offCmdTable      int
	offCmdPatTable   int
	offChoiceTables  []int
}

type objStateKey struct {
	roomID    uint16
	objNameID uint16
}

type typedVal struct {
	ty  uint8
	val uint16
}

type zLoopCtx struct {
	isIter   bool
	contLbl  string
	breakLbl string
}

// Compile compiles a .if project directory into a Z-machine v5 or v8 story file.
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

	version := opts.Version
	if version == 0 {
		ext := strings.ToLower(filepath.Ext(opts.OutputPath))
		if ext == ".z8" {
			version = 8
		} else {
			res, err := compileWithVersion(proj, 5, tags)
			if err != nil && strings.Contains(err.Error(), "exceeds Z-machine v5 maximum") {
				res, err = compileWithVersion(proj, 8, tags)
				if err != nil {
					return nil, err
				}
				return finalizeCompileResult(res, opts)
			}
			if err != nil {
				return nil, err
			}
			return finalizeCompileResult(res, opts)
		}
	}

	res, err := compileWithVersion(proj, version, tags)
	if err != nil {
		return nil, err
	}
	return finalizeCompileResult(res, opts)
}

func finalizeCompileResult(res *CompileResult, opts CompileOptions) (*CompileResult, error) {
	warnOut := opts.WarnWriter
	if warnOut != nil {
		for _, w := range res.Warnings {
			fmt.Fprintf(warnOut, "warning: %s\n", w)
		}
	}
	if opts.OutputPath != "" {
		outPath := opts.OutputPath
		if opts.Version == 0 && strings.ToLower(filepath.Ext(outPath)) == ".z5" && res.Version == 8 {
			outPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".z8"
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil && filepath.Dir(outPath) != "." {
			return nil, err
		}
		if err := os.WriteFile(outPath, res.StoryBytes, 0644); err != nil {
			return nil, err
		}
		res.OutputPath = outPath
	}
	return res, nil
}

func compileWithVersion(proj *ir.GameProject, version int, tags bool) (*CompileResult, error) {
	zscii := NewZSCIITable()
	registerProjectRunes(proj, zscii)

	sa, err := NewStoryAssembler(version, zscii)
	if err != nil {
		return nil, err
	}

	c := &compiler{
		proj:           proj,
		tags:           tags,
		version:        version,
		zscii:          zscii,
		asm:            sa,
		warnSeen:       make(map[string]bool),
		strMap:         make(map[string]uint16),
		varNameMap:     make(map[string]uint16),
		objNameMap:     make(map[string]uint16),
		objNames:       []string{""}, // 0 = none
		persistMap:     make(map[varScopeSpec]uint16),
		objVarRefMap:   make(map[string]uint16),
		tempMap:        make(map[string]uint16),
		objStateMap:    make(map[objStateKey]uint16),
		globalObjMap:   make(map[string]int),
		surfaceWordMap: make(map[string]uint16),
		surfaceWords:   []string{""}, // 0 = none
		roomIDMap:      make(map[string]uint16),
		customWordSyms: make(map[string]string),
		wordReg:        ir.BuildWordRegistry(proj),
		callbackSyms:   make(map[string]string),
		msgFns:         make(map[string]string),
	}

	for _, w := range ir.ValidateForTarget(proj, ir.CapsZCode) {
		msg := strings.TrimRight(strings.TrimPrefix(ir.FormatWarnings(proj, []ir.TargetWarning{w}), "[warning] "), "\n")
		c.warnOnce(w.Key, msg)
	}

	// Reserve string 0 = ""
	c.internValueString("")

	// 1. Collect all rooms, objects, vocabulary, variables, strings
	c.collectAll()

	// 2. Compile game routines (rooms, objects, commands, words, callbacks, choices)
	if err := c.compileGameRoutines(); err != nil {
		return nil, err
	}

	// 3. Emit Z-machine runtime library routines
	c.emitRuntimeRoutines()

	// 4. Allocate Dynamic RAM arrays & Static Metadata tables
	c.emitDynamicAndStaticTables()

	// 5. Register all routines and high strings with StoryAssembler
	for _, rb := range c.routines {
		sa.AddRoutine(rb)
	}
	for id, text := range c.strings {
		if c.strNeedPAddr[id] {
			sa.AddHighString(fmt.Sprintf("str_%d", id), text)
		}
	}

	storyBytes, err := sa.Build("rt_main")
	if err != nil {
		return nil, err
	}

	c.warnings = append(c.warnings, zscii.Warnings...)
	return &CompileResult{
		Version:    version,
		StoryBytes: storyBytes,
		Warnings:   c.warnings,
		StaticEnd:  sa.staticBase + len(sa.staticBuf),
		HighBase:   sa.highBase,
		NumRooms:   len(c.rooms),
		NumObjects: len(c.compiledObjs),
		NumDict:    len(sa.dictEntries),
	}, nil
}

func (c *compiler) warnOnce(key, msg string) {
	if c.warnSeen[key] {
		return
	}
	c.warnSeen[key] = true
	c.warnings = append(c.warnings, msg)
}

func registerProjectRunes(proj *ir.GameProject, z *ZSCIITable) {
	for k, v := range proj.Config {
		z.RegisterString(k)
		z.RegisterString(v)
	}
	for _, v := range proj.GlobalVars {
		z.RegisterString(v)
	}
	for _, grp := range proj.AliasGroups {
		for _, w := range grp {
			z.RegisterString(w)
		}
	}
	for _, w := range proj.IgnoreWords {
		z.RegisterString(w)
	}
	for _, pa := range proj.PhraseAliases {
		for _, w := range pa.Pattern {
			z.RegisterString(w)
		}
		for _, w := range pa.Canonical {
			z.RegisterString(w)
		}
	}
	for _, sa := range proj.SplitAliases {
		z.RegisterString(sa.First)
		z.RegisterString(sa.Last)
		for _, w := range sa.Canonical {
			z.RegisterString(w)
		}
	}
	var walkNodes func(nodes []ir.Node)
	walkNodes = func(nodes []ir.Node) {
		for _, n := range nodes {
			switch x := n.(type) {
			case ir.TextNode:
				for _, p := range x.Parts {
					z.RegisterString(p.Value)
				}
			case ir.ScriptNode:
				for _, t := range x.Tokens {
					z.RegisterString(t)
				}
			case ir.IfChainNode:
				for _, b := range x.Branches {
					for _, t := range b.CondTokens {
						z.RegisterString(t)
					}
					walkNodes(b.Body)
				}
			case ir.WhileNode:
				for _, t := range x.CondTokens {
					z.RegisterString(t)
				}
				walkNodes(x.Body)
			case ir.IterLoopNode:
				for _, t := range x.ExprTokens {
					z.RegisterString(t)
				}
				walkNodes(x.Body)
			case ir.ChoiceNode:
				z.RegisterString(x.Prompt)
				for _, opt := range x.Options {
					z.RegisterString(opt.Header)
					z.RegisterString(opt.Key)
					z.RegisterString(opt.Description)
					walkNodes(opt.Body)
				}
			case ir.InputNode:
				if x.Prompt != nil {
					walkNodes([]ir.Node{*x.Prompt})
				}
			case ir.VarDefNode:
				z.RegisterString(x.Value)
			case ir.TempVarDefNode:
				z.RegisterString(x.Value)
			}
		}
	}
	for _, rn := range proj.RoomOrder {
		r := proj.Rooms[rn]
		z.RegisterString(r.Name)
		walkNodes(r.Body)
		walkNodes(r.OnEnter)
		walkNodes(r.OnExit)
		for _, wn := range r.WordOrder {
			walkNodes(r.Words[wn])
		}
		for _, cmd := range r.Commands {
			walkNodes(cmd.Body)
		}
		for _, obj := range r.Objects {
			for _, w := range obj.Names {
				z.RegisterString(w)
			}
			for _, w := range obj.OptionalNames {
				z.RegisterString(w)
			}
			walkNodes(obj.Body)
			for _, wn := range obj.WordOrder {
				walkNodes(obj.Words[wn])
			}
			for _, cmd := range obj.Commands {
				walkNodes(cmd.Body)
			}
		}
	}
	for _, on := range proj.GlobalObjOrder {
		obj := proj.GlobalObjects[on]
		for _, w := range obj.Names {
			z.RegisterString(w)
		}
		for _, w := range obj.OptionalNames {
			z.RegisterString(w)
		}
		walkNodes(obj.Body)
		for _, wn := range obj.WordOrder {
			walkNodes(obj.Words[wn])
		}
		for _, cmd := range obj.Commands {
			walkNodes(cmd.Body)
		}
	}
	for _, cmd := range proj.GlobalCommands {
		walkNodes(cmd.Body)
	}
	for _, wn := range proj.CustomWordOrder {
		walkNodes(proj.CustomWords[wn])
	}
	for _, cb := range proj.Callbacks {
		walkNodes(cb)
	}
	for _, w := range proj.ObjectCommandWords {
		z.RegisterString(w)
	}
	for _, mh := range proj.MessageHandlers {
		walkNodes(mh)
	}
}

func (c *compiler) internString(s string, needBytes, needPAddr bool) uint16 {
	s = ir.NormalizeNFC(s)
	if id, ok := c.strMap[s]; ok {
		if needBytes {
			c.strIsValue[id] = true
		}
		if needPAddr {
			c.strNeedPAddr[id] = true
		}
		return id
	}
	id := uint16(len(c.strings))
	c.strMap[s] = id
	c.strings = append(c.strings, s)
	c.strIsValue = append(c.strIsValue, needBytes)
	c.strNeedPAddr = append(c.strNeedPAddr, needPAddr)
	return id
}

func (c *compiler) internValueString(s string) uint16 {
	return c.internString(s, true, true)
}

func (c *compiler) internVarName(name string) uint16 {
	name = ir.NormalizeNFC(name)
	if id, ok := c.varNameMap[name]; ok {
		return id
	}
	id := uint16(len(c.varNames))
	c.varNameMap[name] = id
	c.varNames = append(c.varNames, name)
	c.varNameStrIDs = append(c.varNameStrIDs, c.internValueString(name))
	return id
}

func (c *compiler) internObjName(name string) uint16 {
	if canon, ok := c.proj.ObjectAliases[strings.ToLower(ir.NormalizeNFC(strings.TrimPrefix(name, "@")))]; ok {
		name = canon
	}
	clean := strings.ToLower(ir.NormalizeNFC(strings.TrimPrefix(name, "@")))
	if clean == "" {
		return 0
	}
	if id, ok := c.objNameMap[clean]; ok {
		return id
	}
	id := uint16(len(c.objNames))
	c.objNameMap[clean] = id
	c.objNames = append(c.objNames, clean)
	return id
}

func (c *compiler) internPersistSlot(roomID, objNameID uint16, varName string) uint16 {
	vnID := c.internVarName(varName)
	spec := varScopeSpec{roomID: roomID, objNameID: objNameID, varNameID: vnID}
	if id, ok := c.persistMap[spec]; ok {
		return id
	}
	id := uint16(len(c.persistSpecs))
	c.persistMap[spec] = id
	c.persistSpecs = append(c.persistSpecs, spec)
	c.persistInit = append(c.persistInit, typedVal{ty: tyUnset, val: 0})
	return id
}

func (c *compiler) lookupPersistSlot(roomID, objNameID uint16, varName string) int {
	vnID, ok := c.varNameMap[ir.NormalizeNFC(varName)]
	if !ok {
		return -1
	}
	spec := varScopeSpec{roomID: roomID, objNameID: objNameID, varNameID: vnID}
	if id, ok := c.persistMap[spec]; ok {
		return int(id)
	}
	return -1
}

func (c *compiler) internObjVarRef(objName, varName string) uint16 {
	oid := c.internObjName(objName)
	vid := c.internVarName(varName)
	key := fmt.Sprintf("%d:%d", oid, vid)
	if id, ok := c.objVarRefMap[key]; ok {
		return id
	}
	id := uint16(len(c.objVarRefs))
	c.objVarRefMap[key] = id
	c.objVarRefs = append(c.objVarRefs, objVarRefSpec{objNameID: oid, varNameID: vid})
	return id
}

func (c *compiler) internTempSlot(varName string) uint16 {
	clean := ir.NormalizeNFC(strings.TrimPrefix(varName, "&"))
	if id, ok := c.tempMap[clean]; ok {
		return id
	}
	id := uint16(len(c.tempList))
	c.tempMap[clean] = id
	c.tempList = append(c.tempList, clean)
	return id
}

func (c *compiler) internWord(w string) uint16 {
	w = strings.ToLower(ir.NormalizeNFC(strings.TrimSpace(w)))
	if w == "" {
		return 0
	}
	if id, ok := c.surfaceWordMap[w]; ok {
		return id
	}
	id := uint16(len(c.surfaceWords))
	c.surfaceWordMap[w] = id
	c.surfaceWords = append(c.surfaceWords, w)
	return id
}

func (c *compiler) internObjState(roomID uint16, objName string) uint16 {
	cleanDisplay := ir.NormalizeNFC(strings.TrimPrefix(objName, "@"))
	if canon, ok := c.proj.ObjectAliases[strings.ToLower(cleanDisplay)]; ok {
		cleanDisplay = canon
	}
	objNameID := c.internObjName(cleanDisplay)
	// Global object file exists -> force roomID = 0
	isGlobal := false
	if _, ok := c.proj.GlobalObjects[strings.ToLower(cleanDisplay)]; ok {
		roomID = 0
		isGlobal = true
	} else {
		for k := range c.proj.GlobalObjects {
			if strings.EqualFold(k, cleanDisplay) {
				roomID = 0
				isGlobal = true
				break
			}
		}
	}
	if !isGlobal {
		inGivenRoom := false
		if int(roomID) > 0 && int(roomID) <= len(c.proj.RoomOrder) {
			rName := c.proj.RoomOrder[int(roomID)-1]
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
						roomID = uint16(idx + 1)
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
	key := objStateKey{roomID: roomID, objNameID: objNameID}
	if id, ok := c.objStateMap[key]; ok {
		return id
	}
	roomName := ""
	if int(roomID) > 0 && int(roomID) <= len(c.proj.RoomOrder) {
		roomName = c.proj.RoomOrder[int(roomID)-1]
	}
	id := uint16(len(c.objStates))
	c.objStateMap[key] = id
	c.objStates = append(c.objStates, objStateSpec{
		roomID:    roomID,
		objNameID: objNameID,
		nameStrID: c.internValueString(cleanDisplay),
		dispStrID: c.internValueString(c.proj.ObjectDisplayNameByName(roomName, cleanDisplay)),
	})
	return id
}

func (c *compiler) parseLiteralTypedVal(raw string) typedVal {
	if raw == "ERROR" {
		return typedVal{ty: tyError, val: 0}
	}
	if raw == "true" {
		return typedVal{ty: tyBool, val: 1}
	}
	if raw == "false" {
		return typedVal{ty: tyBool, val: 0}
	}
	if iv, err := strconv.Atoi(raw); err == nil {
		if iv < -32768 || iv > 32767 {
			c.warnOnce("int_overflow_"+raw, fmt.Sprintf("integer %d exceeds 16-bit signed Z-machine range (-32768..32767)", iv))
		}
		return typedVal{ty: tyInt, val: uint16(int16(iv))}
	}
	if fv, err := strconv.ParseFloat(raw, 64); err == nil {
		c.warnOnce("float_"+raw, fmt.Sprintf("floating-point literal %q truncated to integer %d for Z-machine", raw, int(fv)))
		return typedVal{ty: tyInt, val: uint16(int16(int(fv)))}
	}
	if ir.IsWordRefToken(raw) {
		val := c.wordReg.ResolveRefValue("", "", raw)
		return typedVal{ty: tyWordRef, val: uint16(int16(val))}
	}
	if strings.HasPrefix(raw, "#") && !strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		rName := ir.NormalizeNFC(strings.TrimPrefix(raw, "#"))
		if strings.EqualFold(rName, "_hidden") {
			return typedVal{ty: tyRoom, val: 0xFFFE}
		}
		if rid, ok := c.roomIDMap[rName]; ok {
			return typedVal{ty: tyRoom, val: rid}
		}
		// Fallback string if room doesn't exist
		return typedVal{ty: tyStr, val: c.internValueString(raw)}
	}
	if strings.HasPrefix(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "^") {
		oid := c.internObjName(raw)
		return typedVal{ty: tyObj, val: oid}
	}
	if strings.HasPrefix(raw, "#") && strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		parts := strings.SplitN(raw, "@", 2)
		oid := c.internObjName(parts[1])
		return typedVal{ty: tyObj, val: oid}
	}
	if unquoted, err := strconv.Unquote(raw); err == nil {
		return typedVal{ty: tyStr, val: c.internValueString(unquoted)}
	}
	return typedVal{ty: tyStr, val: c.internValueString(raw)}
}

func (c *compiler) collectAll() {
	// Rooms (1-based IDs)
	for _, rName := range c.proj.RoomOrder {
		rid := uint16(len(c.rooms) + 1)
		c.roomIDMap[rName] = rid
		c.rooms = append(c.rooms, compiledRoom{
			id:        rid,
			name:      rName,
			nameStrID: c.internValueString("#" + rName),
		})
	}

	// Alias words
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
			c.internValueString(w)
		}
	}
	for _, sa := range c.proj.SplitAliases {
		c.internWord(sa.First)
		c.internWord(sa.Last)
		for _, w := range sa.Canonical {
			c.internWord(w)
			c.internValueString(w)
		}
	}
	for _, w := range c.proj.ObjectCommandWords {
		c.internWord(w)
	}
	c.internWord("room")
	c.varOpenID = c.internVarName("open")
	c.varSysOpenID = c.internVarName("_open")
	c.tempSlotCmd = c.internTempSlot("_command")
	c.tempSlotObj = c.internTempSlot("_object")
	c.tempSlotObjs = c.internTempSlot("_objects")
	_, c.hasEmptyCfg = c.proj.Config["_message_empty_input"]

	// Config-backed system variable defaults, global variables, then explicit
	// config keys -> initial persistent slots (roomID=0, objNameID=0).
	// Precedence matches the Go engine.
	for _, d := range ir.ScriptConfigDefaults {
		slot := c.internPersistSlot(0, 0, d.Name)
		c.persistInit[slot] = typedVal{ty: tyStr, val: c.internValueString(d.Value)}
	}
	for k, v := range c.proj.GlobalVars {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = c.parseLiteralTypedVal(v)
	}
	for k, v := range c.proj.Config {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = typedVal{ty: tyStr, val: c.internValueString(v)}
	}

	// Pre-intern standard strings needed by runtime
	c.internValueString("true")
	c.internValueString("false")
	c.internValueString("ERROR")
	c.internValueString("#_hidden")
	c.internValueString("0")
	c.internValueString(c.proj.Config["_prompt"])

	// Global objects
	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		c.internObjState(0, obj.Name)
		oid := c.internObjName(obj.Name)
		for k, v := range obj.Variables {
			if strings.EqualFold(k, "_location") {
				continue
			}
			slot := c.internPersistSlot(0, oid, k)
			c.persistInit[slot] = c.parseLiteralTypedVal(v)
		}
		for _, k := range c.proj.InheritedVariableNames(obj) {
			c.internPersistSlot(0, oid, k)
		}
		for k := range obj.TempVariables {
			c.internTempSlot(k)
		}
		c.collectWordsAndVarsFromObj(0, obj)
	}

	// Room variables, objects, commands
	for idx, rName := range c.proj.RoomOrder {
		rid := uint16(idx + 1)
		r := c.proj.Rooms[rName]
		for k, v := range r.Variables {
			slot := c.internPersistSlot(rid, 0, k)
			c.persistInit[slot] = c.parseLiteralTypedVal(v)
		}
		for k := range r.TempVariables {
			c.internTempSlot(k)
		}
		c.collectWordsAndVarsFromNodes(rid, 0, r.OnEnter)
		c.collectWordsAndVarsFromNodes(rid, 0, r.OnExit)
		c.collectWordsAndVarsFromNodes(rid, 0, r.Body)
		for _, cmd := range r.Commands {
			c.collectWordsFromCmd(&cmd)
			c.collectWordsAndVarsFromNodes(rid, 0, cmd.Body)
			for _, g := range cmd.Guards {
				c.collectGuardTokens(rid, 0, g)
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
				c.persistInit[slot] = c.parseLiteralTypedVal(v)
			}
			for _, k := range c.proj.InheritedVariableNames(obj) {
				c.internPersistSlot(rid, oid, k)
			}
			for k := range obj.TempVariables {
				c.internTempSlot(k)
			}
			c.collectWordsAndVarsFromObj(rid, obj)
		}
	}

	// Global commands, custom words, callbacks
	for _, cmd := range c.proj.GlobalCommands {
		c.collectWordsFromCmd(&cmd)
		c.collectWordsAndVarsFromNodes(0, 0, cmd.Body)
	}
	for _, wb := range c.wordReg.Bodies {
		rid := uint16(0)
		if wb.RoomName != "" {
			rid = c.roomIDMap[wb.RoomName]
		}
		oid := uint16(0)
		if wb.ObjName != "" {
			oid = c.internObjName(wb.ObjName)
		}
		for _, p := range wb.Params {
			c.internTempSlot(p.VarName)
		}
		c.collectWordsAndVarsFromNodes(rid, oid, wb.Body)
	}
	for _, cb := range c.proj.Callbacks {
		c.collectWordsAndVarsFromNodes(0, 0, cb)
	}
	for _, mh := range c.proj.MessageHandlers {
		c.collectWordsAndVarsFromNodes(0, 0, mh)
	}
	// Note: surface words are NOT all interned as value strings here.
	// Only literal command-pattern words (WORD_STR) and phrase/split
	// canonical words need string bytes; those are interned at the
	// start of emitDynamicAndStaticTables once patterns are compiled.
	// Interning every word cost ~10KB of static memory on large games.

	// Build WORD_CANON mapping
	c.wordCanon = make([]uint16, len(c.surfaceWords))
	for id := 1; id < len(c.surfaceWords); id++ {
		w := c.surfaceWords[id]
		if canon, ok := c.proj.Aliases[w]; ok {
			canonID := c.internWord(canon)
			// Note: if internWord added a new word, grow wordCanon dynamically after loop
			_ = canonID
		}
	}
	if len(c.wordCanon) < len(c.surfaceWords) {
		c.wordCanon = make([]uint16, len(c.surfaceWords))
	}
	for id := 1; id < len(c.surfaceWords); id++ {
		w := c.surfaceWords[id]
		if canon, ok := c.proj.Aliases[w]; ok {
			c.wordCanon[id] = c.surfaceWordMap[canon]
		} else {
			c.wordCanon[id] = uint16(id)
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
		rid := uint16(idx + 1)
		r := c.proj.Rooms[rName]
		for i := range r.Objects {
			obj := &r.Objects[i]
			if raw, ok := obj.Variables["_location"]; ok {
				sid := c.internObjState(rid, obj.Name)
				c.objStates[sid].initLoc = c.resolveAuthoredLocation(rid, raw)
			}
		}
	}

	// Ensure @_player has its starting room resolved
	startRoomName := c.proj.ResolveStartRoom(false)
	startRoomID := c.roomIDMap[startRoomName]
	if startRoomID == 0 && len(c.rooms) > 0 {
		startRoomID = 1
	}
	c.playerStateID = c.internObjState(0, "_player")
	c.objStates[c.playerStateID].initLoc = int16(startRoomID)

	// Deterministic display-name sort order
	c.objStateSort = make([]int, len(c.objStates))
	for i := range c.objStateSort {
		c.objStateSort[i] = i
	}
	sort.Slice(c.objStateSort, func(a, b int) bool {
		ia, ib := c.objStateSort[a], c.objStateSort[b]
		da := strings.ToLower(c.strings[c.objStates[ia].dispStrID])
		db := strings.ToLower(c.strings[c.objStates[ib].dispStrID])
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
	nm := strings.ToLower(c.strings[os.nameStrID])
	if int(os.roomID) > 0 && int(os.roomID) <= len(c.rooms) {
		return "#" + strings.ToLower(c.rooms[int(os.roomID)-1].name) + "@" + nm
	}
	return "@" + nm
}

func (c *compiler) resolveAuthoredLocation(roomID uint16, raw string) int16 {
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
				return int16(rid)
			}
			return 0
		}
		parts := strings.SplitN(raw[1:], "@", 2)
		rid := c.roomIDMap[ir.NormalizeNFC(parts[0])]
		sid := c.internObjState(rid, parts[1])
		return int16(-3 - int(sid))
	}
	clean := ir.NormalizeNFC(strings.TrimLeft(raw, "@"))
	if clean == "" {
		return 0
	}
	if strings.HasPrefix(raw, "@@") {
		sid := c.internObjState(0, clean)
		return int16(-3 - int(sid))
	}
	sid := c.internObjState(roomID, clean)
	return int16(-3 - int(sid))
}

func (c *compiler) collectWordsFromCmd(cmd *ir.CommandDef) {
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

func (c *compiler) collectWordsAndVarsFromObj(roomID uint16, obj *ir.ObjectDef) {
	c.internWord(obj.Name)
	for _, w := range obj.Names {
		c.internWord(w)
	}
	for _, w := range obj.OptionalNames {
		c.internWord(w)
	}
	// Stacked-@ alternatives: intern their words now so WORD_CANON (built
	// right after the collect phase) covers every expanded entry's words.
	for _, alt := range obj.Alts {
		for _, w := range alt {
			c.internWord(w)
		}
	}
	for _, alt := range obj.AltOptionals {
		for _, w := range alt {
			c.internWord(w)
		}
	}
	oid := c.internObjName(obj.Name)
	c.collectWordsAndVarsFromNodes(roomID, oid, obj.Body)
	for _, cmd := range obj.Commands {
		c.collectWordsFromCmd(&cmd)
		c.collectWordsAndVarsFromNodes(roomID, oid, cmd.Body)
		for _, g := range cmd.Guards {
			c.collectGuardTokens(roomID, oid, g)
		}
	}
	for _, g := range obj.Guards {
		c.collectGuardTokens(roomID, oid, g)
	}
}

func (c *compiler) collectGuardTokens(roomID, objNameID uint16, g ir.GuardBranch) {
	for _, pf := range g.PriorFalse {
		c.collectScriptTokens(roomID, objNameID, pf)
	}
	if g.Cond != nil {
		c.collectScriptTokens(roomID, objNameID, g.Cond)
	}
}

func (c *compiler) collectWordsAndVarsFromNodes(roomID, objNameID uint16, nodes []ir.Node) {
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
				c.collectWordsAndVarsFromNodes(roomID, objNameID, b.Body)
			}
		case ir.WhileNode:
			c.collectScriptTokens(roomID, objNameID, x.CondTokens)
			c.collectWordsAndVarsFromNodes(roomID, objNameID, x.Body)
		case ir.IterLoopNode:
			c.internVarName(x.VarName)
			c.collectScriptTokens(roomID, objNameID, x.ExprTokens)
			c.collectWordsAndVarsFromNodes(roomID, objNameID, x.Body)
		case ir.ChoiceNode:
			c.internValueString(x.Prompt)
			for _, opt := range x.Options {
				c.collectScriptTokens(roomID, objNameID, opt.CondTokens)
				c.internValueString(opt.Header)
				c.internValueString(strings.ToLower(opt.Key))
				c.internValueString(strings.ToLower(opt.FullText))
				c.internValueString(strings.ToLower(opt.Description))
				c.collectWordsAndVarsFromNodes(roomID, objNameID, opt.Body)
			}
		case ir.InputNode:
			if x.Prompt != nil {
				c.collectWordsAndVarsFromNodes(roomID, objNameID, []ir.Node{*x.Prompt})
			}
			c.collectVarToken(roomID, objNameID, x.Spec.VarRef)
			if x.Spec.HasMin {
				c.collectTokenValue(roomID, objNameID, x.Spec.MinExpr)
			}
			if x.Spec.HasMax {
				c.collectTokenValue(roomID, objNameID, x.Spec.MaxExpr)
			}
		case ir.VarDefNode:
			if !strings.EqualFold(x.Name, "_location") {
				c.internPersistSlot(roomID, objNameID, x.Name)
				c.collectTokenValue(roomID, objNameID, x.Value)
			}
		case ir.TempVarDefNode:
			c.internTempSlot(x.Name)
			c.collectTokenValue(roomID, objNameID, x.Value)
		}
	}
}

func (c *compiler) collectScriptTokens(roomID, objNameID uint16, tokens []string) {
	for _, tok := range tokens {
		c.collectTokenValue(roomID, objNameID, tok)
	}
}

func (c *compiler) collectTokenValue(roomID, objNameID uint16, tok string) {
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
		rName := ir.NormalizeNFC(parts[0][1:])
		rid := c.roomIDMap[rName]
		c.internObjState(rid, parts[1])
		return
	}
	if unq, err := strconv.Unquote(tok); err == nil {
		c.internValueString(unq)
	}
}

func (c *compiler) collectVarToken(roomID, objNameID uint16, tok string) {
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
		// Ensure obj state slot exists if prefix is @obj or #room@obj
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
		path := parts[0]
		vname := parts[1]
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

func (c *compiler) compileBodyRoutine(sym string, roomID, objNameID uint16, nodes []ir.Node, isCustomWord bool) {
	rb := NewRoutineBuilder(sym, 5, c.zscii)
	rb.Store(LocalVar(4), Var(GlobalVar(gLoopDepth)))
	savedLoops := c.loopStack
	c.loopStack = nil
	c.emitNodes(rb, roomID, objNameID, nodes)
	c.loopStack = savedLoops
	if isCustomWord {
		notRet := rb.NewLabel("cwnr")
		rb.Je(Var(GlobalVar(gFlowSig)), Imm(3), false, notRet)
		rb.Store(GlobalVar(gFlowSig), Imm(0))
		rb.Label(notRet)
	}
	rb.RTrue()
	c.routines = append(c.routines, rb)
}

func (c *compiler) compileGameRoutines() error {
	// 1. Custom words (global, room, object ^ definitions) — pre-register symbols for mutual calls
	c.wordBodySyms = make([]string, len(c.wordReg.Bodies))
	for i, wb := range c.wordReg.Bodies {
		sym := fmt.Sprintf("word_custom_%d", wb.BodyID)
		c.wordBodySyms[i] = sym
		if wb.RoomName == "" && wb.ObjName == "" {
			c.customWordSyms[wb.Name] = sym
		}
	}
	for i, wb := range c.wordReg.Bodies {
		rid := uint16(0)
		if wb.RoomName != "" {
			rid = c.roomIDMap[wb.RoomName]
		}
		oid := uint16(0)
		if wb.ObjName != "" {
			oid = c.internObjName(wb.ObjName)
		}
		c.compileBodyRoutine(c.wordBodySyms[i], rid, oid, wb.Body, true)
	}

	// 2. Callbacks (words.if / words/*.if)
	for cbName, body := range c.proj.Callbacks {
		sym := fmt.Sprintf("cb_%s", sanitizeSym(cbName))
		c.callbackSyms[cbName] = sym
		c.compileBodyRoutine(sym, 0, 0, body, false)
	}
	mhNames := make([]string, 0, len(c.proj.MessageHandlers))
	for k := range c.proj.MessageHandlers {
		mhNames = append(mhNames, k)
	}
	sort.Strings(mhNames)
	for _, mk := range mhNames {
		nodes := c.proj.MessageHandlers[mk]
		if len(nodes) > 0 {
			sym := fmt.Sprintf("msg_%s", sanitizeSym(mk))
			c.msgFns[mk] = sym
			c.compileBodyRoutine(sym, 0, 0, nodes, false)
		}
	}

	// 3. Global Objects (objects/*.if, objects.if)
	globalRanges := make(map[string][2]int)
	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		entries := c.expandObjectAlts(0, obj)
		base := len(c.compiledObjs)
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
		c.compiledObjs = append(c.compiledObjs, entries...)
	}
	// Resolve parentObjID for global objects
	for _, objKey := range c.proj.GlobalObjOrder {
		obj := c.proj.GlobalObjects[objKey]
		if obj.Parent != "" {
			if pIdx, ok := c.globalObjMap[strings.ToLower(obj.Parent)]; ok {
				r := globalRanges[objKey]
				for idx := r[0]; idx < r[0]+r[1]; idx++ {
					c.compiledObjs[idx].parentObjID = int16(pIdx)
				}
			}
		}
	}

	// 4. Rooms
	for idx, rName := range c.proj.RoomOrder {
		rid := uint16(idx + 1)
		r := c.proj.Rooms[rName]

		if len(r.OnEnter) > 0 {
			enterSym := fmt.Sprintf("room_enter_%d", rid)
			c.compileBodyRoutine(enterSym, rid, 0, r.OnEnter, false)
			c.rooms[idx].enterSym = enterSym
		}
		if len(r.OnExit) > 0 {
			exitSym := fmt.Sprintf("room_exit_%d", rid)
			c.compileBodyRoutine(exitSym, rid, 0, r.OnExit, false)
			c.rooms[idx].exitSym = exitSym
		}

		// Room description routine
		descSym := fmt.Sprintf("room_desc_%d", rid)
		c.compileBodyRoutine(descSym, rid, 0, r.Body, false)
		c.rooms[idx].descSym = descSym

		// Temp variable seeder routine (room + its objects)
		var tempInitEntries []struct{ name, val string }
		for k, v := range r.TempVariables {
			tempInitEntries = append(tempInitEntries, struct{ name, val string }{k, v})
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
						tempInitEntries = append(tempInitEntries, struct{ name, val string }{k, v})
					}
				}
			}
			for k, v := range obj.TempVariables {
				tempInitEntries = append(tempInitEntries, struct{ name, val string }{k, v})
			}
		}
		if len(tempInitEntries) > 0 {
			seedSym := fmt.Sprintf("room_seed_temp_%d", rid)
			srb := NewRoutineBuilder(seedSym, 1, c.zscii)
			for _, ent := range tempInitEntries {
				slot := c.internTempSlot(ent.name)
				tv := c.parseLiteralTypedVal(ent.val)
				srb.StoreB(SymAddr("TEMP_TYPE"), Imm(int(slot)), Imm(int(tv.ty)))
				srb.StoreW(SymAddr("TEMP_DATA"), Imm(int(slot)), Imm(int(int16(tv.val))))
			}
			srb.RTrue()
			c.routines = append(c.routines, srb)
			c.rooms[idx].seedTempSym = seedSym
		}

		// Room objects
		c.rooms[idx].objStart = len(c.roomObjIndices)
		for i := range r.Objects {
			obj := &r.Objects[i]
			entries := c.expandObjectAlts(rid, obj)
			for _, cObj := range entries {
				if obj.Parent != "" {
					if pIdx, ok := c.globalObjMap[strings.ToLower(obj.Parent)]; ok {
						cObj.parentObjID = int16(pIdx)
					}
				}
				objIdx := len(c.compiledObjs)
				c.compiledObjs = append(c.compiledObjs, cObj)
				c.roomObjIndices = append(c.roomObjIndices, uint16(objIdx))
			}
		}
		c.rooms[idx].objCount = len(c.roomObjIndices) - c.rooms[idx].objStart

		// Room commands
		c.rooms[idx].cmdStart = len(c.compiledCmds)
		for i := range r.Commands {
			c.compileCommandDef(rid, 0, &r.Commands[i])
		}
		c.rooms[idx].cmdCount = len(c.compiledCmds) - c.rooms[idx].cmdStart
		if c.rooms[idx].cmdCount > 1 {
			rseg := c.compiledCmds[c.rooms[idx].cmdStart : c.rooms[idx].cmdStart+c.rooms[idx].cmdCount]
			sort.SliceStable(rseg, func(i, j int) bool { return rseg[i].patLen > rseg[j].patLen })
		}
	}

	// 5. Global Commands
	c.globalCmdStart = len(c.compiledCmds)
	for i := range c.proj.GlobalCommands {
		c.compileCommandDef(0, 0, &c.proj.GlobalCommands[i])
	}
	c.globalCmdCount = len(c.compiledCmds) - c.globalCmdStart

	// Global scoring: longest (most specific) patterns first, so
	// runtime first-match equals best-match. Stable: earliest
	// definition wins ties (mirrors the Go engine's global stage).
	seg := c.compiledCmds[c.globalCmdStart : c.globalCmdStart+c.globalCmdCount]
	sort.SliceStable(seg, func(i, j int) bool { return seg[i].patLen > seg[j].patLen })

	return nil
}

func sanitizeSym(s string) string {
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

func isInternalObjectWord(w string) bool {
	return strings.HasPrefix(w, "_") || strings.Contains(w, ":")
}

// expandObjectAlts compiles the canonical entry once, then clones it per
// stacked-@ alternative with that alternative's own mandatory/optional word
// ranges. All entries share name/state/commands/parent identity.
func (c *compiler) expandObjectAlts(roomID uint16, obj *ir.ObjectDef) []compiledObj {
	base := c.compileObjectDef(roomID, obj)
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
		e.mandStart = len(c.wordIDList)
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
			e.optStart = len(c.wordIDList)
			e.optCount = 0
		} else {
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
		}
		entries[i] = e
	}
	return entries
}

func (c *compiler) compileObjectDef(roomID uint16, obj *ir.ObjectDef) compiledObj {
	oid := c.internObjName(obj.Name)
	stateID := c.internObjState(roomID, obj.Name)

	descSym := ""
	if len(obj.Body) > 0 {
		c.routineCounter++
		descSym = fmt.Sprintf("obj_desc_%d", c.routineCounter)
		c.compileBodyRoutine(descSym, roomID, oid, obj.Body, false)
	}

	guardSym := c.compileGuards(roomID, oid, obj.Guards)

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
	var nameWordID uint16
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

	cmdStart := len(c.compiledCmds)
	for i := range obj.Commands {
		c.compileCommandDef(roomID, oid, &obj.Commands[i])
	}
	cmdCount := len(c.compiledCmds) - cmdStart

	return compiledObj{
		nameID:      oid,
		nameWordID:  nameWordID,
		stateID:     stateID,
		roomID:      roomID,
		descSym:     descSym,
		guardSym:    guardSym,
		parentObjID: -1,
		mandStart:   mandStart,
		mandCount:   mandCount,
		optStart:    optStart,
		optCount:    optCount,
		cmdStart:    cmdStart,
		cmdCount:    cmdCount,
	}
}

func (c *compiler) compileCommandDef(roomID, objNameID uint16, cmd *ir.CommandDef) {
	c.cmdBodyCounter++
	bodySym := fmt.Sprintf("cmd_body_%d", c.cmdBodyCounter)
	c.compileBodyRoutine(bodySym, roomID, objNameID, cmd.Body, false)

	guardSym := c.compileGuards(roomID, objNameID, cmd.Guards)

	for _, aliasWords := range cmd.Aliases {
		patStart := len(c.cmdPatterns)
		for _, tok := range aliasWords {
			if spec, ok := ir.ParsePlaceholderSpec(tok); ok {
				vID := c.internVarName(spec.VarName)
				switch spec.Type {
				case "number", "float":
					c.cmdPatterns = append(c.cmdPatterns, patItem{kind: 2, val: vID})
				case "object":
					c.cmdPatterns = append(c.cmdPatterns, patItem{kind: 3, val: vID})
				case "text":
					c.cmdPatterns = append(c.cmdPatterns, patItem{kind: 4, val: vID})
				default:
					c.cmdPatterns = append(c.cmdPatterns, patItem{kind: 1, val: vID})
				}
				continue
			}
			wid := c.internWord(tok)
			c.cmdPatterns = append(c.cmdPatterns, patItem{kind: 0, val: wid})
		}
		patLen := len(c.cmdPatterns) - patStart
		c.compiledCmds = append(c.compiledCmds, compiledCmd{
			patStart:  patStart,
			patLen:    patLen,
			guardSym:  guardSym,
			bodySym:   bodySym,
			roomID:    roomID,
			objNameID: objNameID,
		})
	}
}

func (c *compiler) compileGuards(roomID, objNameID uint16, guards []ir.GuardBranch) string {
	if len(guards) == 0 {
		return ""
	}
	c.guardCounter++
	sym := fmt.Sprintf("guard_%d", c.guardCounter)
	rb := NewRoutineBuilder(sym, 2, c.zscii)
	failLbl := rb.NewLabel("gfail")
	for _, g := range guards {
		for _, pf := range g.PriorFalse {
			rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
			c.emitScriptTokens(rb, roomID, objNameID, pf)
			rb.Call1S(SymPacked("rt_pop_bool"), LocalVar(0))
			rb.Jz(Var(LocalVar(0)), false, failLbl) // if true -> fail
		}
		if g.Cond != nil {
			rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
			c.emitScriptTokens(rb, roomID, objNameID, g.Cond)
			rb.Call1S(SymPacked("rt_pop_bool"), LocalVar(0))
			rb.Jz(Var(LocalVar(0)), true, failLbl) // if false -> fail
		}
	}
	rb.RTrue()
	rb.Label(failLbl)
	rb.RFalse()
	c.routines = append(c.routines, rb)
	return sym
}

func (c *compiler) emitNodes(rb *RoutineBuilder, roomID, objNameID uint16, nodes []ir.Node) {
	for _, n := range nodes {
		switch x := n.(type) {
		case ir.TextNode:
			c.emitTextNode(rb, roomID, objNameID, x)
		case ir.ScriptNode:
			if x.ClearStack {
				rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
			}
			c.emitScriptTokens(rb, roomID, objNameID, x.Tokens)
		case ir.VarDefNode:
			c.emitVarDef(rb, roomID, objNameID, x)
		case ir.TempVarDefNode:
			c.emitTempVarDef(rb, roomID, objNameID, x)
		case ir.IfChainNode:
			c.emitIfChain(rb, roomID, objNameID, x)
		case ir.WhileNode:
			c.emitWhile(rb, roomID, objNameID, x)
		case ir.IterLoopNode:
			c.emitIterLoop(rb, roomID, objNameID, x)
		case ir.InputNode:
			if x.Prompt != nil {
				c.emitTextNode(rb, roomID, objNameID, *x.Prompt)
			}
			rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
			switch x.Spec.Type {
			case "text":
				rb.Call1N(SymPacked("rt_word_input"))
			case "word":
				rb.Call1N(SymPacked("rt_word_input_word"))
			case "number", "float":
				if x.Spec.Type == "float" {
					c.warnOnce("input_float", "float input compiled as integer input (Z-machine has no floating-point support)")
				}
				minTok := "-32767"
				if x.Spec.HasMin {
					minTok = x.Spec.MinExpr
				}
				maxTok := "32767"
				if x.Spec.HasMax {
					maxTok = x.Spec.MaxExpr
				}
				c.emitPushToken(rb, roomID, objNameID, minTok, false)
				c.emitPushToken(rb, roomID, objNameID, maxTok, false)
				rb.Call1N(SymPacked("rt_word_input_number"))
			case "password":
				c.warnOnce("input_password", "password input is not supported in Z-machine CLI mode")
				rb.Call1N(SymPacked("rt_word_unsupported_mud"))
			default:
				rb.Call1N(SymPacked("rt_word_input"))
			}
			c.emitPushVarRef(rb, roomID, objNameID, x.Spec.VarRef)
			rb.Call1N(SymPacked("rt_word_set"))
		case ir.ChoiceNode:
			c.emitChoiceNode(rb, roomID, objNameID, x)
		}
	}
}

func emitZStyleCall(rb *RoutineBuilder, st tagreg.StyleTag) {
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
		rb.CallN(SymPacked("rt_style_reset"))
		return
	}
	if channel < 0 {
		return
	}
	if st.Close {
		rb.CallN(SymPacked("rt_style_close"), Imm(channel))
	} else {
		rb.CallN(SymPacked("rt_style_open"), Imm(channel), Imm(val))
	}
}

func (c *compiler) emitTextNode(rb *RoutineBuilder, roomID, objNameID uint16, tn ir.TextNode) {
	for _, p := range tn.Parts {
		switch p.Kind {
		case ir.TextLit:
			if p.Value != "" {
				rb.Add(Var(GlobalVar(gOutputSeq)), Imm(1), GlobalVar(gOutputSeq))
				rb.PrintLiteral(p.Value)
			}
		case ir.TextNewline:
			for i := 0; i < p.Count; i++ {
				rb.Add(Var(GlobalVar(gOutputSeq)), Imm(1), GlobalVar(gOutputSeq))
				rb.NewLine()
			}
		case ir.TextVar:
			c.emitPushVarRef(rb, roomID, objNameID, p.Value)
			rb.Call1N(SymPacked("rt_print_popped_resolved"))
		case ir.TextStylePart:
			if c.tags {
				emitZStyleCall(rb, p.Style)
			}
		}
	}
	if !tn.SuppressNewline {
		rb.Add(Var(GlobalVar(gOutputSeq)), Imm(1), GlobalVar(gOutputSeq))
		rb.NewLine()
	}
}

func (c *compiler) emitVarDef(rb *RoutineBuilder, roomID, objNameID uint16, vd ir.VarDefNode) {
	if strings.EqualFold(vd.Name, "_location") {
		return
	}
	c.emitPushToken(rb, roomID, objNameID, vd.Value, false)
	slot := c.internPersistSlot(roomID, objNameID, vd.Name)
	rb.CallN(SymPacked("rt_push"), Imm(tyVarRef), Imm(int(slot)))
	rb.Call1N(SymPacked("rt_word_set"))
}

func (c *compiler) emitTempVarDef(rb *RoutineBuilder, roomID, objNameID uint16, td ir.TempVarDefNode) {
	// Resolve value if variable reference (matches handleTempVariableDefinition)
	c.emitPushToken(rb, roomID, objNameID, td.Value, true)
	c.emitPushVarRef(rb, roomID, objNameID, "&"+td.Name)
	rb.Call1N(SymPacked("rt_word_set"))
}

func (c *compiler) emitIfChain(rb *RoutineBuilder, roomID, objNameID uint16, ic ir.IfChainNode) {
	endLbl := rb.NewLabel("ifend")
	for _, br := range ic.Branches {
		if br.CondTokens == nil {
			c.emitNodes(rb, roomID, objNameID, br.Body)
			break
		}
		nextLbl := rb.NewLabel("ifnext")
		rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
		c.emitScriptTokens(rb, roomID, objNameID, br.CondTokens)
		rb.Call1S(SymPacked("rt_pop_bool"), LocalVar(0))
		rb.Jz(Var(LocalVar(0)), true, nextLbl)
		c.emitNodes(rb, roomID, objNameID, br.Body)
		rb.Jump(endLbl)
		rb.Label(nextLbl)
	}
	rb.Label(endLbl)
}

func (c *compiler) emitFlowCheck(rb *RoutineBuilder) {
	noFlow := rb.NewLabel("nf")
	rb.Jz(Var(GlobalVar(gFlowSig)), true, noFlow)
	if len(c.loopStack) > 0 {
		top := c.loopStack[len(c.loopStack)-1]
		chkCont := rb.NewLabel("fcc")
		chkRet := rb.NewLabel("fcr")
		rb.Je(Var(GlobalVar(gFlowSig)), Imm(1), false, chkCont)
		rb.Store(GlobalVar(gFlowSig), Imm(0))
		if top.isIter {
			rb.Call1N(SymPacked("rt_loop_pop_one"))
		}
		rb.Jump(top.breakLbl)

		rb.Label(chkCont)
		rb.Je(Var(GlobalVar(gFlowSig)), Imm(2), false, chkRet)
		rb.Store(GlobalVar(gFlowSig), Imm(0))
		rb.Jump(top.contLbl)

		rb.Label(chkRet)
	}
	rb.CallN(SymPacked("rt_unwind_loops"), Var(LocalVar(4)))
	rb.RTrue()
	rb.Label(noFlow)
}

func (c *compiler) emitWhile(rb *RoutineBuilder, roomID, objNameID uint16, wn ir.WhileNode) {
	topLbl := rb.NewLabel("wtop")
	endLbl := rb.NewLabel("wend")
	c.loopStack = append(c.loopStack, &zLoopCtx{isIter: false, contLbl: topLbl, breakLbl: endLbl})
	rb.Label(topLbl)
	rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
	c.emitScriptTokens(rb, roomID, objNameID, wn.CondTokens)
	rb.Call1S(SymPacked("rt_pop_bool"), LocalVar(0))
	rb.Jz(Var(LocalVar(0)), true, endLbl)
	c.emitNodes(rb, roomID, objNameID, wn.Body)
	rb.Jump(topLbl)
	rb.Label(endLbl)
	c.loopStack = c.loopStack[:len(c.loopStack)-1]
}

func (c *compiler) emitIterLoop(rb *RoutineBuilder, roomID, objNameID uint16, ln ir.IterLoopNode) {
	vID := c.internVarName(ln.VarName)
	rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
	c.emitScriptTokens(rb, roomID, objNameID, ln.ExprTokens)
	rb.CallS(SymPacked("rt_loop_enter"), LocalVar(0), Imm(int(vID)))
	endLbl := rb.NewLabel("lend")
	topLbl := rb.NewLabel("ltop")
	contLbl := rb.NewLabel("lcont")
	rb.Jz(Var(LocalVar(0)), true, endLbl)
	c.loopStack = append(c.loopStack, &zLoopCtx{isIter: true, contLbl: contLbl, breakLbl: endLbl})
	rb.Label(topLbl)
	c.emitNodes(rb, roomID, objNameID, ln.Body)
	rb.Label(contLbl)
	rb.Call1S(SymPacked("rt_loop_next"), LocalVar(0))
	rb.Jz(Var(LocalVar(0)), false, topLbl)
	c.loopStack = c.loopStack[:len(c.loopStack)-1]
	rb.Label(endLbl)
}

func (c *compiler) emitChoiceNode(rb *RoutineBuilder, roomID, objNameID uint16, cn ir.ChoiceNode) {
	c.choiceCounter++
	sym := fmt.Sprintf("choice_tbl_%d", c.choiceCounter)
	cm := choiceMeta{
		promptStrID: c.internValueString(cn.Prompt),
		sym:         sym,
	}
	for _, opt := range cn.Options {
		condSym := ""
		if len(opt.CondTokens) > 0 {
			c.guardCounter++
			condSym = fmt.Sprintf("choice_cond_%d", c.guardCounter)
			crb := NewRoutineBuilder(condSym, 3, c.zscii)
			crb.Store(LocalVar(1), Var(GlobalVar(gSP)))
			crb.Store(LocalVar(2), Var(GlobalVar(gStackBase)))
			crb.Store(GlobalVar(gStackBase), Var(GlobalVar(gSP)))
			c.emitScriptTokens(crb, roomID, objNameID, opt.CondTokens)
			crb.Call1S(SymPacked("rt_pop_bool"), LocalVar(0))
			crb.Store(GlobalVar(gSP), Var(LocalVar(1)))
			crb.Store(GlobalVar(gStackBase), Var(LocalVar(2)))
			crb.Ret(Var(LocalVar(0)))
			c.routines = append(c.routines, crb)
		}
		c.routineCounter++
		optBodySym := fmt.Sprintf("choice_opt_%d", c.routineCounter)
		c.compileBodyRoutine(optBodySym, roomID, objNameID, opt.Body, false)

		hdr := opt.Header
		key := strings.ToLower(opt.Key)
		full := strings.ToLower(opt.FullText)
		val := ""
		if opt.AutoNum {
			hdr = opt.Description
			key = "0"
			full = ""
			val = strings.ToLower(opt.Value)
		}
		cm.options = append(cm.options, choiceOptionMeta{
			headerStrID: c.internValueString(hdr),
			keyStrID:    c.internValueString(key),
			fullStrID:   c.internValueString(full),
			descStrID:   c.internValueString(strings.ToLower(opt.Description)),
			valStrID:    c.internValueString(val),
			condSym:     condSym,
			bodySym:     optBodySym,
		})
	}
	c.choices = append(c.choices, cm)
	rb.CallN(SymPacked("rt_run_choice"), SymAddr(sym))
	c.emitFlowCheck(rb)
}

func (c *compiler) emitScriptTokens(rb *RoutineBuilder, roomID, objNameID uint16, tokens []string) {
	blockDepth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		word := tokens[i]
		if word == ")" {
			rb.CallN(SymPacked("rt_block_open"))
			blockDepth++
			continue
		}
		if word == "(" {
			rb.CallN(SymPacked("rt_block_close"))
			blockDepth--
			continue
		}
		c.emitScriptWord(rb, roomID, objNameID, word, blockDepth)
	}
}

func (c *compiler) emitScriptWord(rb *RoutineBuilder, roomID, objNameID uint16, word string, blockDepth int) {
	// 1. Range operator: a..b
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
					rb.CallN(SymPacked("rt_push"), Imm(tyInt), Imm(int(int16(seq[k]))))
				}
				return
			}
		}
	}

	// 2. Value or reference literal
	if ir.IsValueOrRefLiteral(word) {
		c.emitPushToken(rb, roomID, objNameID, word, false)
		return
	}

	// 3. Built-in script words
	switch word {
	case "goto":
		rb.Call1N(SymPacked("rt_word_goto"))
	case "look":
		rb.Call1N(SymPacked("rt_word_look"))
	case "stack_clear":
		rb.Store(GlobalVar(gSP), Var(GlobalVar(gStackBase)))
	case "break":
		if blockDepth > 0 {
			rb.CallN(SymPacked("rt_block_unwind"), Imm(blockDepth))
		}
		if len(c.loopStack) > 0 {
			top := c.loopStack[len(c.loopStack)-1]
			if top.isIter {
				rb.Call1N(SymPacked("rt_loop_pop_one"))
			}
			rb.Jump(top.breakLbl)
		} else {
			rb.Store(GlobalVar(gFlowSig), Imm(1))
			rb.RTrue()
		}
	case "continue":
		if blockDepth > 0 {
			rb.CallN(SymPacked("rt_block_unwind"), Imm(blockDepth))
		}
		if len(c.loopStack) > 0 {
			top := c.loopStack[len(c.loopStack)-1]
			rb.Jump(top.contLbl)
		} else {
			rb.Store(GlobalVar(gFlowSig), Imm(2))
			rb.RTrue()
		}
	case "return":
		if blockDepth > 0 {
			rb.CallN(SymPacked("rt_block_unwind"), Imm(blockDepth))
		}
		rb.Store(GlobalVar(gFlowSig), Imm(3))
		rb.CallN(SymPacked("rt_unwind_loops"), Var(LocalVar(4)))
		rb.RTrue()
	case "call":
		rb.Call1N(SymPacked("rt_word_call"))
	case "word_of":
		rb.Call1N(SymPacked("rt_word_of"))
	case "reset":
		rb.Restart()
	case "quit":
		rb.Store(GlobalVar(gQuit), Imm(1))
		rb.Quit()
	case "save":
		rb.Call1N(SymPacked("rt_word_save"))
	case "load":
		rb.Call1N(SymPacked("rt_word_load"))
	case "stack":
		rb.Call1N(SymPacked("rt_word_stack"))
	case "stack_size":
		rb.Sub(Var(GlobalVar(gSP)), Var(GlobalVar(gStackBase)), GlobalVar(gScratch1))
		rb.CallN(SymPacked("rt_push"), Imm(tyInt), Var(GlobalVar(gScratch1)))
	case "dup":
		rb.Call1N(SymPacked("rt_word_dup"))
	case "drop":
		rb.Call1N(SymPacked("rt_pop_raw"))
	case "swap":
		rb.Call1N(SymPacked("rt_word_swap"))
	case "over":
		rb.Call1N(SymPacked("rt_word_over"))
	case "print":
		rb.Call1N(SymPacked("rt_print_popped_resolved"))
	case "not":
		rb.Call1N(SymPacked("rt_word_not"))
	case "and":
		rb.Call1N(SymPacked("rt_word_and"))
	case "or":
		rb.Call1N(SymPacked("rt_word_or"))
	case "and_all":
		rb.Call1N(SymPacked("rt_word_and_all"))
	case "or_all":
		rb.Call1N(SymPacked("rt_word_or_all"))
	case "and_n":
		rb.Call1N(SymPacked("rt_word_and_n"))
	case "or_n":
		rb.Call1N(SymPacked("rt_word_or_n"))
	case "+":
		rb.Call1N(SymPacked("rt_word_add"))
	case "-":
		rb.Call1N(SymPacked("rt_word_sub"))
	case "*":
		rb.Call1N(SymPacked("rt_word_mul"))
	case "/":
		rb.Call1N(SymPacked("rt_word_div"))
	case "mod":
		rb.Call1N(SymPacked("rt_word_mod"))
	case "min":
		rb.Call1N(SymPacked("rt_word_min"))
	case "max":
		rb.Call1N(SymPacked("rt_word_max"))
	case "floor":
		rb.Call1N(SymPacked("rt_word_floor"))
	case "abs":
		rb.Call1N(SymPacked("rt_word_abs"))
	case "time_ms":
		rb.Call1N(SymPacked("rt_word_time_ms"))
	case "random":
		rb.Call1N(SymPacked("rt_word_random"))
	case "pick":
		rb.Call1N(SymPacked("rt_word_pick"))
	case "str_concat":
		rb.Call1N(SymPacked("rt_word_str_concat"))
	case "str_contains":
		rb.Call1N(SymPacked("rt_word_str_contains"))
	case "str_len":
		rb.Call1N(SymPacked("rt_word_str_len"))
	case "str_lower":
		rb.Call1N(SymPacked("rt_word_str_lower"))
	case "str_upper":
		rb.Call1N(SymPacked("rt_word_str_upper"))
	case "str_trim":
		rb.Call1N(SymPacked("rt_word_str_trim"))
	case "str_starts_with":
		rb.Call1N(SymPacked("rt_word_str_starts_with"))
	case "str_ends_with":
		rb.Call1N(SymPacked("rt_word_str_ends_with"))
	case "str_split":
		rb.Call1N(SymPacked("rt_word_str_split"))
	case "to_number":
		rb.Call1N(SymPacked("rt_word_to_number"))
	case "=":
		rb.Call1N(SymPacked("rt_word_eq"))
	case "!=":
		rb.Call1N(SymPacked("rt_word_neq"))
	case ">":
		rb.Call1N(SymPacked("rt_word_gt"))
	case "<":
		rb.Call1N(SymPacked("rt_word_lt"))
	case ">=":
		rb.Call1N(SymPacked("rt_word_gte"))
	case "<=":
		rb.Call1N(SymPacked("rt_word_lte"))
	case "player_inventory":
		rb.Call1N(SymPacked("rt_word_inventory_push"))
	case "player_inventory_print":
		rb.Call1N(SymPacked("rt_word_inventory_print"))
	case "ambiguous_objects":
		rb.Call1N(SymPacked("rt_word_ambiguous_objects"))
	case "player_take":
		rb.Call1N(SymPacked("rt_word_take"))
	case "player_drop":
		rb.Call1N(SymPacked("rt_word_drop"))
	case "player_use":
		rb.Call1N(SymPacked("rt_word_use"))
	case "player_has":
		rb.Call1N(SymPacked("rt_word_has"))
	case "player_set":
		rb.Call1N(SymPacked("rt_word_player_set"))
	case "object_move":
		rb.Call1N(SymPacked("rt_word_object_move"))
	case "object_hide":
		rb.Call1N(SymPacked("rt_word_object_hide"))
	case "object_show":
		rb.Call1N(SymPacked("rt_word_object_show"))
	case "object_parent":
		rb.Call1N(SymPacked("rt_word_object_parent"))
	case "object_inside":
		rb.Call1N(SymPacked("rt_word_object_inside"))
	case "object_count":
		rb.Call1N(SymPacked("rt_word_object_count"))
	case "object_children":
		rb.Call1N(SymPacked("rt_word_object_children"))
	case "object_children_print":
		rb.Call1N(SymPacked("rt_word_object_children_print"))
	case "objects_here":
		rb.Call1N(SymPacked("rt_word_objects_here"))
	case "object_moved":
		rb.Call1N(SymPacked("rt_word_object_moved"))
	case "object_describe":
		rb.Call1N(SymPacked("rt_word_object_describe"))
	case "room_name":
		rb.Call1N(SymPacked("rt_word_room_name"))
	case "object_name":
		rb.Call1N(SymPacked("rt_word_object_name"))
	case "current_room_name":
		rb.Call1N(SymPacked("rt_word_current_room_name"))
	case "current_object_name":
		rb.Call1N(SymPacked("rt_word_current_object_name"))
	case "set":
		rb.Call1N(SymPacked("rt_word_set"))
	case "get":
		rb.Call1N(SymPacked("rt_word_get"))
	case "unset":
		rb.Call1N(SymPacked("rt_word_unset"))
	case "exists":
		rb.Call1N(SymPacked("rt_word_exists"))
	case "object_holder":
		rb.Call1N(SymPacked("rt_pop_raw"))
		rb.CallN(SymPacked("rt_push"), Imm(tyStr), Imm(int(c.internValueString(""))))
	case "mud_say", "mud_emote", "mud_broadcast", "mud_whisper", "mud_give", "mud_online", "mud_players_here", "mud_login", "mud_logout", "mud_create_user", "mud_delete_user", "mud_change_username", "mud_change_password":
		c.warnOnce("mud_word_"+word, fmt.Sprintf("MUD word %q is not supported in Z-machine CLI mode", word))
		rb.Call1N(SymPacked("rt_word_unsupported_mud"))
	default:
		curRoomName := ""
		if roomID > 0 && int(roomID) <= len(c.proj.RoomOrder) {
			curRoomName = c.proj.RoomOrder[roomID-1]
		}
		curObjName := ""
		if objNameID > 0 && int(objNameID) < len(c.objNames) {
			curObjName = c.objNames[objNameID]
		}
		if pt, ok := ir.ParseWordCallTarget(word); ok {
			if pt.Kind == ir.WordTargetBare {
				if c.wordReg.HasScoped[pt.WordName] {
					nid := c.wordReg.InternName(pt.WordName)
					rb.CallN(SymPacked("rt_call_bubble_word"), Imm(nid))
					return
				}
				if did := c.wordReg.GlobalDispatch[pt.WordName]; did > 0 {
					rb.CallN(SymPacked("rt_call_dispatch"), Imm(did))
					return
				}
			} else if did := c.wordReg.ResolveTarget(curRoomName, curObjName, pt); did > 0 {
				rb.CallN(SymPacked("rt_call_dispatch"), Imm(did))
				return
			}
			c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found", word))
			errStrID := c.internValueString(fmt.Sprintf("ERROR: Word '%s' not found.", word))
			rb.PrintPAddr(SymPacked(fmt.Sprintf("str_%d", errStrID)))
			rb.NewLine()
			return
		}
		wLower := strings.ToLower(ir.NormalizeNFC(word))
		if c.wordReg.HasScoped[wLower] {
			nid := c.wordReg.InternName(wLower)
			rb.CallN(SymPacked("rt_call_bubble_word"), Imm(nid))
			return
		}
		if did := c.wordReg.GlobalDispatch[wLower]; did > 0 {
			rb.CallN(SymPacked("rt_call_dispatch"), Imm(did))
			return
		}
		c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found in built-ins or ^ definitions", word))
		errStrID := c.internValueString(fmt.Sprintf("ERROR: Word '%s' not found.", word))
		rb.PrintPAddr(SymPacked(fmt.Sprintf("str_%d", errStrID)))
		rb.NewLine()
	}
}

func (c *compiler) emitPushToken(rb *RoutineBuilder, roomID, objNameID uint16, tok string, resolveNow bool) {
	if ir.IsWordRefToken(tok) {
		curRoomName := ""
		if roomID > 0 && int(roomID) <= len(c.proj.RoomOrder) {
			curRoomName = c.proj.RoomOrder[roomID-1]
		}
		curObjName := ""
		if objNameID > 0 && int(objNameID) < len(c.objNames) {
			curObjName = c.objNames[objNameID]
		}
		if pt, ok := ir.ParseWordRefTarget(tok); ok && pt.Kind == ir.WordTargetBare && c.wordReg.HasScoped[pt.WordName] {
			nid := c.wordReg.InternName(pt.WordName)
			rb.CallN(SymPacked("rt_push_bubble_word_ref"), Imm(nid))
			return
		}
		val := c.wordReg.ResolveRefValue(curRoomName, curObjName, tok)
		rb.CallN(SymPacked("rt_push"), Imm(tyWordRef), Imm(int(int16(val))))
		return
	}
	if ir.IsVariableRefToken(tok) || ir.IsTempVariableRefToken(tok) {
		c.emitPushVarRef(rb, roomID, objNameID, tok)
		if resolveNow {
			rb.Call1N(SymPacked("rt_resolve_top"))
		}
		return
	}
	tv := c.parseLiteralTypedVal(tok)
	rb.CallN(SymPacked("rt_push"), Imm(int(tv.ty)), Imm(int(int16(tv.val))))
}

func (c *compiler) emitPushVarRef(rb *RoutineBuilder, roomID, objNameID uint16, tok string) {
	if strings.HasPrefix(tok, "&") {
		slot := c.internTempSlot(tok)
		rb.CallN(SymPacked("rt_push"), Imm(tyTempVarRef), Imm(int(slot)))
		return
	}
	if tok == "$_ai_mode" || tok == "$$_ai_mode" {
		rb.CallN(SymPacked("rt_push"), Imm(tyStr), Imm(int(c.internValueString("off"))))
		return
	}
	if tok == "$_player" || tok == "$$_player" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysPlayer<<12))
		return
	}
	if tok == "$_player_name" || tok == "$$_player_name" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysPlayerName<<12))
		return
	}
	if tok == "$_mud_user" || tok == "$$_mud_user" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysMudUser<<12))
		return
	}
	if tok == "$_mud" || tok == "$_go" || tok == "$_js" || tok == "$_c" || tok == "$_glulx" || tok == "$_php" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysFalseFlag<<12))
		return
	}
	if tok == "$_z" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysZ<<12))
		return
	}
	if tok == "$_room" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysRoom<<12))
		return
	}
	if tok == "$_input" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysInput<<12))
		return
	}
	if tok == "$_object" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysObject<<12))
		return
	}
	if tok == "$_focus" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysFocus<<12))
		return
	}
	if tok == "$_name" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysName<<12))
		return
	}
	if tok == "$_room_name" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysRoomName<<12))
		return
	}
	if tok == "$_object_name" {
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm(sysObjectName<<12))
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
			if !globalOnly && int(roomID) > 0 && int(roomID) <= len(c.proj.RoomOrder) {
				roomName = c.proj.RoomOrder[int(roomID)-1]
			}
			clean := strings.TrimPrefix(strings.TrimPrefix(prefix, "@"), "@")
			name = c.proj.ObjectDisplayNameByName(roomName, clean)
		} else {
			name = c.proj.ObjectDisplayNameByName("", prefix)
		}
		rb.CallN(SymPacked("rt_push"), Imm(tyStr), Imm(int(c.internValueString(name))))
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
		var stateID uint16
		if prefix == "" {
			stateID = 0x0FFF
		} else if strings.HasPrefix(prefix, "@@") {
			stateID = c.internObjState(0, prefix[2:])
		} else if strings.HasPrefix(prefix, "@") {
			stateID = c.internObjState(roomID, prefix[1:])
		} else if strings.HasPrefix(prefix, "#") && strings.Contains(prefix, "@") {
			p := strings.SplitN(prefix, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(p[0][1:])]
			stateID = c.internObjState(rid, p[1])
		}
		rb.CallN(SymPacked("rt_push"), Imm(tySysVar), Imm((sysKind<<12)|int(stateID)))
		return
	}
	if strings.HasPrefix(tok, "$$") {
		slot := c.lookupPersistSlot(0, 0, tok[2:])
		rb.CallN(SymPacked("rt_push"), Imm(tyVarRef), Imm(slot))
		return
	}
	if strings.HasPrefix(tok, "@@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[2:], "$", 2)
		slot := c.lookupPersistSlot(0, c.internObjName(parts[0]), parts[1])
		rb.CallN(SymPacked("rt_push"), Imm(tyVarRef), Imm(slot))
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok, "$", 2)
		path := parts[0]
		vname := parts[1]
		var slot int
		if strings.Contains(path, "@") {
			sp := strings.SplitN(path, "@", 2)
			rid := c.roomIDMap[ir.NormalizeNFC(sp[0][1:])]
			slot = c.lookupPersistSlot(rid, c.internObjName(sp[1]), vname)
		} else {
			rid := c.roomIDMap[ir.NormalizeNFC(path[1:])]
			slot = c.lookupPersistSlot(rid, 0, vname)
		}
		rb.CallN(SymPacked("rt_push"), Imm(tyVarRef), Imm(slot))
		return
	}
	if strings.HasPrefix(tok, "@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[1:], "$", 2)
		refID := c.internObjVarRef(parts[0], parts[1])
		rb.CallN(SymPacked("rt_push"), Imm(tyObjVarRef), Imm(int(refID)))
		return
	}
	// Unqualified $var -> bubble up via runtime dynamic variable resolution (checks cmdVars, loopVars, local, room, global)
	vnID := c.internVarName(tok[1:])
	rb.CallN(SymPacked("rt_push"), Imm(tyDynVarRef), Imm(int(vnID)))
}
