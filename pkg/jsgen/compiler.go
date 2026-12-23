package jsgen

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/web"
)

// CompileOptions configures compiling a .if game directory to ES5 JavaScript.
type CompileOptions struct {
	GameDir    string
	OutputPath string
	HTMLPath   string
	BundleHTML bool
	WarnWriter io.Writer
	Tags       *bool // override $ _tags (default true)
}

// CompileResult describes the generated JavaScript (and optional HTML) output.
type CompileResult struct {
	JSSource   string
	HTMLSource string
	Warnings   []string
	OutputPath string
	HTMLPath   string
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

const (
	opLineStart     = 0
	opText          = 1
	opNewline       = 2
	opPrintPop      = 3
	opLineEnd       = 4
	opClearStack    = 5
	opPushLit       = 6
	opPushRef       = 7
	opResolveTop    = 8
	opWord          = 9
	opJmp           = 10
	opJz            = 11
	opCall          = 12
	opIterEnter     = 13
	opIterNext      = 14
	opIterPop       = 15
	opChoice        = 16
	opFlow          = 17
	opFlowCheck     = 18
	opErr           = 19
	opGuardNot      = 20
	opGuardReq      = 21
	opCallDispatch  = 22
	opCallBubble    = 23
	opPushBubbleRef = 24
	opBlockOpen     = 25
	opBlockClose    = 26
	opBlockUnwind   = 27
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

type objStateKey struct {
	roomID    int
	objNameID int
}

type patItem struct {
	kind int // 0=wordID, 1=<word$varNameID>, 2=<number$varNameID>, 3=<object$varNameID>, 4=<text$varNameID>
	val  int
}

type jsCmd struct {
	patStart  int
	patLen    int
	guardFn   int
	bodyFn    int
	roomID    int
	objNameID int
}

type jsObj struct {
	nameID      int
	nameWordID  int
	stateID     int
	roomID      int
	descFn      int
	guardFn     int
	parentObjID int
	mandStart   int
	mandCount   int
	optStart    int
	optCount    int
	cmdStart    int
	cmdCount    int
}

type jsTempSeed struct {
	slot int
	val  jsLiteralVal
}

type jsRoom struct {
	id        int
	name      string
	label     string
	enterFn   int
	exitFn    int
	descFn    int
	seedTemps []jsTempSeed
	objStart  int
	objCount  int
	cmdStart  int
	cmdCount  int
}

type jsChoiceOpt struct {
	header  string
	key     string
	value   string
	autoNum bool
	full    string
	desc    string
	condFn  int
	bodyFn  int
}

type jsChoice struct {
	prompt  string
	options []jsChoiceOpt
}

type jsLiteralVal struct {
	ty  int
	num float64
	id  int
	str string
}

type loopCtx struct {
	isIter       bool
	contPC       int
	breakPatches []patchRef
	contPatches  []patchRef
}

type patchRef struct {
	insIdx int
	argIdx int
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
	persistInit  []jsLiteralVal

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
	rooms     []jsRoom

	objs           []jsObj
	roomObjIndices []int
	cmds           []jsCmd
	patterns       []patItem
	wordIDList     []int
	globalCmdStart int
	globalCmdCount int

	customWordFns map[string]int
	wordReg       *ir.WordRegistry
	wordBodyFns   []int // 1-indexed via wordBodyFns[bodyID-1]
	callbackFns   map[string]int
	msgFns        map[string]int
	choices       []jsChoice

	funcs [][][]any
}

// Compile transpiles a .if project directory into a standalone ES5 UMD JavaScript file
// and optionally generates an HTML player sharing pkg/web's unified shell.
func Compile(opts CompileOptions) (*CompileResult, error) {
	if opts.GameDir == "" {
		opts.GameDir = "data"
	}
	tags := true
	// Preload without protocol to resolve config first, then reload with the
	// effective KeepProtocol setting.
	projCfg, err := ir.LoadProject(opts.GameDir)
	if err != nil {
		return nil, err
	}
	tags = projCfg.TagsEnabled()
	if opts.Tags != nil {
		tags = *opts.Tags
	}
	proj, err := ir.LoadProjectWithOptions(opts.GameDir, ir.LoadOptions{KeepProtocol: tags})
	if err != nil {
		return nil, err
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
		customWordFns: make(map[string]int),
		wordReg:       ir.BuildWordRegistry(proj),
		callbackFns:   make(map[string]int),
		msgFns:        make(map[string]int),
	}

	for _, w := range ir.ValidateForTarget(proj, ir.CapsJSGen) {
		msg := strings.TrimRight(strings.TrimPrefix(ir.FormatWarnings(proj, []ir.TargetWarning{w}), "[warning] "), "\n")
		c.warnOnce(w.Key, msg)
	}

	c.collectAll()
	c.compileRoutines()
	jsSrc := c.renderJS(opts.GameDir)

	if opts.WarnWriter != nil {
		for _, w := range c.warnings {
			fmt.Fprintf(opts.WarnWriter, "warning: %s\n", w)
		}
	}

	if opts.OutputPath != "" {
		dir := filepath.Dir(opts.OutputPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, err
			}
		}
		if err := os.WriteFile(opts.OutputPath, []byte(jsSrc), 0644); err != nil {
			return nil, err
		}
	}

	var htmlSrc string
	if opts.HTMLPath != "" {
		var err error
		htmlSrc, err = buildHTMLPlayer(jsSrc, opts, ir.EffectiveGameID(c.proj))
		if err != nil {
			return nil, err
		}
		dir := filepath.Dir(opts.HTMLPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, err
			}
		}
		if err := os.WriteFile(opts.HTMLPath, []byte(htmlSrc), 0644); err != nil {
			return nil, err
		}
	}

	return &CompileResult{
		JSSource:   jsSrc,
		HTMLSource: htmlSrc,
		Warnings:   c.warnings,
		OutputPath: opts.OutputPath,
		HTMLPath:   opts.HTMLPath,
		NumRooms:   len(c.rooms),
		NumObjects: len(c.objs),
	}, nil
}

func buildHTMLPlayer(jsSrc string, opts CompileOptions, gameID string) (string, error) {
	shellHTML, err := web.ReadShellHTML()
	if err != nil {
		return "", fmt.Errorf("read shell html: %w", err)
	}
	shellJS, err := web.ReadShellJS()
	if err != nil {
		return "", fmt.Errorf("read shell js: %w", err)
	}

	var scripts strings.Builder
	if gameID != "" {
		scripts.WriteString("<script>window.IF_GAME_ID = \"" + htmlAttrEscape(gameID) + "\";</script>\n    ")
	}
	if opts.BundleHTML || opts.OutputPath == "" {
		scripts.WriteString("<script>\n")
		scripts.WriteString(escapeInlineScript(jsSrc))
		scripts.WriteString("\n    </script>\n    ")
	} else {
		relJS := opts.OutputPath
		if r, err := filepath.Rel(filepath.Dir(opts.HTMLPath), opts.OutputPath); err == nil {
			relJS = filepath.ToSlash(r)
		}
		scripts.WriteString(`<script src="` + htmlAttrEscape(relJS) + `"></script>` + "\n    ")
	}
	scripts.WriteString("<script>\n")
	scripts.WriteString(escapeInlineScript(shellJS))
	scripts.WriteString("\n    </script>")

	const oldScriptTag = `<script src="if.js"></script>`
	if strings.Contains(shellHTML, oldScriptTag) {
		return strings.Replace(shellHTML, oldScriptTag, scripts.String(), 1), nil
	}
	if idx := strings.LastIndex(strings.ToLower(shellHTML), "</body>"); idx >= 0 {
		return shellHTML[:idx] + "    " + scripts.String() + "\n" + shellHTML[idx:], nil
	}
	return shellHTML + "\n" + scripts.String() + "\n", nil
}

func escapeInlineScript(s string) string {
	// Prevent any literal "</script" inside game strings from closing the HTML <script> element.
	var b strings.Builder
	b.Grow(len(s))
	lower := strings.ToLower(s)
	i := 0
	for {
		idx := strings.Index(lower[i:], "</script")
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+idx])
		b.WriteString(`<` + `\/script`)
		i += idx + len("</script")
	}
	return b.String()
}

func htmlAttrEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func computeGameID(gameDir string, proj *ir.GameProject) string {
	_ = gameDir
	return ir.EffectiveGameID(proj)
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
	c.persistInit = append(c.persistInit, jsLiteralVal{ty: tyUnset})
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
	id := len(c.objStates)
	c.objStateMap[key] = id
	c.objStates = append(c.objStates, objStateSpec{
		roomID:    roomID,
		objNameID: oid,
		display:   cleanDisplay,
		label:     c.proj.ObjectDisplayNameByName(roomName, cleanDisplay),
	})
	return id
}

func (c *compiler) parseLiteral(raw string) jsLiteralVal {
	if raw == "ERROR" {
		return jsLiteralVal{ty: tyError}
	}
	if raw == "true" {
		return jsLiteralVal{ty: tyBool, id: 1}
	}
	if raw == "false" {
		return jsLiteralVal{ty: tyBool, id: 0}
	}
	if fv, err := strconv.ParseFloat(raw, 64); err == nil {
		return jsLiteralVal{ty: tyNum, num: fv}
	}
	if ir.IsWordRefToken(raw) {
		val := c.wordReg.ResolveRefValue("", "", raw)
		return jsLiteralVal{ty: tyWordRef, id: val}
	}
	if strings.HasPrefix(raw, "#") && !strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		rName := ir.NormalizeNFC(strings.TrimPrefix(raw, "#"))
		if strings.EqualFold(rName, "_hidden") {
			return jsLiteralVal{ty: tyRoom, id: -2, str: "#_hidden"}
		}
		if rid, ok := c.roomIDMap[rName]; ok {
			return jsLiteralVal{ty: tyRoom, id: rid, str: "#" + rName}
		}
		return jsLiteralVal{ty: tyStr, str: raw}
	}
	if strings.HasPrefix(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "^") {
		oid := c.internObjName(raw)
		return jsLiteralVal{ty: tyObj, id: oid, str: "@" + strings.TrimPrefix(raw, "@")}
	}
	if strings.HasPrefix(raw, "#") && strings.Contains(raw, "@") && !strings.Contains(raw, "$") && !strings.Contains(raw, "!") && !strings.Contains(raw, "^") {
		parts := strings.SplitN(raw, "@", 2)
		oid := c.internObjName(parts[1])
		return jsLiteralVal{ty: tyObj, id: oid, str: "@" + strings.TrimPrefix(parts[1], "@")}
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return jsLiteralVal{ty: tyStr, str: unq}
	}
	return jsLiteralVal{ty: tyStr, str: raw}
}

func (c *compiler) collectAll() {
	for _, rName := range c.proj.RoomOrder {
		rid := len(c.rooms) + 1
		c.roomIDMap[rName] = rid
		c.rooms = append(c.rooms, jsRoom{
			id:      rid,
			name:    rName,
			label:   c.proj.RoomDisplayName(rName),
			enterFn: -1,
			exitFn:  -1,
			descFn:  -1,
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
		c.persistInit[slot] = jsLiteralVal{ty: tyStr, str: d.Value}
	}
	for k, v := range c.proj.GlobalVars {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = c.parseLiteral(v)
	}
	for k, v := range c.proj.Config {
		slot := c.internPersistSlot(0, 0, k)
		c.persistInit[slot] = jsLiteralVal{ty: tyStr, str: v}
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

	// Deterministic display-name sort order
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
					c.objs[idx].parentObjID = pIdx
				}
			}
		}
	}

	for idx, rName := range c.proj.RoomOrder {
		rid := idx + 1
		r := c.proj.Rooms[rName]

		if len(r.OnEnter) > 0 {
			c.rooms[idx].enterFn = c.compileFunction(rid, 0, r.OnEnter)
		}
		if len(r.OnExit) > 0 {
			c.rooms[idx].exitFn = c.compileFunction(rid, 0, r.OnExit)
		}
		c.rooms[idx].descFn = c.compileFunction(rid, 0, r.Body)

		for k, v := range r.TempVariables {
			c.rooms[idx].seedTemps = append(c.rooms[idx].seedTemps, jsTempSeed{
				slot: c.internTempSlot(k),
				val:  c.parseLiteral(v),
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
						c.rooms[idx].seedTemps = append(c.rooms[idx].seedTemps, jsTempSeed{
							slot: c.internTempSlot(k),
							val:  c.parseLiteral(v),
						})
					}
				}
			}
			for k, v := range obj.TempVariables {
				c.rooms[idx].seedTemps = append(c.rooms[idx].seedTemps, jsTempSeed{
					slot: c.internTempSlot(k),
					val:  c.parseLiteral(v),
				})
			}
		}

		c.rooms[idx].objStart = len(c.roomObjIndices)
		for i := range r.Objects {
			obj := &r.Objects[i]
			entries := c.expandObjectAlts(rid, obj)
			for _, jo := range entries {
				if obj.Parent != "" {
					if pIdx, ok := c.globalObjMap[strings.ToLower(obj.Parent)]; ok {
						jo.parentObjID = pIdx
					}
				}
				oidx := len(c.objs)
				c.objs = append(c.objs, jo)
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
func (c *compiler) expandObjectAlts(roomID int, obj *ir.ObjectDef) []jsObj {
	base := c.compileObject(roomID, obj)
	if len(obj.Alts) <= 1 {
		return []jsObj{base}
	}
	ci := obj.CanonAlt
	if ci < 0 || ci >= len(obj.Alts) {
		ci = 0
	}
	entries := make([]jsObj, len(obj.Alts))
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

func (c *compiler) compileObject(roomID int, obj *ir.ObjectDef) jsObj {
	oid := c.internObjName(obj.Name)
	stateID := c.internObjState(roomID, obj.Name)

	descFn := -1
	if len(obj.Body) > 0 {
		descFn = c.compileFunction(roomID, oid, obj.Body)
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

	return jsObj{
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
	bodyFn := c.compileFunction(roomID, objNameID, cmd.Body)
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
		c.cmds = append(c.cmds, jsCmd{
			patStart:  patStart,
			patLen:    len(c.patterns) - patStart,
			guardFn:   guardFn,
			bodyFn:    bodyFn,
			roomID:    roomID,
			objNameID: objNameID,
		})
	}
}

type fnBuilder struct {
	c         *compiler
	ins       [][]any
	loopStack []*loopCtx
}

func (b *fnBuilder) emit(args ...any) int {
	idx := len(b.ins)
	b.ins = append(b.ins, args)
	return idx
}

func (c *compiler) compileGuards(roomID, objNameID int, guards []ir.GuardBranch) int {
	if len(guards) == 0 {
		return -1
	}
	id := c.allocFunc()
	b := &fnBuilder{c: c, ins: [][]any{}}
	for _, g := range guards {
		for _, pf := range g.PriorFalse {
			b.emit(opClearStack)
			b.emitTokens(roomID, objNameID, pf)
			b.emit(opGuardNot)
		}
		if g.Cond != nil {
			b.emit(opClearStack)
			b.emitTokens(roomID, objNameID, g.Cond)
			b.emit(opGuardReq)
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
	b := &fnBuilder{c: c, ins: [][]any{}}
	b.emitNodes(roomID, objNameID, nodes)
	c.funcs[id] = b.ins
}

func (b *fnBuilder) emitFlowCheck() {
	if len(b.loopStack) > 0 {
		top := b.loopStack[len(b.loopStack)-1]
		idx := b.emit(opFlowCheck, -1, -1, top.isIter)
		top.breakPatches = append(top.breakPatches, patchRef{insIdx: idx, argIdx: 1})
		if top.isIter {
			top.contPatches = append(top.contPatches, patchRef{insIdx: idx, argIdx: 2})
		} else {
			b.ins[idx][2] = top.contPC
		}
	} else {
		b.emit(opFlowCheck, -1, -1, false)
	}
}

func (b *fnBuilder) emitNodes(roomID, objNameID int, nodes []ir.Node) {
	for _, n := range nodes {
		switch x := n.(type) {
		case ir.TextNode:
			b.emit(opLineStart)
			for _, p := range x.Parts {
				switch p.Kind {
				case ir.TextLit:
					b.emit(opText, p.Value)
				case ir.TextNewline:
					b.emit(opNewline, p.Count)
				case ir.TextVar:
					b.emitPushVarRef(roomID, objNameID, p.Value)
					b.emit(opPrintPop)
				case ir.TextStylePart:
					if b.c.tags {
						b.emit(opText, p.Value)
					}
				}
			}
			b.emit(opLineEnd, x.SuppressNewline)

		case ir.ScriptNode:
			if x.ClearStack {
				b.emit(opClearStack)
			}
			b.emitTokens(roomID, objNameID, x.Tokens)

		case ir.VarDefNode:
			if strings.EqualFold(x.Name, "_location") {
				continue
			}
			b.emitPushToken(roomID, objNameID, x.Value, false)
			b.emitPushVarRef(roomID, objNameID, "$"+x.Name)
			b.emit(opWord, "set")

		case ir.TempVarDefNode:
			b.emitPushToken(roomID, objNameID, x.Value, true)
			b.emitPushVarRef(roomID, objNameID, "&"+x.Name)
			b.emit(opWord, "set")

		case ir.IfChainNode:
			var endJumps []int
			for idx, br := range x.Branches {
				if br.CondTokens == nil {
					b.emitNodes(roomID, objNameID, br.Body)
					break
				}
				b.emit(opClearStack)
				b.emitTokens(roomID, objNameID, br.CondTokens)
				jzIdx := b.emit(opJz, -1)
				b.emitNodes(roomID, objNameID, br.Body)
				if idx+1 < len(x.Branches) {
					endJumps = append(endJumps, b.emit(opJmp, -1))
				}
				b.ins[jzIdx][1] = len(b.ins)
			}
			endPC := len(b.ins)
			for _, ji := range endJumps {
				b.ins[ji][1] = endPC
			}

		case ir.WhileNode:
			topPC := len(b.ins)
			ctx := &loopCtx{isIter: false, contPC: topPC}
			b.loopStack = append(b.loopStack, ctx)
			b.emit(opClearStack)
			b.emitTokens(roomID, objNameID, x.CondTokens)
			jzIdx := b.emit(opJz, -1)
			b.emitNodes(roomID, objNameID, x.Body)
			b.emit(opJmp, topPC)
			endPC := len(b.ins)
			b.ins[jzIdx][1] = endPC
			for _, p := range ctx.breakPatches {
				b.ins[p.insIdx][p.argIdx] = endPC
			}
			b.loopStack = b.loopStack[:len(b.loopStack)-1]

		case ir.IterLoopNode:
			vID := b.c.internVarName(x.VarName)
			b.emit(opClearStack)
			b.emitTokens(roomID, objNameID, x.ExprTokens)
			enterIdx := b.emit(opIterEnter, vID, -1)
			topPC := len(b.ins)
			ctx := &loopCtx{isIter: true}
			b.loopStack = append(b.loopStack, ctx)
			b.emitNodes(roomID, objNameID, x.Body)
			contPC := len(b.ins)
			b.emit(opIterNext, topPC)
			endPC := len(b.ins)
			b.ins[enterIdx][2] = endPC
			for _, p := range ctx.breakPatches {
				b.ins[p.insIdx][p.argIdx] = endPC
			}
			for _, p := range ctx.contPatches {
				b.ins[p.insIdx][p.argIdx] = contPC
			}
			b.loopStack = b.loopStack[:len(b.loopStack)-1]

		case ir.InputNode:
			if x.Prompt != nil {
				b.emitNodes(roomID, objNameID, []ir.Node{*x.Prompt})
			}
			b.emit(opClearStack)
			switch x.Spec.Type {
			case "text":
				b.emit(opWord, "input")
			case "word":
				b.emit(opWord, "input_word")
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
				b.emit(opWord, "input_number")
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
				b.emit(opWord, "input_float")
			case "password":
				b.emit(opWord, "input_password")
			default:
				b.emit(opWord, "input")
			}
			b.emitPushVarRef(roomID, objNameID, x.Spec.VarRef)
			b.emit(opWord, "set")

		case ir.ChoiceNode:
			ch := jsChoice{prompt: x.Prompt}
			for _, opt := range x.Options {
				condFn := -1
				if len(opt.CondTokens) > 0 {
					condFn = b.c.allocFunc()
					cb := &fnBuilder{c: b.c, ins: [][]any{}}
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
				ch.options = append(ch.options, jsChoiceOpt{
					header:  hdr,
					key:     key,
					value:   val,
					autoNum: opt.AutoNum,
					full:    full,
					desc:    strings.ToLower(opt.Description),
					condFn:  condFn,
					bodyFn:  bodyFn,
				})
			}
			chIdx := len(b.c.choices)
			b.c.choices = append(b.c.choices, ch)
			b.emit(opChoice, chIdx)
			b.emitFlowCheck()
		}
	}
}

func (b *fnBuilder) emitTokens(roomID, objNameID int, tokens []string) {
	blockDepth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		word := tokens[i]
		if word == ")" {
			b.emit(opBlockOpen)
			blockDepth++
			continue
		}
		if word == "(" {
			b.emit(opBlockClose)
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
					b.emit(opPushLit, tyNum, float64(seq[k]), 0, "")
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
		b.emit(opClearStack)
	case "break":
		if blockDepth > 0 {
			b.emit(opBlockUnwind, blockDepth)
		}
		if len(b.loopStack) > 0 {
			top := b.loopStack[len(b.loopStack)-1]
			if top.isIter {
				b.emit(opIterPop)
			}
			j := b.emit(opJmp, -1)
			top.breakPatches = append(top.breakPatches, patchRef{insIdx: j, argIdx: 1})
		} else {
			b.emit(opFlow, 1)
		}
	case "continue":
		if blockDepth > 0 {
			b.emit(opBlockUnwind, blockDepth)
		}
		if len(b.loopStack) > 0 {
			top := b.loopStack[len(b.loopStack)-1]
			if top.isIter {
				j := b.emit(opJmp, -1)
				top.contPatches = append(top.contPatches, patchRef{insIdx: j, argIdx: 1})
			} else {
				b.emit(opJmp, top.contPC)
			}
		} else {
			b.emit(opFlow, 2)
		}
	case "return":
		if blockDepth > 0 {
			b.emit(opBlockUnwind, blockDepth)
		}
		b.emit(opFlow, 3)
	case "goto", "look", "reset", "quit", "save", "load",
		"stack", "stack_size", "dup", "drop", "swap", "over", "print",
		"not", "and", "or", "and_all", "or_all", "and_n", "or_n",
		"+", "-", "*", "/", "mod", "min", "max", "floor", "abs", "time_ms", "random", "pick",
		"str_concat", "str_contains", "str_len", "str_lower", "str_upper",
		"str_trim", "str_starts_with", "str_ends_with", "str_split", "to_number",
		"=", "!=", ">", "<", ">=", "<=",
		"player_inventory", "player_inventory_print", "ambiguous_objects", "player_take", "player_drop", "player_use", "player_has",
		"object_move", "object_hide", "object_show",
		"object_parent", "object_inside", "object_count", "object_children", "object_children_print",
		"object_moved", "object_describe",
		"objects_here",
		"room_name", "object_name", "current_room_name", "current_object_name",
		"set", "get", "unset", "exists", "call", "word_of":
		b.emit(opWord, word)
	case "mud_say", "mud_emote", "mud_whisper", "mud_give", "mud_online",
		"mud_login", "mud_logout", "mud_create_user", "mud_delete_user",
		"mud_change_username", "mud_change_password":
		b.c.warnOnce("mud_word_"+word, fmt.Sprintf("MUD word %q is not supported in JS mode", word))
		b.emit(opWord, "mud_unsupported")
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
					b.emit(opCallBubble, nid)
					return
				}
				if did := b.c.wordReg.GlobalDispatch[pt.WordName]; did > 0 {
					b.emit(opCallDispatch, did)
					return
				}
			} else if did := b.c.wordReg.ResolveTarget(curRoomName, curObjName, pt); did > 0 {
				b.emit(opCallDispatch, did)
				return
			}
			b.c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found", word))
			b.emit(opErr, fmt.Sprintf("ERROR: Word '%s' not found.", word))
			return
		}
		wLower := strings.ToLower(ir.NormalizeNFC(word))
		if b.c.wordReg.HasScoped[wLower] {
			nid := b.c.wordReg.InternName(wLower)
			b.emit(opCallBubble, nid)
			return
		}
		if did := b.c.wordReg.GlobalDispatch[wLower]; did > 0 {
			b.emit(opCallDispatch, did)
			return
		}
		b.c.warnOnce("unknown_word_"+word, fmt.Sprintf("word %q not found in built-ins or ^ definitions", word))
		b.emit(opErr, fmt.Sprintf("ERROR: Word '%s' not found.", word))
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
			b.emit(opPushBubbleRef, nid)
			return
		}
		val := b.c.wordReg.ResolveRefValue(curRoomName, curObjName, tok)
		b.emit(opPushLit, tyWordRef, 0, val, "")
		return
	}
	if ir.IsVariableRefToken(tok) || ir.IsTempVariableRefToken(tok) {
		b.emitPushVarRef(roomID, objNameID, tok)
		if resolveNow {
			b.emit(opResolveTop)
		}
		return
	}
	lv := b.c.parseLiteral(tok)
	b.emit(opPushLit, lv.ty, lv.num, lv.id, lv.str)
}

func (b *fnBuilder) emitPushVarRef(roomID, objNameID int, tok string) {
	if strings.HasPrefix(tok, "&") {
		slot := b.c.internTempSlot(tok)
		b.emit(opPushRef, tyTempVarRef, slot)
		return
	}
	if tok == "$_ai_mode" || tok == "$$_ai_mode" {
		b.emit(opPushLit, tyStr, float64(0), 0, "off")
		return
	}
	if tok == "$_mud" {
		b.emit(opPushRef, tySysVar, sysMud<<16)
		return
	}
	if tok == "$_go" {
		b.emit(opPushRef, tySysVar, sysGo<<16)
		return
	}
	if tok == "$_js" {
		b.emit(opPushRef, tySysVar, sysJS<<16)
		return
	}
	if tok == "$_c" {
		b.emit(opPushRef, tySysVar, sysC<<16)
		return
	}
	if tok == "$_z" {
		b.emit(opPushRef, tySysVar, sysZ<<16)
		return
	}
	if tok == "$_glulx" {
		b.emit(opPushRef, tySysVar, sysGlulx<<16)
		return
	}
	if tok == "$_room" {
		b.emit(opPushRef, tySysVar, sysRoom<<16)
		return
	}
	if tok == "$_input" {
		b.emit(opPushRef, tySysVar, sysInput<<16)
		return
	}
	if tok == "$_object" {
		b.emit(opPushRef, tySysVar, sysObject<<16)
		return
	}
	if tok == "$_focus" {
		b.emit(opPushRef, tySysVar, sysFocus<<16)
		return
	}
	if tok == "$_name" {
		b.emit(opPushRef, tySysVar, sysName<<16)
		return
	}
	if tok == "$_room_name" {
		b.emit(opPushRef, tySysVar, sysRoomName<<16)
		return
	}
	if tok == "$_object_name" {
		b.emit(opPushRef, tySysVar, sysObjectName<<16)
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
		b.emit(opPushLit, tyStr, float64(0), 0, name)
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
			stateID = b.c.internObjState(0, prefix[2:])
		} else if strings.HasPrefix(prefix, "@") {
			stateID = b.c.internObjState(roomID, prefix[1:])
		} else if strings.HasPrefix(prefix, "#") && strings.Contains(prefix, "@") {
			p := strings.SplitN(prefix, "@", 2)
			rid := b.c.roomIDMap[ir.NormalizeNFC(p[0][1:])]
			stateID = b.c.internObjState(rid, p[1])
		}
		b.emit(opPushRef, tySysVar, (sysKind<<16)|stateID)
		return
	}
	if strings.HasPrefix(tok, "$$") {
		slot := b.c.internPersistSlot(0, 0, tok[2:])
		b.emit(opPushRef, tyVarRef, slot)
		return
	}
	if strings.HasPrefix(tok, "@@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[2:], "$", 2)
		slot := b.c.internPersistSlot(0, b.c.internObjName(parts[0]), parts[1])
		b.emit(opPushRef, tyVarRef, slot)
		return
	}
	if strings.HasPrefix(tok, "#") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok, "$", 2)
		path, vname := parts[0], parts[1]
		var slot int
		if strings.Contains(path, "@") {
			sp := strings.SplitN(path, "@", 2)
			rid := b.c.roomIDMap[ir.NormalizeNFC(sp[0][1:])]
			slot = b.c.internPersistSlot(rid, b.c.internObjName(sp[1]), vname)
		} else {
			rid := b.c.roomIDMap[ir.NormalizeNFC(path[1:])]
			slot = b.c.internPersistSlot(rid, 0, vname)
		}
		b.emit(opPushRef, tyVarRef, slot)
		return
	}
	if strings.HasPrefix(tok, "@") && strings.Contains(tok, "$") {
		parts := strings.SplitN(tok[1:], "$", 2)
		refID := b.c.internObjVarRef(parts[0], parts[1])
		b.emit(opPushRef, tyObjVarRef, refID)
		return
	}
	vnID := b.c.internVarName(tok[1:])
	b.emit(opPushRef, tyDynVarRef, vnID)
}
