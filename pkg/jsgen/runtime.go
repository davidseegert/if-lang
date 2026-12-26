package jsgen

import (
	"encoding/json"
	"strings"

	"github.com/davidseegert/if-lang/pkg/bytecode"
)

type jsPhraseAliasPayload struct {
	Pattern   []int `json:"pat"`
	Canonical []int `json:"canon"`
}

type jsSplitAliasPayload struct {
	First     int   `json:"first"`
	Last      int   `json:"last"`
	Canonical []int `json:"canon"`
}

type jsDataPayload struct {
	ID                     string                 `json:"id"`
	Language               string                 `json:"language"`
	StartRoomID            int                    `json:"startRoomId"`
	PlayerStateID          int                    `json:"playerStateId"`
	RoomCanonID            int                    `json:"roomCanonId"`
	ImplicitParentID       int                    `json:"implicitParentId"`
	HasEmptyCfg            bool                   `json:"hasEmptyCfg"`
	HasIgnore              bool                   `json:"hasIgnore"`
	DescribeRoomObjects    bool                   `json:"describeRoomObjects"`
	DescribeDroppedObjects bool                   `json:"describeDroppedObjects"`
	Cfg                    jsCfgPayload           `json:"cfg"`
	MsgFns                 map[string]int         `json:"msgFns"`
	TempSlotCmd            int                    `json:"tempSlotCmd"`
	TempSlotObj            int                    `json:"tempSlotObj"`
	TempSlotObjs           int                    `json:"tempSlotObjs"`
	PersistCount           int                    `json:"persistCount"`
	PersistRoom            []int                  `json:"persistRoom"`
	PersistObj             []int                  `json:"persistObj"`
	PersistName            []int                  `json:"persistName"`
	PersistInit            []jsLitPayload         `json:"persistInit"`
	ObjVarRefs             [][]int                `json:"objVarRefs"`
	TempCount              int                    `json:"tempCount"`
	VarNameCount           int                    `json:"varNameCount"`
	Words                  []string               `json:"words"`
	WordCanon              []int                  `json:"wordCanon"`
	WordIgnore             []int                  `json:"wordIgnore"`
	WordIsObjCmd           []int                  `json:"wordIsObjCmd"`
	PhraseAliases          []jsPhraseAliasPayload `json:"phraseAliases"`
	SplitAliases           []jsSplitAliasPayload  `json:"splitAliases"`
	WordIDList             []int                  `json:"wordIdList"`
	ObjStateRoom           []int                  `json:"objStateRoom"`
	ObjStateName           []int                  `json:"objStateName"`
	ObjStateDisp           []string               `json:"objStateDisp"`
	ObjStateLabel          []string               `json:"objStateLabel"`
	ObjStateInit           []int                  `json:"objStateInit"`
	ObjStateSort           []int                  `json:"objStateSort"`
	VarOpenID              int                    `json:"varOpenId"`
	VarSysOpenID           int                    `json:"varSysOpenId"`
	RoomObjList            []int                  `json:"roomObjList"`
	Patterns               [][]int                `json:"patterns"`
	Cmds                   [][]int                `json:"cmds"`
	GlobalCmdStart         int                    `json:"globalCmdStart"`
	GlobalCmdCount         int                    `json:"globalCmdCount"`
	Objs                   [][]int                `json:"objs"`
	Rooms                  []jsRoomPayload        `json:"rooms"`
	Choices                []jsChoiceData         `json:"choices"`
	Callbacks              map[string]int         `json:"callbacks"`
	WordParams             [][]int                `json:"wordParams"`
	WordDispatches         [][]int                `json:"wordDispatches"`
	Funcs                  [][][]any              `json:"funcs"`
}

type jsCfgPayload struct {
	Prompt string `json:"prompt"`
}

type jsLitPayload struct {
	S  int     `json:"s"` // Persist slot index
	Ty int     `json:"t"`
	N  float64 `json:"n,omitempty"`
	I  int     `json:"i,omitempty"`
	V  string  `json:"v,omitempty"`
}

type jsTempSeedPayload struct {
	S  int     `json:"s"`
	Ty int     `json:"t"`
	N  float64 `json:"n,omitempty"`
	I  int     `json:"i,omitempty"`
	V  string  `json:"v,omitempty"`
}

type jsRoomPayload struct {
	Name      string              `json:"name"`
	NameRef   string              `json:"nameRef"`
	Label     string              `json:"label"`
	EnterFn   int                 `json:"enterFn"`
	ExitFn    int                 `json:"exitFn"`
	DescFn    int                 `json:"descFn"`
	SeedTemps []jsTempSeedPayload `json:"seedTemps,omitempty"`
	ObjStart  int                 `json:"objStart"`
	ObjCount  int                 `json:"objCount"`
	CmdStart  int                 `json:"cmdStart"`
	CmdCount  int                 `json:"cmdCount"`
}

type jsChoiceOptData struct {
	Header  string `json:"header"`
	Key     string `json:"key"`
	Value   string `json:"value,omitempty"`
	AutoNum bool   `json:"autoNum,omitempty"`
	Full    string `json:"full"`
	Desc    string `json:"desc"`
	CondFn  int    `json:"condFn"`
	BodyFn  int    `json:"bodyFn"`
}

type jsChoiceData struct {
	Prompt  string            `json:"prompt"`
	Options []jsChoiceOptData `json:"options"`
}

func renderJS(prog *bytecode.Program) string {
	pRoom := make([]int, len(prog.PersistSpecs))
	pObj := make([]int, len(prog.PersistSpecs))
	pName := make([]int, len(prog.PersistSpecs))
	for i, sp := range prog.PersistSpecs {
		pRoom[i] = sp.RoomID
		pObj[i] = sp.ObjNameID
		pName[i] = sp.VarNameID
	}

	var pInit []jsLitPayload
	for i, lv := range prog.PersistInit {
		if lv.Ty != bytecode.TyUnset {
			pInit = append(pInit, jsLitPayload{
				S:  i,
				Ty: lv.Ty,
				N:  lv.Num,
				I:  lv.ID,
				V:  lv.Str,
			})
		}
	}

	osRoom := make([]int, len(prog.ObjStates))
	osName := make([]int, len(prog.ObjStates))
	osDisp := make([]string, len(prog.ObjStates))
	osLabel := make([]string, len(prog.ObjStates))
	osInit := make([]int, len(prog.ObjStates))
	for i, os := range prog.ObjStates {
		osRoom[i] = os.RoomID
		osName[i] = os.ObjNameID
		osDisp[i] = os.Display
		osLabel[i] = os.Label
		osInit[i] = os.InitLoc
	}
	osSort := make([]int, len(prog.ObjStateSort))
	copy(osSort, prog.ObjStateSort)

	pats := make([][]int, len(prog.Patterns))
	for i, p := range prog.Patterns {
		pats[i] = []int{p.Kind, p.Val}
	}

	cmds := make([][]int, len(prog.Cmds))
	for i, cm := range prog.Cmds {
		cmds[i] = []int{cm.PatStart, cm.PatLen, cm.GuardFn, cm.BodyFn, cm.RoomID, cm.ObjNameID}
	}

	objs := make([][]int, len(prog.Objs))
	for i, o := range prog.Objs {
		objs[i] = []int{
			o.NameID, o.NameWordID, o.StateID, o.DescFn, o.GuardFn, o.ParentObjID,
			o.MandStart, o.MandCount, o.OptStart, o.OptCount, o.CmdStart, o.CmdCount,
			o.RoomID,
		}
	}

	objVarRefs := make([][]int, len(prog.ObjVarRefs))
	for i, r := range prog.ObjVarRefs {
		objVarRefs[i] = []int{r.ObjNameID, r.VarNameID}
	}

	rooms := make([]jsRoomPayload, len(prog.Rooms)+1)
	rooms[0] = jsRoomPayload{EnterFn: -1, ExitFn: -1, DescFn: -1}
	for i, rm := range prog.Rooms {
		var seeds []jsTempSeedPayload
		for _, st := range rm.SeedTemps {
			seeds = append(seeds, jsTempSeedPayload{
				S:  st.Slot,
				Ty: st.Val.Ty,
				N:  st.Val.Num,
				I:  st.Val.ID,
				V:  st.Val.Str,
			})
		}
		rooms[i+1] = jsRoomPayload{
			Name:      rm.Name,
			NameRef:   "#" + rm.Name,
			Label:     rm.Label,
			EnterFn:   rm.EnterFn,
			ExitFn:    rm.ExitFn,
			DescFn:    rm.DescFn,
			SeedTemps: seeds,
			ObjStart:  rm.ObjStart,
			ObjCount:  rm.ObjCount,
			CmdStart:  rm.CmdStart,
			CmdCount:  rm.CmdCount,
		}
	}

	choices := make([]jsChoiceData, len(prog.Choices))
	for i, ch := range prog.Choices {
		opts := make([]jsChoiceOptData, len(ch.Options))
		for j, o := range ch.Options {
			opts[j] = jsChoiceOptData{
				Header:  o.Header,
				Key:     o.Key,
				Value:   o.Value,
				AutoNum: o.AutoNum,
				Full:    o.Full,
				Desc:    o.Desc,
				CondFn:  o.CondFn,
				BodyFn:  o.BodyFn,
			}
		}
		choices[i] = jsChoiceData{
			Prompt:  ch.Prompt,
			Options: opts,
		}
	}

	phraseAliases := make([]jsPhraseAliasPayload, len(prog.PhraseAliases))
	for i, pa := range prog.PhraseAliases {
		phraseAliases[i] = jsPhraseAliasPayload{Pattern: pa.Pattern, Canonical: pa.Canonical}
	}
	splitAliases := make([]jsSplitAliasPayload, len(prog.SplitAliases))
	for i, sa := range prog.SplitAliases {
		splitAliases[i] = jsSplitAliasPayload{
			First:     sa.First,
			Last:      sa.Last,
			Canonical: sa.Canonical,
		}
	}

	wordParams := make([][]int, len(prog.WordParams))
	for i, p := range prog.WordParams {
		wordParams[i] = []int{p.TempSlot, p.Type}
	}
	wordDispatches := make([][]int, len(prog.WordDispatches))
	for i, d := range prog.WordDispatches {
		sw := 0
		if d.SwitchCtx {
			sw = 1
		}
		v := 0
		if d.Variadic {
			v = 1
		}
		wordDispatches[i] = []int{d.FnIdx, d.ScopeKind, d.RoomID, d.ObjNameID, d.NameID, sw, d.ParamStart, d.ParamCount, v}
	}

	funcs := make([][][]any, len(prog.Funcs))
	for i, fn := range prog.Funcs {
		out := make([][]any, len(fn))
		for j, in := range fn {
			out[j] = in.ToJSArray()
		}
		funcs[i] = out
	}

	payload := jsDataPayload{
		ID:                     prog.ID,
		Language:               prog.Language,
		StartRoomID:            prog.StartRoomID,
		PlayerStateID:          prog.PlayerStateID,
		RoomCanonID:            prog.RoomCanonID,
		ImplicitParentID:       prog.ImplicitParentID,
		HasEmptyCfg:            prog.HasEmptyCfg,
		HasIgnore:              prog.HasIgnore,
		DescribeRoomObjects:    prog.DescribeRoomObjects,
		DescribeDroppedObjects: prog.DescribeDroppedObjects,
		Cfg: jsCfgPayload{
			Prompt: prog.Prompt,
		},
		MsgFns:         prog.MsgFns,
		TempSlotCmd:    prog.TempSlotCmd,
		TempSlotObj:    prog.TempSlotObj,
		TempSlotObjs:   prog.TempSlotObjs,
		PersistCount:   len(prog.PersistSpecs),
		PersistRoom:    pRoom,
		PersistObj:     pObj,
		PersistName:    pName,
		PersistInit:    pInit,
		ObjVarRefs:     objVarRefs,
		TempCount:      len(prog.TempList),
		VarNameCount:   len(prog.VarNames),
		Words:          prog.Words,
		WordCanon:      prog.WordCanon,
		WordIgnore:     prog.WordIgnore,
		WordIsObjCmd:   prog.WordIsObjCmd,
		PhraseAliases:  phraseAliases,
		SplitAliases:   splitAliases,
		WordIDList:     prog.WordIDList,
		ObjStateRoom:   osRoom,
		ObjStateName:   osName,
		ObjStateDisp:   osDisp,
		ObjStateLabel:  osLabel,
		ObjStateInit:   osInit,
		ObjStateSort:   osSort,
		VarOpenID:      prog.VarOpenID,
		VarSysOpenID:   prog.VarSysOpenID,
		RoomObjList:    prog.RoomObjList,
		Patterns:       pats,
		Cmds:           cmds,
		GlobalCmdStart: prog.GlobalCmdStart,
		GlobalCmdCount: prog.GlobalCmdCount,
		Objs:           objs,
		Rooms:          rooms,
		Choices:        choices,
		Callbacks:      prog.Callbacks,
		WordParams:     wordParams,
		WordDispatches: wordDispatches,
		Funcs:          funcs,
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		jsonBytes = []byte("{}")
	}
	jsonStr := strings.ReplaceAll(string(jsonBytes), "\u2028", `\u2028`)
	jsonStr = strings.ReplaceAll(jsonStr, "\u2029", `\u2029`)

	return strings.Replace(jsRuntimeTemplate, "__IF_DATA_JSON__", jsonStr, 1)
}

const jsRuntimeTemplate = `/* Generated by if-js (if-lang ES5 JavaScript compiler) */
(function (root, factory) {
    if (typeof module === 'object' && module.exports) {
        module.exports = factory();
    } else if (typeof define === 'function' && define.amd) {
        define([], factory);
    } else {
        root.IFGame = factory();
    }
}(typeof globalThis !== 'undefined' ? globalThis
  : typeof self !== 'undefined' ? self
  : typeof global !== 'undefined' ? global
  : this, function () {
    'use strict';

    var DATA = __IF_DATA_JSON__;

    var TY_UNSET = 0;
    var TY_NUM = 1;
    var TY_BOOL = 2;
    var TY_STR = 3;
    var TY_ROOM = 4;
    var TY_OBJ = 5;
    var TY_VARREF = 6;
    var TY_TEMP_VARREF = 7;
    var TY_DYN_VARREF = 8;
    var TY_SYSVAR = 9;
    var TY_ERROR = 10;
    var TY_OBJ_VARREF = 11;
    var TY_WORDREF = 12;

    var SYS_MUD = 0;
    var SYS_ROOM = 1;
    var SYS_AMOUNT = 2;
    var SYS_LOCATION = 3;
    var SYS_INPUT = 4;
    var SYS_OBJECT = 5;
    var SYS_FOCUS = 6;
    var SYS_NAME = 7;
    var SYS_ROOM_NAME = 8;
    var SYS_OBJECT_NAME = 9;
    var SYS_GO = 10;
    var SYS_JS = 11;
    var SYS_C = 12;
    var SYS_Z = 13;
    var SYS_GLULX = 14;
    var SYS_PLAYER = 15;
    var SYS_PLAYER_NAME = 16;
    var SYS_PHP = 17;
    var SYS_MUD_USER = 18;
    var SYS_DYN_STATE = 0xFFFF;
    var LOC_HIDDEN = -2;

    var OP_LINE_START = 0;
    var OP_TEXT = 1;
    var OP_NEWLINE = 2;
    var OP_PRINT_POP = 3;
    var OP_LINE_END = 4;
    var OP_CLEAR_STACK = 5;
    var OP_PUSH_LIT = 6;
    var OP_PUSH_REF = 7;
    var OP_RESOLVE_TOP = 8;
    var OP_WORD = 9;
    var OP_JMP = 10;
    var OP_JZ = 11;
    var OP_CALL = 12;
    var OP_ITER_ENTER = 13;
    var OP_ITER_NEXT = 14;
    var OP_ITER_POP = 15;
    var OP_CHOICE = 16;
    var OP_FLOW = 17;
    var OP_FLOW_CHECK = 18;
    var OP_ERR = 19;
    var OP_GUARD_NOT = 20;
    var OP_GUARD_REQ = 21;
    var OP_CALL_DISPATCH = 22;
    var OP_CALL_BUBBLE = 23;
    var OP_PUSH_BUBBLE_REF = 24;
    var OP_BLOCK_OPEN = 25;
    var OP_BLOCK_CLOSE = 26;
    var OP_BLOCK_UNWIND = 27;

    function makeVal(ty, num, id, str) {
        return { ty: ty, num: num || 0, id: id || 0, str: str || '' };
    }

    function trimStr(s) {
        return String(s).replace(/^\s+|\s+$/g, '');
    }

    function toIntTrunc(n) {
        return n < 0 ? Math.ceil(n) : Math.floor(n);
    }

    function parseDoubleStrict(s) {
        if (typeof s !== 'string' || s.length === 0) {
            return { ok: false, val: 0 };
        }
        if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(s)) {
            return { ok: false, val: 0 };
        }
        var v = Number(s);
        if (!isFinite(v)) {
            return { ok: false, val: 0 };
        }
        return { ok: true, val: v };
    }

    function parseIntStrict(s) {
        if (typeof s !== 'string' || s.length === 0) {
            return { ok: false, val: 0 };
        }
        if (!/^[+-]?\d+$/.test(s)) {
            return { ok: false, val: 0 };
        }
        var v = parseInt(s, 10);
        if (!isFinite(v)) {
            return { ok: false, val: 0 };
        }
        return { ok: true, val: v };
    }

    function formatNum(num) {
        if (Math.abs(num) < 1e15 && Math.floor(num) === num) {
            return (num === 0) ? '0' : String(num);
        }
        return String(Number(num.toPrecision(15)));
    }

    function countCodePoints(s) {
        var count = 0;
        for (var i = 0; i < s.length; i++) {
            var code = s.charCodeAt(i);
            if (code < 0xDC00 || code > 0xDFFF) {
                count++;
            }
        }
        return count;
    }

    function createDefaultStorage(gameId) {
        var prefix = 'if:' + gameId + ':js:';
        var mem = {};
        return {
            save: function (slot, data) {
                try {
                    if (typeof localStorage !== 'undefined' && localStorage) {
                        localStorage.setItem(prefix + slot, data);
                        return true;
                    }
                } catch (e) { }
                mem[slot] = data;
                return true;
            },
            load: function (slot) {
                try {
                    if (typeof localStorage !== 'undefined' && localStorage) {
                        var v = localStorage.getItem(prefix + slot);
                        if (v !== null) {
                            return v;
                        }
                    }
                } catch (e) { }
                return Object.prototype.hasOwnProperty.call(mem, slot) ? mem[slot] : null;
            }
        };
    }

    function createGame(host) {
        host = host || {};
        var onOutput = typeof host.onOutput === 'function' ? host.onOutput : function () { };
        var onChoices = typeof host.onChoices === 'function' ? host.onChoices : null;
        var onClearChoices = typeof host.onClearChoices === 'function' ? host.onClearChoices : null;
        var onStatus = typeof host.onStatus === 'function' ? host.onStatus : null;
        var hasStatusFn = !!(DATA.callbacks && typeof DATA.callbacks['_status'] === 'number' && DATA.callbacks['_status'] >= 0);
        var storage = host.storage || createDefaultStorage(DATA.id);
        var stripProtocol = !!host.stripProtocol;
        var hostNow = typeof host.now === 'function' ? host.now : null;
        var clockOrigin = null;
        function nowMs() {
            var raw;
            if (hostNow) {
                raw = Number(hostNow());
            } else if (typeof performance !== 'undefined' && performance && typeof performance.now === 'function') {
                raw = performance.now();
            } else {
                raw = Date.now();
            }
            if (isNaN(raw)) {
                raw = 0;
            }
            if (clockOrigin === null) {
                clockOrigin = raw;
            }
            raw -= clockOrigin;
            return raw < 0 ? 0 : raw;
        }

        var rng = typeof host.random === 'function' ? host.random : Math.random;

        var persistScopeMap = {};
        var i;
        for (i = 0; i < DATA.persistCount; i++) {
            persistScopeMap[DATA.persistRoom[i] + ':' + DATA.persistObj[i] + ':' + DATA.persistName[i]] = i;
        }
        var wordIdMap = {};
        for (i = 1; i < DATA.words.length; i++) {
            wordIdMap[DATA.words[i]] = i;
        }

        var stack = [];
        var blockStack = [];
        var curRoom = DATA.startRoomId;
        var curPlayer = DATA.playerStateId;
        var ctxRoom = 0;
        var ctxObj = 0;
        var focusObj = -1;
        var quit = false;
        var resetReq = false;
        var flowSig = 0;

        var persistVars = [];
        var tempVars = [];
        var cmdVars = [];
        var cmdVarSet = [];
        var loopStack = [];

        var objAmount = [];
        var objLoc = [];

        var callStack = [];
        var waitState = null;
        var started = false;
        var outBuf = '';
        var inLine = false;
        var lineBuf = '';
        var inStatus = false;
        var statusBuf = '';
        var lastInput = '';
        var lookFrames = [];
        var outputSeq = 0;

        var inpTokens = [];
        var inpWordId = [];
        var inpNumOk = [];
        var inpNumVal = [];
        var inpUsed = [];
        var ambigObjs = [];

        function flushOut() {
            if (outBuf.length > 0) {
                var chunk = outBuf;
                outBuf = '';
                onOutput(chunk);
            }
        }

        function emitRaw(s) {
            if (!s) {
                return;
            }
            outputSeq++;
            if (inLine) {
                lineBuf += s;
                return;
            }
            if (inStatus) {
                statusBuf += s;
                return;
            }
            outBuf += s;
            var nl = outBuf.lastIndexOf('\n');
            if (nl >= 0) {
                var ready = outBuf.slice(0, nl + 1);
                outBuf = outBuf.slice(nl + 1);
                onOutput(ready);
            }
        }

        function printPrompt() {
            emitRaw('\n');
            if (DATA.cfg.prompt.length > 0) {
                emitRaw(DATA.cfg.prompt);
            }
            flushOut();
        }

        function initState() {
            var j;
            stack = [];
            blockStack = [];
            curRoom = DATA.startRoomId;
            curPlayer = DATA.playerStateId;
            ctxRoom = 0;
            ctxObj = 0;
            focusObj = -1;
            quit = false;
            resetReq = false;
            flowSig = 0;
            loopStack = [];
            inLine = false;
            lineBuf = '';
            inStatus = false;
            statusBuf = '';
            lastInput = '';
            ambigObjs = [];
            lookFrames = [];
            outputSeq = 0;

            persistVars = new Array(DATA.persistCount);
            for (j = 0; j < DATA.persistCount; j++) {
                persistVars[j] = makeVal(TY_UNSET, 0, 0, '');
            }
            if (DATA.persistInit) {
                for (j = 0; j < DATA.persistInit.length; j++) {
                    var initItem = DATA.persistInit[j];
                    persistVars[initItem.s] = makeVal(initItem.t, initItem.n || 0, initItem.i || 0, initItem.v || '');
                }
            }

            tempVars = new Array(DATA.tempCount);
            for (j = 0; j < DATA.tempCount; j++) {
                tempVars[j] = makeVal(TY_UNSET, 0, 0, '');
            }

            cmdVars = new Array(DATA.varNameCount);
            cmdVarSet = new Array(DATA.varNameCount);
            for (j = 0; j < DATA.varNameCount; j++) {
                cmdVars[j] = makeVal(TY_UNSET, 0, 0, '');
                cmdVarSet[j] = false;
            }

            var nos = DATA.objStateRoom.length;
            objAmount = new Array(nos);
            objLoc = new Array(nos);
            for (j = 0; j < nos; j++) {
                objAmount[j] = 0;
                objLoc[j] = DATA.objStateInit ? (DATA.objStateInit[j] || 0) : 0;
            }
        }

        function pushVal(v) {
            stack.push(v);
        }

        function pushNum(n) {
            pushVal(makeVal(TY_NUM, n, 0, ''));
        }

        function pushBool(b) {
            pushVal(makeVal(TY_BOOL, 0, b ? 1 : 0, ''));
        }

        function blockOpen() {
            blockStack.push(stack);
            stack = [];
        }

        function blockClose() {
            var parent, bi;
            if (blockStack.length === 0) {
                emitRaw('ERROR: Unmatched block delimiter.\n');
                return;
            }
            parent = blockStack.pop();
            for (bi = 0; bi < stack.length; bi++) {
                parent.push(stack[bi]);
            }
            stack = parent;
        }

        function blockUnwind(n) {
            var target = null;
            while (n > 0 && blockStack.length > 0) {
                target = blockStack.pop();
                n--;
            }
            if (target !== null) {
                stack = target;
            }
        }

        function popRaw() {
            if (stack.length === 0) {
                emitRaw('ERROR: Stack is empty.\n');
                return makeVal(TY_ERROR, 0, 0, '');
            }
            return stack.pop();
        }

        function lookupPersist(roomId, objNameId, varNameId) {
            var k = roomId + ':' + objNameId + ':' + varNameId;
            return Object.prototype.hasOwnProperty.call(persistScopeMap, k) ? persistScopeMap[k] : -1;
        }

        function readScoped(roomId, objNameId, varNameId) {
            var slot = lookupPersist(roomId, objNameId, varNameId);
            if (slot >= 0 && persistVars[slot].ty !== TY_UNSET) {
                return persistVars[slot];
            }
            return null;
        }

        function findObjByScope(roomId, objNameId) {
            for (var i = 0; i < DATA.objs.length; i++) {
                if (DATA.objs[i][12] === roomId && DATA.objs[i][0] === objNameId) {
                    return i;
                }
            }
            return -1;
        }

        function readObjVar(roomId, objNameId, varNameId) {
            var res = readScoped(roomId, objNameId, varNameId);
            if (res !== null) {
                return res;
            }
            var oid = findObjByScope(roomId, objNameId);
            if (oid < 0) {
                return null;
            }
            var p = DATA.objs[oid][5];
            var depth = 0;
            while (p >= 0 && depth < 16) {
                res = readScoped(0, DATA.objs[p][0], varNameId);
                if (res !== null) {
                    return res;
                }
                p = DATA.objs[p][5];
                depth++;
            }
            return null;
        }

        function hasInheritedVar(roomId, objNameId, varNameId) {
            var oid = findObjByScope(roomId, objNameId);
            if (oid < 0) {
                return false;
            }
            var p = DATA.objs[oid][5];
            var depth = 0;
            while (p >= 0 && depth < 16) {
                if (readScoped(0, DATA.objs[p][0], varNameId) !== null) {
                    return true;
                }
                p = DATA.objs[p][5];
                depth++;
            }
            return false;
        }

        function resolveObjVar(refId) {
            if (!DATA.objVarRefs || refId < 0 || refId >= DATA.objVarRefs.length) {
                return makeVal(TY_ERROR, 0, 0, '');
            }
            var spec = DATA.objVarRefs[refId];
            var res;
            if (ctxRoom !== 0 && (res = readObjVar(ctxRoom, spec[0], spec[1])) !== null) {
                return res;
            }
            if ((res = readObjVar(0, spec[0], spec[1])) !== null) {
                return res;
            }
            return makeVal(TY_ERROR, 0, 0, '');
        }

        function resolveDynVar(varNameId) {
            if (varNameId >= 0 && varNameId < DATA.varNameCount && cmdVarSet[varNameId]) {
                return cmdVars[varNameId];
            }
            for (var d = loopStack.length - 1; d >= 0; d--) {
                if (loopStack[d].varId === varNameId) {
                    return loopStack[d].vals[loopStack[d].idx];
                }
            }
            var res;
            if (ctxObj !== 0 && ctxRoom !== 0 && (res = readObjVar(ctxRoom, ctxObj, varNameId)) !== null) {
                return res;
            }
            if (ctxRoom !== 0 && (res = readScoped(ctxRoom, 0, varNameId)) !== null) {
                return res;
            }
            if (ctxObj !== 0 && (res = readObjVar(0, ctxObj, varNameId)) !== null) {
                return res;
            }
            if ((res = readScoped(0, 0, varNameId)) !== null) {
                return res;
            }
            return makeVal(TY_ERROR, 0, 0, '');
        }

        function existsFromString(s) {
            if (!s) {
                return false;
            }
            if (s.charAt(0) === '$') {
                var nm = (s.charAt(1) === '$') ? s.slice(2) : s.slice(1);
                var vid = DATA.words.indexOf(nm);
                if (vid <= 0) {
                    return false;
                }
                return resolveDynVar(vid).ty !== TY_ERROR;
            }
            if (s.charAt(0) === '#') {
                var d = s.indexOf('$');
                if (d < 0) {
                    for (var i = 1; i < DATA.rooms.length; i++) {
                        if (DATA.rooms[i] && DATA.rooms[i].nameRef === s) {
                            return true;
                        }
                    }
                    return false;
                }
                var roomPart = s.slice(0, d);
                var rid = -1;
                for (var j = 1; j < DATA.rooms.length; j++) {
                    if (DATA.rooms[j] && DATA.rooms[j].nameRef === roomPart) {
                        rid = j;
                        break;
                    }
                }
                if (rid < 0) {
                    return false;
                }
                var vid2 = DATA.words.indexOf(s.slice(d + 1));
                if (vid2 <= 0) {
                    return false;
                }
                var at = roomPart.indexOf('@');
                if (at >= 0) {
                    var oid2 = DATA.words.indexOf(roomPart.slice(at + 1));
                    if (oid2 <= 0) {
                        return false;
                    }
                    return readObjVar(rid, oid2, vid2) !== null || readObjVar(0, oid2, vid2) !== null;
                }
                return readScoped(rid, 0, vid2) !== null;
            }
            if (s.charAt(0) === '@') {
                var d2 = s.indexOf('$');
                if (d2 < 0) {
                    for (var k = 0; k < DATA.objStateDisp.length; k++) {
                        if (DATA.objStateDisp[k] === s.slice(1)) {
                            return true;
                        }
                    }
                    return false;
                }
                var oid3 = DATA.words.indexOf(s.slice(1, d2));
                var vid3 = DATA.words.indexOf(s.slice(d2 + 1));
                if (oid3 <= 0 || vid3 <= 0) {
                    return false;
                }
                return readObjVar(ctxRoom, oid3, vid3) !== null || readObjVar(0, oid3, vid3) !== null;
            }
            return false;
        }

        function ctxObjStateId() {
            if (ctxObj === 0) {
                return -1;
            }
            var oid;
            if (ctxRoom !== 0) {
                oid = findObjByScope(ctxRoom, ctxObj);
                if (oid >= 0) {
                    return DATA.objs[oid][2];
                }
            }
            oid = findObjByScope(0, ctxObj);
            if (oid >= 0) {
                return DATA.objs[oid][2];
            }
            return -1;
        }

        function effectiveParent(sid) {
            if (sid < 0 || sid >= objLoc.length) {
                return LOC_HIDDEN;
            }
            if (objLoc[sid] !== 0) {
                return objLoc[sid];
            }
            if (DATA.objStateRoom[sid] > 0) {
                return DATA.objStateRoom[sid];
            }
            return LOC_HIDDEN;
        }

        function authoredParent(sid) {
            if (sid < 0 || sid >= objLoc.length) {
                return LOC_HIDDEN;
            }
            if (DATA.objStateInit && DATA.objStateInit[sid]) {
                return DATA.objStateInit[sid];
            }
            if (DATA.objStateRoom[sid] > 0) {
                return DATA.objStateRoom[sid];
            }
            return LOC_HIDDEN;
        }

        function objectMovedSid(sid) {
            return effectiveParent(sid) !== authoredParent(sid);
        }

        function objectDescribeItems(sid, restoreRoom, restoreObj, fallbackName) {
            var items = [];
            var oid = DATA.objStateName[sid];
            var entry = findObjByScope(DATA.objStateRoom[sid], oid);
            if (entry < 0) {
                return items;
            }
            var fnIdx = entry >= 0 ? DATA.objs[entry][3] : -1;
            var beforeSeq = 0;
            items.push({
                cont: function () {
                    beforeSeq = outputSeq;
                    ctxRoom = DATA.objStateRoom[sid];
                    ctxObj = oid;
                }
            });
            if (fnIdx >= 0) {
                items.push(fnFrame(fnIdx, false));
                items.push({ cont: function () { flowSig = 0; } });
            }
            if (fallbackName !== null && typeof fallbackName !== 'undefined') {
                items.push({
                    cont: function () {
                        if (outputSeq === beforeSeq) {
                            emitRaw(fallbackName + '\n');
                        }
                    }
                });
            }
            items.push({
                cont: function () {
                    ctxRoom = restoreRoom;
                    ctxObj = restoreObj;
                }
            });
            return items;
        }

        function buildLookFinalizeItems(frame) {
            var items = [];
            var j, k, sid;
            if (DATA.describeRoomObjects || DATA.describeDroppedObjects) {
                var sortOrder = DATA.objStateSort || [];
                var cands = [];
                for (j = 0; j < sortOrder.length; j++) {
                    sid = sortOrder[j];
                    if (sid === curPlayer) {
                        continue;
                    }
                    if (effectiveParent(sid) !== frame.roomId) {
                        continue;
                    }
                    if (findObjByScope(DATA.objStateRoom[sid], DATA.objStateName[sid]) < 0) {
                        continue;
                    }
                    if (DATA.describeRoomObjects) {
                        cands.push(sid);
                    } else if (DATA.describeDroppedObjects && objectMovedSid(sid)) {
                        cands.push(sid);
                    }
                }
                if (cands.length > 0) {
                    items.push({ cont: function () { emitRaw('\n'); } });
                    for (j = 0; j < cands.length; j++) {
                        var descItems = objectDescribeItems(cands[j], frame.roomId, 0, objDispStr(cands[j]));
                        for (k = 0; k < descItems.length; k++) {
                            items.push(descItems[k]);
                        }
                    }
                }
            }
            items.push(cbItem('_after_look'));
            return items;
        }

        function popLookFrame(frame) {
            for (var i = lookFrames.length - 1; i >= 0; i--) {
                if (lookFrames[i] === frame) {
                    lookFrames.splice(i, 1);
                    return;
                }
            }
        }

        function finalizeLookFrame(frame) {
            if (!frame || frame.afterDone) {
                return;
            }
            frame.afterDone = true;
            var items = buildLookFinalizeItems(frame);
            if (items.length > 0) {
                pushSeq(items);
            }
        }

        function finalizeActiveLookItems() {
            for (var i = lookFrames.length - 1; i >= 0; i--) {
                var frame = lookFrames[i];
                if (frame && !frame.afterDone) {
                    frame.afterDone = true;
                    return buildLookFinalizeItems(frame);
                }
            }
            return [];
        }

        function lookItemsForRoom(roomId) {
            var items = [];
            var frame = { roomId: roomId, afterDone: false, skipBody: false };
            items.push({
                cont: function () {
                    ctxRoom = roomId;
                    ctxObj = 0;
                    lookFrames.push(frame);
                }
            });
            items.push(cbItem('_before_look'));
            items.push({
                cont: function () {
                    frame.skipBody = frame.afterDone || curRoom !== roomId;
                }
            });
            items.push({
                cont: function () {
                    if (frame.skipBody) {
                        return;
                    }
                    var rm = (roomId >= 1 && roomId < DATA.rooms.length) ? DATA.rooms[roomId] : null;
                    if (rm && rm.descFn >= 0) {
                        pushSeq([
                            fnFrame(rm.descFn, false),
                            { cont: function () { flowSig = 0; } }
                        ]);
                    }
                }
            });
            items.push({ cont: function () { finalizeLookFrame(frame); } });
            items.push({ cont: function () { popLookFrame(frame); } });
            return items;
        }

        function makeObjValFromSid(sid) {
            if (sid < 0 || sid >= DATA.objStateDisp.length) {
                return makeVal(TY_ERROR, 0, 0, '');
            }
            return makeVal(TY_OBJ, 0, DATA.objStateName[sid], '@' + DATA.objStateDisp[sid]);
        }

        function playerParentCode() {
            return -3 - curPlayer;
        }

        function sidEnclosingRoom(sid) {
            if (sid < 0 || sid >= objLoc.length) {
                return 0;
            }
            var cur = sid;
            for (var depth = 0; depth < 32; depth++) {
                var p = effectiveParent(cur);
                if (p === LOC_HIDDEN) {
                    return 0;
                }
                if (p >= 1 && p < DATA.rooms.length) {
                    return p;
                }
                if (p > -3) {
                    return 0;
                }
                cur = -3 - p;
                if (cur < 0 || cur >= objLoc.length) {
                    return 0;
                }
            }
            return 0;
        }

        function parentCodeToVal(p) {
            if (p === LOC_HIDDEN) {
                return makeVal(TY_ROOM, 0, LOC_HIDDEN, '#_hidden');
            }
            if (p > 0 && p < DATA.rooms.length) {
                return makeVal(TY_ROOM, 0, p, DATA.rooms[p].nameRef);
            }
            if (p <= -3) {
                return makeObjValFromSid(-3 - p);
            }
            return makeVal(TY_ROOM, 0, LOC_HIDDEN, '#_hidden');
        }

        function valIsFalse(v) {
            if (v.ty === TY_BOOL) {
                return v.id === 0;
            }
            if (v.ty === TY_STR) {
                return String(v.str).toLowerCase() === 'false';
            }
            return false;
        }

        function isClosedContainer(sid) {
            if (sid < 0 || sid >= objLoc.length) {
                return false;
            }
            var v = readObjVar(DATA.objStateRoom[sid], DATA.objStateName[sid], DATA.varOpenId);
            if (v) {
                return valIsFalse(v);
            }
            v = readObjVar(DATA.objStateRoom[sid], DATA.objStateName[sid], DATA.varSysOpenId);
            if (v) {
                return valIsFalse(v);
            }
            return false;
        }

        function sidChainReaches(sid, target1, target2, respectClosed, implicitLoc) {
            if (sid < 0 || sid >= objLoc.length) {
                return false;
            }
            var cur = sid;
            var imp = implicitLoc;
            for (var depth = 0; depth < 32; depth++) {
                var p = objLoc[cur];
                if (p === 0) {
                    p = DATA.objStateRoom[cur] > 0 ? DATA.objStateRoom[cur] : imp;
                }
                imp = LOC_HIDDEN;
                if (p === target1 || (target2 !== 0 && p === target2)) {
                    return true;
                }
                if (p > -3) {
                    return false;
                }
                var psid = -3 - p;
                if (psid < 0 || psid >= objLoc.length) {
                    return false;
                }
                if (respectClosed && isClosedContainer(psid)) {
                    return false;
                }
                cur = psid;
            }
            return false;
        }

        function sidInScope(sid, implicitLoc) {
            return sidChainReaches(sid, curRoom, playerParentCode(), true, implicitLoc);
        }

        function sidInInventory(sid, respectClosed) {
            return sidChainReaches(sid, playerParentCode(), 0, respectClosed, LOC_HIDDEN);
        }

        function sidIsInside(childSid, ancestorLoc) {
            if (childSid < 0 || childSid >= objLoc.length) {
                return false;
            }
            var cur = childSid;
            for (var depth = 0; depth < 32; depth++) {
                var p = effectiveParent(cur);
                if (p === ancestorLoc) {
                    return true;
                }
                if (p > -3) {
                    return false;
                }
                var psid = -3 - p;
                if (psid < 0 || psid >= objLoc.length) {
                    return false;
                }
                cur = psid;
            }
            return false;
        }

        function resolveVal(v) {
            if (v.ty === TY_VARREF) {
                if (v.id >= 0 && v.id < persistVars.length) {
                    if (persistVars[v.id].ty !== TY_UNSET) {
                        return persistVars[v.id];
                    }
                    if (DATA.persistObj[v.id] !== 0) {
                        var res = readObjVar(DATA.persistRoom[v.id], DATA.persistObj[v.id], DATA.persistName[v.id]);
                        if (res !== null) {
                            return res;
                        }
                    }
                }
                return makeVal(TY_ERROR, 0, 0, '');
            }
            if (v.ty === TY_TEMP_VARREF) {
                if (v.id >= 0 && v.id < tempVars.length && tempVars[v.id].ty !== TY_UNSET) {
                    return tempVars[v.id];
                }
                return makeVal(TY_ERROR, 0, 0, '');
            }
            if (v.ty === TY_DYN_VARREF) {
                return resolveDynVar(v.id);
            }
            if (v.ty === TY_OBJ_VARREF) {
                return resolveObjVar(v.id);
            }
            if (v.ty === TY_SYSVAR) {
                var kind = (v.id >>> 16) & 0xFFFF;
                var sid = v.id & 0xFFFF;
                if (kind === SYS_MUD) {
                    return makeVal(TY_BOOL, 0, 0, '');
                }
                if (kind === SYS_JS) {
                    return makeVal(TY_BOOL, 0, 1, '');
                }
                if (kind === SYS_GO || kind === SYS_C || kind === SYS_Z || kind === SYS_GLULX || kind === SYS_PHP) {
                    return makeVal(TY_BOOL, 0, 0, '');
                }
                if (kind === SYS_PLAYER) {
                    return makeObjValFromSid(curPlayer);
                }
                if (kind === SYS_PLAYER_NAME) {
                    return makeVal(TY_STR, 0, 0, (curPlayer >= 0 && DATA.objStateLabel) ? (DATA.objStateLabel[curPlayer] || '') : '');
                }
                if (kind === SYS_MUD_USER) {
                    return makeVal(TY_STR, 0, 0, '');
                }
                if (kind === SYS_ROOM) {
                    return makeVal(TY_ROOM, 0, curRoom, DATA.rooms[curRoom] ? DATA.rooms[curRoom].nameRef : '');
                }
                if (kind === SYS_OBJECT) {
                    if (ctxObj === 0) {
                        return makeVal(TY_ERROR, 0, 0, '');
                    }
                    var csid = ctxObjStateId();
                    return makeVal(TY_OBJ, 0, ctxObj, '@' + (csid >= 0 ? DATA.objStateDisp[csid] : ''));
                }
                if (kind === SYS_NAME) {
                    if (ctxObj !== 0) {
                        var nsid = ctxObjStateId();
                        return makeVal(TY_STR, 0, 0, (nsid >= 0 && DATA.objStateLabel) ? DATA.objStateLabel[nsid] : '');
                    }
                    if (ctxRoom >= 1 && ctxRoom < DATA.rooms.length) {
                        return makeVal(TY_STR, 0, 0, DATA.rooms[ctxRoom].label || '');
                    }
                    return makeVal(TY_STR, 0, 0, '');
                }
                if (kind === SYS_ROOM_NAME) {
                    if (curRoom >= 1 && curRoom < DATA.rooms.length) {
                        return makeVal(TY_STR, 0, 0, DATA.rooms[curRoom].label || '');
                    }
                    return makeVal(TY_STR, 0, 0, '');
                }
                if (kind === SYS_OBJECT_NAME) {
                    if (ctxObj === 0) {
                        return makeVal(TY_STR, 0, 0, '');
                    }
                    var osid = ctxObjStateId();
                    return makeVal(TY_STR, 0, 0, (osid >= 0 && DATA.objStateLabel) ? DATA.objStateLabel[osid] : '');
                }
                if (kind === SYS_AMOUNT || kind === SYS_LOCATION) {
                    if (sid === SYS_DYN_STATE) {
                        sid = ctxObjStateId();
                        if (sid < 0 || sid >= objLoc.length) {
                            return makeVal(TY_ERROR, 0, 0, '');
                        }
                    }
                }
                if (kind === SYS_AMOUNT) {
                    return makeVal(TY_NUM, objAmount[sid], 0, '');
                }
                if (kind === SYS_LOCATION) {
                    return parentCodeToVal(effectiveParent(sid));
                }
                if (kind === SYS_INPUT) {
                    return makeVal(TY_STR, 0, 0, lastInput);
                }
                if (kind === SYS_FOCUS) {
                    if (focusObj < 0 || focusObj >= DATA.objs.length) {
                        return makeVal(TY_STR, 0, 0, '');
                    }
                    return makeObjValFromSid(DATA.objs[focusObj][2]);
                }
            }
            if (v.ty === TY_UNSET) {
                return makeVal(TY_ERROR, 0, 0, '');
            }
            return v;
        }

        function popResolved() {
            return resolveVal(popRaw());
        }

        function popBool() {
            var v = popResolved();
            if (v.ty !== TY_BOOL) {
                emitRaw('ERROR: Expected Boolean.\n');
                return false;
            }
            return v.id !== 0;
        }

        function popNum() {
            var v = popResolved();
            if (v.ty === TY_NUM) {
                return v.num;
            }
            if (v.ty === TY_STR) {
                var parsed = parseDoubleStrict(v.str);
                if (parsed.ok) {
                    return parsed.val;
                }
            }
            emitRaw('ERROR: Expected Number.\n');
            return 0;
        }

        function valToDisplay(v) {
            if (v.ty === TY_NUM) {
                return formatNum(v.num);
            }
            if (v.ty === TY_BOOL) {
                return v.id ? 'true' : 'false';
            }
            if (v.ty === TY_STR || v.ty === TY_ROOM || v.ty === TY_OBJ) {
                return v.str || '';
            }
            return 'ERROR';
        }

        function valToStr(v) {
            if (v.ty === TY_STR || v.ty === TY_ROOM || v.ty === TY_OBJ) {
                return { ok: true, str: v.str || '' };
            }
            if (v.ty === TY_NUM) {
                return { ok: true, str: formatNum(v.num) };
            }
            if (v.ty === TY_BOOL) {
                return { ok: true, str: v.id ? 'true' : 'false' };
            }
            emitRaw('ERROR: Expected String.\n');
            return { ok: false, str: '' };
        }

        function valsEqual(a, b) {
            var parsed;
            if (a.ty === b.ty) {
                if (a.ty === TY_NUM) {
                    return a.num === b.num;
                }
                if (a.ty === TY_BOOL || a.ty === TY_ROOM || a.ty === TY_OBJ || a.ty === TY_WORDREF) {
                    return a.id === b.id;
                }
                if (a.ty === TY_STR) {
                    return (a.str || '') === (b.str || '');
                }
                if (a.ty === TY_ERROR) {
                    return true;
                }
                return false;
            }
            if (a.ty === TY_NUM && b.ty === TY_STR) {
                parsed = parseDoubleStrict(b.str);
                return parsed.ok && a.num === parsed.val;
            }
            if (b.ty === TY_NUM && a.ty === TY_STR) {
                parsed = parseDoubleStrict(a.str);
                return parsed.ok && b.num === parsed.val;
            }
            return false;
        }

        function updateExistingScoped(roomId, objNameId, varNameId, val) {
            var slot = lookupPersist(roomId, objNameId, varNameId);
            if (slot >= 0 && persistVars[slot].ty !== TY_UNSET) {
                persistVars[slot] = val;
                return true;
            }
            return false;
        }

        function writeObjVar(refId, val) {
            if (!DATA.objVarRefs || refId < 0 || refId >= DATA.objVarRefs.length) {
                emitRaw('ERROR: Variable does not exist.\n');
                return;
            }
            var spec = DATA.objVarRefs[refId];
            var slot;
            if (ctxRoom !== 0 && findObjByScope(ctxRoom, spec[0]) >= 0) {
                slot = lookupPersist(ctxRoom, spec[0], spec[1]);
                if (slot >= 0) {
                    persistVars[slot] = val;
                    return;
                }
                emitRaw('ERROR: Variable does not exist.\n');
                return;
            }
            slot = lookupPersist(0, spec[0], spec[1]);
            if (slot >= 0) {
                persistVars[slot] = val;
                return;
            }
            emitRaw('ERROR: Variable does not exist.\n');
        }

        function writeDynVar(varNameId, val) {
            var slot;
            if (ctxObj !== 0 && ctxRoom !== 0) {
                if (updateExistingScoped(ctxRoom, ctxObj, varNameId, val)) {
                    return;
                }
                if (hasInheritedVar(ctxRoom, ctxObj, varNameId)) {
                    slot = lookupPersist(ctxRoom, ctxObj, varNameId);
                    if (slot >= 0) {
                        persistVars[slot] = val;
                        return;
                    }
                }
            }
            if (ctxRoom !== 0 && updateExistingScoped(ctxRoom, 0, varNameId, val)) {
                return;
            }
            if (ctxObj !== 0) {
                if (updateExistingScoped(0, ctxObj, varNameId, val)) {
                    return;
                }
                if (hasInheritedVar(0, ctxObj, varNameId)) {
                    slot = lookupPersist(0, ctxObj, varNameId);
                    if (slot >= 0) {
                        persistVars[slot] = val;
                        return;
                    }
                }
            }
            if (updateExistingScoped(0, 0, varNameId, val)) {
                return;
            }
            emitRaw('ERROR: Variable does not exist.\n');
        }

        function persistInitVal(slot) {
            if (DATA.persistInit) {
                for (var pi = 0; pi < DATA.persistInit.length; pi++) {
                    var item = DATA.persistInit[pi];
                    if (item.s === slot) {
                        return makeVal(item.t, item.n || 0, item.i || 0, item.v || '');
                    }
                }
            }
            return makeVal(TY_UNSET, 0, 0, '');
        }

        function scopedHasValue(roomId, objNameId, varNameId) {
            var slot = lookupPersist(roomId, objNameId, varNameId);
            if (slot >= 0 && persistVars[slot].ty !== TY_UNSET) {
                return true;
            }
            return false;
        }

        function unsetScoped(roomId, objNameId, varNameId) {
            var slot = lookupPersist(roomId, objNameId, varNameId);
            if (slot >= 0) {
                persistVars[slot] = persistInitVal(slot);
            }
        }

        function unsetObjVar(refId) {
            if (!DATA.objVarRefs || refId < 0 || refId >= DATA.objVarRefs.length) {
                return;
            }
            var spec = DATA.objVarRefs[refId];
            if (ctxRoom !== 0 && findObjByScope(ctxRoom, spec[0]) >= 0) {
                unsetScoped(ctxRoom, spec[0], spec[1]);
                return;
            }
            unsetScoped(0, spec[0], spec[1]);
        }

        function unsetDynVar(varNameId) {
            var targetObj = ctxRoom ? ctxObj : 0;
            if (ctxObj !== 0 && ctxRoom !== 0) {
                if (scopedHasValue(ctxRoom, ctxObj, varNameId) || hasInheritedVar(ctxRoom, ctxObj, varNameId)) {
                    unsetScoped(ctxRoom, ctxObj, varNameId);
                    return;
                }
            }
            if (ctxRoom !== 0 && scopedHasValue(ctxRoom, 0, varNameId)) {
                unsetScoped(ctxRoom, 0, varNameId);
                return;
            }
            if (ctxObj !== 0) {
                if (scopedHasValue(0, ctxObj, varNameId) || hasInheritedVar(0, ctxObj, varNameId)) {
                    unsetScoped(0, ctxObj, varNameId);
                    return;
                }
            }
            if (scopedHasValue(0, 0, varNameId)) {
                unsetScoped(0, 0, varNameId);
                return;
            }
            unsetScoped(ctxRoom, targetObj, varNameId);
        }

        function pickObjState(objNameId) {
            var j;
            var n = DATA.objStateRoom.length;
            for (j = 0; j < n; j++) {
                if (DATA.objStateName[j] === objNameId && DATA.objStateRoom[j] === 0) {
                    return j;
                }
            }
            for (j = 0; j < n; j++) {
                if (DATA.objStateName[j] === objNameId && objLoc[j] !== 0) {
                    return j;
                }
            }
            for (j = 0; j < n; j++) {
                if (DATA.objStateName[j] === objNameId && DATA.objStateRoom[j] === curRoom) {
                    return j;
                }
            }
            for (j = 0; j < n; j++) {
                if (DATA.objStateName[j] === objNameId) {
                    return j;
                }
            }
            return -1;
        }

        function popObjId() {
            var v = popResolved();
            if (v.ty !== TY_OBJ || v.id <= 0) {
                emitRaw('ERROR: Expected Object.\n');
                return 0;
            }
            return v.id;
        }

        function updateInv(objNameId, delta) {
            var sid = pickObjState(objNameId);
            if (sid < 0) {
                return -1;
            }
            if (delta < 0 && objAmount[sid] === 0 && effectiveParent(sid) === playerParentCode()) {
                objAmount[sid] = 1;
            }
            var amt = objAmount[sid] + delta;
            if (amt < 0) {
                amt = 0;
            }
            objAmount[sid] = amt;
            if (delta > 0) {
                objLoc[sid] = playerParentCode();
            }
            return sid;
        }

        function unwindLoops(targetDepth) {
            while (loopStack.length > targetDepth) {
                loopStack.pop();
            }
        }

        function pushSeq(items) {
            for (var k = items.length - 1; k >= 0; k--) {
                if (items[k] !== null && typeof items[k] !== 'undefined') {
                    callStack.push(items[k]);
                }
            }
        }

        function fnFrame(fnIdx, isCustom) {
            return { fn: fnIdx, pc: 0, entryLoopDepth: loopStack.length, isCustom: !!isCustom };
        }

        function cbItem(name) {
            var fnIdx = DATA.callbacks ? DATA.callbacks[name] : undefined;
            if (typeof fnIdx !== 'number' || fnIdx < 0) {
                return null;
            }
            return {
                cont: function () {
                    pushSeq([fnFrame(fnIdx, false), { cont: function () { flowSig = 0; } }]);
                }
            };
        }

        function exportState() {
            var pOut = new Array(persistVars.length);
            var j;
            for (j = 0; j < persistVars.length; j++) {
                var pv = persistVars[j];
                pOut[j] = [pv.ty, pv.num, pv.id, pv.str];
            }
            var sOut = new Array(objAmount.length);
            for (j = 0; j < objAmount.length; j++) {
                sOut[j] = [objAmount[j], objLoc[j]];
            }
            return JSON.stringify({
                v: 1,
                id: DATA.id,
                room: curRoom,
                player: curPlayer,
                focus: focusObj,
                p: pOut,
                s: sOut
            });
        }

        function importState(jsonStr) {
            if (typeof jsonStr !== 'string' || !jsonStr) {
                return false;
            }
            var parsed;
            try {
                parsed = JSON.parse(jsonStr);
            } catch (e) {
                return false;
            }
            if (!parsed || parsed.v !== 1 || typeof parsed.room !== 'number') {
                return false;
            }
            initState();
            curRoom = parsed.room;
            if (typeof parsed.player === 'number' && parsed.player >= 0 && parsed.player < objLoc.length) {
                curPlayer = parsed.player;
            }
            if (typeof parsed.focus === 'number') {
                focusObj = parsed.focus;
            }
            var j;
            if (parsed.p && parsed.p.length) {
                var np = Math.min(parsed.p.length, persistVars.length);
                for (j = 0; j < np; j++) {
                    var pe = parsed.p[j];
                    persistVars[j] = makeVal(pe[0], pe[1], pe[2], pe[3]);
                }
            }
            if (parsed.s && parsed.s.length) {
                var ns = Math.min(parsed.s.length, objAmount.length);
                for (j = 0; j < ns; j++) {
                    var se = parsed.s[j];
                    objAmount[j] = se[0];
                    objLoc[j] = se[1];
                }
            }
            return true;
        }

        function runGuardSync(fnIdx) {
            if (fnIdx < 0) {
                return true;
            }
            var code = DATA.funcs[fnIdx] || [];
            var savedStack = stack;
            var savedBlockStack = blockStack;
            stack = [];
            blockStack = [];
            var result = true;
            for (var pc = 0; pc < code.length; pc++) {
                var ins = code[pc];
                var op = ins[0];
                if (op === OP_PUSH_LIT) {
                    pushVal(makeVal(ins[1], ins[2], ins[3], ins[4]));
                } else if (op === OP_PUSH_REF) {
                    pushVal(makeVal(ins[1], 0, ins[2], ''));
                } else if (op === OP_RESOLVE_TOP) {
                    pushVal(popResolved());
                } else if (op === OP_CLEAR_STACK) {
                    stack = [];
                } else if (op === OP_BLOCK_OPEN) {
                    blockOpen();
                } else if (op === OP_BLOCK_CLOSE) {
                    blockClose();
                } else if (op === OP_BLOCK_UNWIND) {
                    blockUnwind(ins[1] | 0);
                } else if (op === OP_WORD) {
                    execSyncWord(ins[1]);
                } else if (op === OP_GUARD_NOT) {
                    if (popBool()) {
                        result = false;
                        break;
                    }
                } else if (op === OP_GUARD_REQ) {
                    if (!popBool()) {
                        result = false;
                        break;
                    }
                }
            }
            stack = savedStack;
            blockStack = savedBlockStack;
            return result;
        }

        function runChoiceCondSync(fnIdx) {
            if (fnIdx < 0) {
                return true;
            }
            var code = DATA.funcs[fnIdx] || [];
            var savedStack = stack;
            var savedBlockStack = blockStack;
            stack = [];
            blockStack = [];
            for (var pc = 0; pc < code.length; pc++) {
                var ins = code[pc];
                var op = ins[0];
                if (op === OP_PUSH_LIT) {
                    pushVal(makeVal(ins[1], ins[2], ins[3], ins[4]));
                } else if (op === OP_PUSH_REF) {
                    pushVal(makeVal(ins[1], 0, ins[2], ''));
                } else if (op === OP_RESOLVE_TOP) {
                    pushVal(popResolved());
                } else if (op === OP_CLEAR_STACK) {
                    stack = [];
                } else if (op === OP_BLOCK_OPEN) {
                    blockOpen();
                } else if (op === OP_BLOCK_CLOSE) {
                    blockClose();
                } else if (op === OP_BLOCK_UNWIND) {
                    blockUnwind(ins[1] | 0);
                } else if (op === OP_WORD) {
                    execSyncWord(ins[1]);
                }
            }
            var res = popBool();
            stack = savedStack;
            blockStack = savedBlockStack;
            return res;
        }

        function reduceBool(n, isAnd) {
            var res = isAnd;
            for (var j = 0; j < n; j++) {
                var b = popBool();
                res = isAnd ? (res && b) : (res || b);
            }
            pushBool(res);
        }

        function execSyncWord(w) {
            var a, b, n, items, j, key, val, oid, sid, target, any;
            switch (w) {
                case 'stack_clear':
                    stack = [];
                    break;
                case 'stack':
                    var parts = [];
                    for (j = 0; j < stack.length; j++) {
                        parts.push(valToDisplay(stack[j]));
                    }
                    emitRaw('STACK: [' + parts.join(' ') + '].\n');
                    break;
                case 'stack_size':
                    pushNum(stack.length);
                    break;
                case 'dup':
                    if (stack.length === 0) {
                        emitRaw('ERROR: Stack is empty.\n');
                    } else {
                        pushVal(stack[stack.length - 1]);
                    }
                    break;
                case 'drop':
                    popRaw();
                    break;
                case 'swap':
                    if (stack.length < 2) {
                        emitRaw('ERROR: Stack is empty.\n');
                    } else {
                        a = popRaw();
                        b = popRaw();
                        pushVal(a);
                        pushVal(b);
                    }
                    break;
                case 'over':
                    if (stack.length < 2) {
                        emitRaw('ERROR: Stack is empty.\n');
                    } else {
                        pushVal(stack[stack.length - 2]);
                    }
                    break;
                case 'print':
                    emitRaw(valToDisplay(popResolved()));
                    break;
                case 'not':
                    pushBool(!popBool());
                    break;
                case 'and':
                    a = popBool();
                    b = popBool();
                    pushBool(a && b);
                    break;
                case 'or':
                    a = popBool();
                    b = popBool();
                    pushBool(a || b);
                    break;
                case 'and_all':
                    if (stack.length === 0) {
                        emitRaw('ERROR: Stack is empty.\n');
                        pushBool(false);
                    } else {
                        reduceBool(stack.length, true);
                    }
                    break;
                case 'or_all':
                    if (stack.length === 0) {
                        emitRaw('ERROR: Stack is empty.\n');
                        pushBool(false);
                    } else {
                        reduceBool(stack.length, false);
                    }
                    break;
                case 'and_n':
                    n = toIntTrunc(popNum());
                    if (n <= 0) {
                        emitRaw('ERROR: Missing argument.\n');
                        pushBool(false);
                    } else {
                        reduceBool(n, true);
                    }
                    break;
                case 'or_n':
                    n = toIntTrunc(popNum());
                    if (n <= 0) {
                        emitRaw('ERROR: Missing argument.\n');
                        pushBool(false);
                    } else {
                        reduceBool(n, false);
                    }
                    break;
                case '+':
                    a = popNum();
                    b = popNum();
                    pushNum(a + b);
                    break;
                case '-':
                    a = popNum();
                    b = popNum();
                    pushNum(a - b);
                    break;
                case '*':
                    a = popNum();
                    b = popNum();
                    pushNum(a * b);
                    break;
                case '/':
                    a = popNum();
                    b = popNum();
                    if (b === 0) {
                        emitRaw('ERROR: Division by zero.\n');
                        pushVal(makeVal(TY_ERROR, 0, 0, ''));
                    } else {
                        pushNum(a / b);
                    }
                    break;
                case 'mod':
                    a = popNum();
                    b = popNum();
                    if (b === 0) {
                        emitRaw('ERROR: Division by zero.\n');
                        pushVal(makeVal(TY_ERROR, 0, 0, ''));
                    } else {
                        pushNum(a % b);
                    }
                    break;
                case 'min':
                    a = popNum();
                    b = popNum();
                    pushNum(a < b ? a : b);
                    break;
                case 'max':
                    a = popNum();
                    b = popNum();
                    pushNum(a > b ? a : b);
                    break;
                case 'floor':
                    pushNum(Math.floor(popNum()));
                    break;
                case 'abs':
                    pushNum(Math.abs(popNum()));
                    break;
                case 'time_ms':
                    pushNum(nowMs());
                    break;
                case 'random':
                    b = toIntTrunc(popNum());
                    a = toIntTrunc(popNum());
                    if (a > b) {
                        var tmp = a;
                        a = b;
                        b = tmp;
                    }
                    var rangeSize = b - a + 1;
                    if (rangeSize <= 0) {
                        pushNum(a);
                    } else {
                        pushNum(a + Math.floor(rng() * rangeSize));
                    }
                    break;
                case 'pick':
                    n = toIntTrunc(popNum());
                    if (n <= 0) {
                        emitRaw('ERROR: Missing argument.\n');
                        pushVal(makeVal(TY_ERROR, 0, 0, ''));
                    } else {
                        items = [];
                        for (j = 0; j < n; j++) {
                            items.push(popRaw());
                        }
                        pushVal(items[Math.floor(rng() * items.length)]);
                    }
                    break;
                case 'str_concat':
                    a = valToStr(popResolved());
                    b = valToStr(popResolved());
                    if (!a.ok || !b.ok) {
                        pushVal(makeVal(TY_ERROR, 0, 0, ''));
                    } else {
                        pushVal(makeVal(TY_STR, 0, 0, a.str + b.str));
                    }
                    break;
                case 'str_contains':
                    a = valToStr(popResolved());
                    b = valToStr(popResolved());
                    pushBool(a.ok && b.ok && a.str.indexOf(b.str) !== -1);
                    break;
                case 'str_len':
                    a = valToStr(popResolved());
                    pushNum(a.ok ? countCodePoints(a.str) : 0);
                    break;
                case 'str_lower':
                    a = valToStr(popResolved());
                    pushVal(a.ok ? makeVal(TY_STR, 0, 0, a.str.toLowerCase()) : makeVal(TY_ERROR, 0, 0, ''));
                    break;
                case 'str_upper':
                    a = valToStr(popResolved());
                    pushVal(a.ok ? makeVal(TY_STR, 0, 0, a.str.toUpperCase()) : makeVal(TY_ERROR, 0, 0, ''));
                    break;
                case 'str_trim':
                    a = valToStr(popResolved());
                    pushVal(a.ok ? makeVal(TY_STR, 0, 0, trimStr(a.str)) : makeVal(TY_ERROR, 0, 0, ''));
                    break;
                case 'str_starts_with':
                    a = valToStr(popResolved());
                    b = valToStr(popResolved());
                    pushBool(a.ok && b.ok && a.str.indexOf(b.str) === 0);
                    break;
                case 'str_ends_with':
                    a = valToStr(popResolved());
                    b = valToStr(popResolved());
                    pushBool(a.ok && b.ok && a.str.length >= b.str.length && a.str.lastIndexOf(b.str) === a.str.length - b.str.length);
                    break;
                case 'str_split':
                    a = valToStr(popResolved());
                    b = valToStr(popResolved());
                    if (!a.ok || !b.ok) {
                        pushVal(makeVal(TY_ERROR, 0, 0, ''));
                    } else if (b.str === '') {
                        pushVal(makeVal(TY_STR, 0, 0, a.str));
                    } else {
                        items = a.str.split(b.str);
                        for (j = items.length - 1; j >= 0; j--) {
                            pushVal(makeVal(TY_STR, 0, 0, items[j]));
                        }
                    }
                    break;
                case 'to_number':
                    a = popResolved();
                    if (a.ty === TY_NUM) {
                        pushVal(a);
                    } else if (a.ty === TY_STR) {
                        b = parseDoubleStrict(trimStr(a.str || ''));
                        if (b.ok) {
                            pushNum(b.val);
                        } else {
                            pushVal(makeVal(TY_ERROR, 0, 0, ''));
                        }
                    } else {
                        pushVal(makeVal(TY_ERROR, 0, 0, ''));
                    }
                    break;
                case '=':
                    pushBool(valsEqual(popResolved(), popResolved()));
                    break;
                case '!=':
                    pushBool(!valsEqual(popResolved(), popResolved()));
                    break;
                case '>':
                    a = popNum();
                    b = popNum();
                    pushBool(a > b);
                    break;
                case '<':
                    a = popNum();
                    b = popNum();
                    pushBool(a < b);
                    break;
                case '>=':
                    a = popNum();
                    b = popNum();
                    pushBool(a >= b);
                    break;
                case '<=':
                    a = popNum();
                    b = popNum();
                    pushBool(a <= b);
                    break;
                case 'set':
                    key = popRaw();
                    val = popResolved();
                    if (key.ty === TY_VARREF) {
                        if (key.id >= 0 && key.id < persistVars.length) {
                            persistVars[key.id] = val;
                        } else {
                            emitRaw('ERROR: Variable does not exist.\n');
                        }
                    } else if (key.ty === TY_TEMP_VARREF && key.id >= 0 && key.id < tempVars.length) {
                        tempVars[key.id] = val;
                    } else if (key.ty === TY_DYN_VARREF) {
                        writeDynVar(key.id, val);
                    } else if (key.ty === TY_OBJ_VARREF) {
                        writeObjVar(key.id, val);
                    } else if (key.ty === TY_SYSVAR) {
                        emitRaw('ERROR: System variable is read-only.\n');
                    } else {
                        emitRaw('ERROR: Expected Variable.\n');
                    }
                    break;
                case 'get':
                    pushVal(popResolved());
                    break;
                case 'unset':
                    key = popRaw();
                    if (key.ty === TY_VARREF) {
                        if (key.id >= 0 && key.id < persistVars.length) {
                            persistVars[key.id] = persistInitVal(key.id);
                        }
                    } else if (key.ty === TY_TEMP_VARREF && key.id >= 0 && key.id < tempVars.length) {
                        tempVars[key.id] = makeVal(TY_UNSET, 0, 0, '');
                    } else if (key.ty === TY_DYN_VARREF) {
                        unsetDynVar(key.id);
                    } else if (key.ty === TY_OBJ_VARREF) {
                        unsetObjVar(key.id);
                    } else if (key.ty === TY_SYSVAR) {
                        emitRaw('ERROR: System variable is read-only.\n');
                    } else {
                        emitRaw('ERROR: Expected Variable.\n');
                    }
                    break;
                case 'exists': {
                    var ev = popRaw();
                    var ex = false;
                    if (ev.ty === TY_WORDREF) {
                        ex = ev.id > 0;
                    } else if (ev.ty === TY_STR) {
                        ex = existsFromString(ev.str || '');
                    } else {
                        var er = resolveVal(ev);
                        if (ev.ty === TY_TEMP_VARREF && er.ty === TY_WORDREF) {
                            ex = er.id > 0;
                        } else if (er.ty === TY_STR) {
                            ex = existsFromString(er.str || '');
                        } else if (er.ty === TY_OBJ) {
                            for (var oi = 0; oi < DATA.objs.length; oi++) {
                                if (DATA.objs[oi][0] === er.id) {
                                    ex = true;
                                    break;
                                }
                            }
                        } else {
                            ex = er.ty !== TY_ERROR;
                        }
                    }
                    pushBool(ex);
                    break;
                }
                case 'call': {
                    var cv = popResolved();
                    if (cv.ty !== TY_WORDREF || cv.id < 1 || cv.id >= DATA.wordDispatches.length) {
                        emitRaw('ERROR: Invalid word reference.\n');
                    } else {
                        pushDispatchCall(cv.id);
                    }
                    break;
                }
                case 'word_of': {
                    var wt = popResolved();
                    var wr = popResolved();
                    var wnid = 0;
                    var wdid = 0;
                    if (wr.ty === TY_WORDREF) {
                        if (wr.id >= 1 && wr.id < DATA.wordDispatches.length) {
                            wnid = DATA.wordDispatches[wr.id][4];
                        } else if (wr.id < 0) {
                            wnid = -wr.id;
                        }
                    }
                    if (wnid > 0) {
                        if (wt.ty === TY_OBJ && wt.id > 0) {
                            wdid = findDispatchForObj(curRoom, wt.id, wnid);
                        } else if (wt.ty === TY_ROOM && wt.id >= 1 && wt.id < DATA.rooms.length) {
                            wdid = findDispatchForRoom(wt.id, wnid);
                        }
                    }
                    if (wdid > 0) {
                        pushVal(makeVal(TY_WORDREF, 0, wdid, ''));
                    } else {
                        pushVal(makeVal(TY_STR, 0, 0, ''));
                    }
                    break;
                }
                case 'player_take':
                    oid = popObjId();
                    if (oid > 0) {
                        sid = pickObjState(oid);
                        if (sid === curPlayer) {
                            emitRaw('ERROR: Cannot take the active player object.\n');
                        } else {
                            updateInv(oid, 1);
                        }
                    }
                    break;
                case 'player_use':
                    oid = popObjId();
                    if (oid > 0) {
                        sid = pickObjState(oid);
                        if (sid === curPlayer) {
                            emitRaw('ERROR: Cannot consume the active player object.\n');
                        } else {
                            sid = updateInv(oid, -1);
                            if (sid >= 0 && objAmount[sid] <= 0) {
                                objLoc[sid] = LOC_HIDDEN;
                            }
                        }
                    }
                    break;
                case 'player_drop':
                    oid = popObjId();
                    if (oid > 0) {
                        sid = pickObjState(oid);
                        if (sid === curPlayer) {
                            emitRaw('ERROR: Cannot drop the active player object.\n');
                        } else {
                            sid = updateInv(oid, -1);
                            if (sid >= 0) {
                                objLoc[sid] = curRoom;
                            }
                        }
                    }
                    break;
                case 'player_has':
                    oid = popObjId();
                    any = false;
                    if (oid > 0) {
                        for (j = 0; j < DATA.objStateName.length; j++) {
                            if (DATA.objStateName[j] === oid && sidInInventory(j, false)) {
                                any = true;
                                break;
                            }
                        }
                    }
                    pushBool(any);
                    break;
                case 'object_hide':
                    oid = popObjId();
                    if (oid > 0) {
                        sid = pickObjState(oid);
                        if (sid === curPlayer) {
                            emitRaw('ERROR: Cannot hide the active player object.\n');
                        } else if (sid >= 0) {
                            objLoc[sid] = LOC_HIDDEN;
                            objAmount[sid] = 0;
                        }
                    }
                    break;
                case 'object_show':
                    oid = popObjId();
                    if (oid > 0) {
                        sid = pickObjState(oid);
                        if (sid >= 0) {
                            objLoc[sid] = curRoom;
                            objAmount[sid] = 0;
                        }
                    }
                    break;
                case 'object_parent':
                    oid = popObjId();
                    if (oid <= 0) {
                        pushVal(makeVal(TY_ROOM, 0, LOC_HIDDEN, '#_hidden'));
                    } else {
                        sid = pickObjState(oid);
                        pushVal(parentCodeToVal(effectiveParent(sid)));
                    }
                    break;
                case 'object_inside':
                    oid = popObjId();
                    target = popResolved();
                    if (oid <= 0) {
                        pushBool(false);
                        break;
                    }
                    sid = pickObjState(oid);
                    if (sid < 0) {
                        pushBool(false);
                        break;
                    }
                    var ancLoc = 0;
                    if (target.ty === TY_ROOM && (target.id === LOC_HIDDEN || (target.id >= 1 && target.id < DATA.rooms.length))) {
                        ancLoc = target.id;
                    } else if (target.ty === TY_OBJ && target.id > 0) {
                        var apsid = pickObjState(target.id);
                        if (apsid < 0) {
                            pushBool(false);
                            break;
                        }
                        ancLoc = -3 - apsid;
                    } else {
                        pushBool(false);
                        break;
                    }
                    pushBool(sidIsInside(sid, ancLoc));
                    break;
                case 'object_count':
                    oid = popObjId();
                    if (oid <= 0) {
                        pushNum(0);
                        break;
                    }
                    sid = pickObjState(oid);
                    if (sid < 0) {
                        pushNum(0);
                        break;
                    }
                    var cnt = 0;
                    var tgtLoc = -3 - sid;
                    for (j = 0; j < DATA.objStateRoom.length; j++) {
                        if (effectiveParent(j) === tgtLoc) {
                            cnt++;
                        }
                    }
                    pushNum(cnt);
                    break;
                case 'object_children':
                    oid = popObjId();
                    if (oid > 0) {
                        sid = pickObjState(oid);
                        if (sid >= 0) {
                            var tgtC = -3 - sid;
                            var sortC = DATA.objStateSort || [];
                            for (j = sortC.length - 1; j >= 0; j--) {
                                var chSid = sortC[j];
                                if (effectiveParent(chSid) === tgtC) {
                                    pushVal(makeObjValFromSid(chSid));
                                }
                            }
                        }
                    }
                    break;
                case 'objects_here': {
                    var sortHere = DATA.objStateSort || [];
                    for (j = sortHere.length - 1; j >= 0; j--) {
                        var hereSid = sortHere[j];
                        if (hereSid === curPlayer) {
                            continue;
                        }
                        if (effectiveParent(hereSid) === curRoom) {
                            pushVal(makeObjValFromSid(hereSid));
                        }
                    }
                    break;
                }
                case 'ambiguous_objects':
                    for (j = ambigObjs.length - 1; j >= 0; j--) {
                        pushVal(makeObjValFromSid(ambigObjs[j]));
                    }
                    break;
                case 'room_name':
                    var rnVal = popResolved();
                    var rnOut = '';
                    if (rnVal.ty === TY_ROOM && rnVal.id >= 1 && rnVal.id < DATA.rooms.length) {
                        rnOut = DATA.rooms[rnVal.id].label || '';
                    } else if (rnVal.ty === TY_STR) {
                        for (j = 1; j < DATA.rooms.length; j++) {
                            if (DATA.rooms[j] && (DATA.rooms[j].nameRef === rnVal.str || DATA.rooms[j].name === rnVal.str)) {
                                rnOut = DATA.rooms[j].label || '';
                                break;
                            }
                        }
                    }
                    pushVal(makeVal(TY_STR, 0, 0, rnOut));
                    break;
                case 'object_name':
                    var onVal = popResolved();
                    var onOut = '';
                    if (onVal.ty === TY_OBJ && onVal.id > 0) {
                        var onSid = pickObjState(onVal.id);
                        if (onSid >= 0) {
                            onOut = DATA.objStateLabel ? DATA.objStateLabel[onSid] : DATA.objStateDisp[onSid].replace(/_/g, ' ');
                        }
                    }
                    pushVal(makeVal(TY_STR, 0, 0, onOut));
                    break;
                case 'current_room_name':
                    pushVal(makeVal(TY_STR, 0, 0, (curRoom >= 1 && curRoom < DATA.rooms.length) ? (DATA.rooms[curRoom].label || '') : ''));
                    break;
                case 'current_object_name':
                    var coOut = '';
                    if (ctxObj !== 0) {
                        var coSid = ctxObjStateId();
                        if (coSid >= 0) {
                            coOut = DATA.objStateLabel ? DATA.objStateLabel[coSid] : DATA.objStateDisp[coSid].replace(/_/g, ' ');
                        }
                    }
                    pushVal(makeVal(TY_STR, 0, 0, coOut));
                    break;
                case 'player_inventory':
                    var sortInv = DATA.objStateSort || [];
                    var pcodeInv = playerParentCode();
                    for (j = sortInv.length - 1; j >= 0; j--) {
                        var isid = sortInv[j];
                        if (effectiveParent(isid) === pcodeInv) {
                            pushVal(makeObjValFromSid(isid));
                        }
                    }
                    break;
                case 'quit':
                    quit = true;
                    break;
                case 'mud_unsupported':
                    emitRaw('ERROR: This command is only available in MUD mode.\n');
                    break;
            }
        }

        function pushRoomTransition(nextRoom) {
            var seq = finalizeActiveLookItems();
            if (curRoom >= 1 && curRoom < DATA.rooms.length && DATA.rooms[curRoom].exitFn >= 0) {
                ctxRoom = curRoom;
                ctxObj = 0;
                seq.push(fnFrame(DATA.rooms[curRoom].exitFn, false));
                seq.push({ cont: function () { flowSig = 0; } });
            }
            seq.push({
                cont: function () {
                    curRoom = nextRoom;
                    ctxRoom = curRoom;
                    ctxObj = 0;
                    focusObj = -1;
                    var nextRm = DATA.rooms[curRoom];
                    var enterSeq = [];
                    if (nextRm.enterFn >= 0) {
                        enterSeq.push(fnFrame(nextRm.enterFn, false));
                        enterSeq.push({ cont: function () { flowSig = 0; } });
                    }
                    var lookItems = lookItemsForRoom(nextRoom);
                    for (var li = 0; li < lookItems.length; li++) {
                        enterSeq.push(lookItems[li]);
                    }
                    pushSeq(enterSeq);
                }
            });
            pushSeq(seq);
        }

        function execWordAsync(w) {
            var v, slot, ok, rm, minv, maxv, isFloat;
            if (w === 'goto') {
                v = popResolved();
                if (v.ty !== TY_ROOM || v.id < 1 || v.id >= DATA.rooms.length) {
                    emitRaw('ERROR: Expected Room.\n');
                    return;
                }
                if (curPlayer >= 0 && curPlayer < objLoc.length) {
                    objLoc[curPlayer] = v.id;
                }
                pushRoomTransition(v.id);
                return;
            }
            if (w === 'player_set') {
                var pOid = popObjId();
                if (pOid <= 0) {
                    emitRaw('ERROR: Expected Object.\n');
                    return;
                }
                var pSid = pickObjState(pOid);
                if (pSid < 0) {
                    emitRaw('ERROR: Object does not exist.\n');
                    return;
                }
                var pRoom = sidEnclosingRoom(pSid);
                if (pRoom < 1 || pRoom >= DATA.rooms.length) {
                    emitRaw('ERROR: Cannot switch player to hidden object.\n');
                    return;
                }
                curPlayer = pSid;
                if (pRoom !== curRoom) {
                    pushRoomTransition(pRoom);
                }
                return;
            }
            if (w === 'object_move') {
                var mvOid = popObjId();
                var mvTarget = popResolved();
                if (mvOid <= 0) {
                    return;
                }
                var mvSid = pickObjState(mvOid);
                if (mvSid < 0) {
                    return;
                }
                if (mvTarget.ty === TY_ROOM && (mvTarget.id === LOC_HIDDEN || (mvTarget.id >= 1 && mvTarget.id < DATA.rooms.length))) {
                    if (mvSid === curPlayer && mvTarget.id === LOC_HIDDEN) {
                        emitRaw('ERROR: Cannot move active player to #_hidden.\n');
                        return;
                    }
                    objLoc[mvSid] = mvTarget.id;
                    objAmount[mvSid] = 0;
                    if (mvSid === curPlayer && mvTarget.id !== curRoom) {
                        pushRoomTransition(mvTarget.id);
                    }
                } else if (mvTarget.ty === TY_OBJ && mvTarget.id > 0) {
                    var mvPsid = pickObjState(mvTarget.id);
                    if (mvPsid < 0) {
                        return;
                    }
                    if (mvPsid === curPlayer) {
                        if (mvSid === curPlayer) {
                            emitRaw('ERROR: Cannot move object into itself.\n');
                            return;
                        }
                        updateInv(mvOid, 1);
                        return;
                    }
                    if (mvSid === mvPsid || sidIsInside(mvPsid, -3 - mvSid)) {
                        emitRaw('ERROR: Cannot move object into its own descendant.\n');
                        return;
                    }
                    objLoc[mvSid] = -3 - mvPsid;
                    objAmount[mvSid] = 0;
                    if (mvSid === curPlayer) {
                        var mvRoom = sidEnclosingRoom(mvSid);
                        if (mvRoom >= 1 && mvRoom < DATA.rooms.length && mvRoom !== curRoom) {
                            pushRoomTransition(mvRoom);
                        }
                    }
                } else {
                    emitRaw('ERROR: Expected Room or Object.\n');
                }
                return;
            }
            if (w === 'look') {
                var lookFin = finalizeActiveLookItems();
                var lookSeq = lookFin.slice(0);
                var lookItemsCur = lookItemsForRoom(curRoom);
                for (var lj = 0; lj < lookItemsCur.length; lj++) {
                    lookSeq.push(lookItemsCur[lj]);
                }
                pushSeq(lookSeq);
                return;
            }
            if (w === 'reset') {
                initState();
                resetReq = true;
                if (curRoom >= 1 && curRoom < DATA.rooms.length) {
                    rm = DATA.rooms[curRoom];
                    ctxRoom = curRoom;
                    ctxObj = 0;
                    var rseq = [];
                    if (rm.enterFn >= 0) {
                        rseq.push(fnFrame(rm.enterFn, false));
                        rseq.push({ cont: function () { flowSig = 0; } });
                    }
                    var resetLookItems = lookItemsForRoom(curRoom);
                    for (var rli = 0; rli < resetLookItems.length; rli++) {
                        rseq.push(resetLookItems[rli]);
                    }
                    rseq.push({ cont: function () { ctxRoom = 0; ctxObj = 0; } });
                    pushSeq(rseq);
                } else {
                    ctxRoom = 0;
                    ctxObj = 0;
                }
                return;
            }
            if (w === 'save') {
                slot = 'default';
                if (stack.length > 0) {
                    v = popResolved();
                    if (v.ty === TY_STR && v.str.length > 0) {
                        slot = v.str;
                    }
                }
                ok = false;
                try {
                    ok = storage.save(slot, exportState()) !== false;
                } catch (e) {
                    ok = false;
                }
                if (!ok) {
                    emitRaw('ERROR: Could not save game.\n');
                }
                return;
            }
            if (w === 'load') {
                slot = 'default';
                if (stack.length > 0) {
                    v = popResolved();
                    if (v.ty === TY_STR && v.str.length > 0) {
                        slot = v.str;
                    }
                }
                var saved = null;
                try {
                    saved = storage.load(slot);
                } catch (e) {
                    saved = null;
                }
                if (saved === null || typeof saved === 'undefined') {
                    emitRaw('ERROR: Could not load game.\n');
                    return;
                }
                if (!importState(saved)) {
                    emitRaw('ERROR: Invalid save file.\n');
                    return;
                }
                var loadFin = finalizeActiveLookItems();
                var loadSeq = loadFin.slice(0);
                var loadLookItems = lookItemsForRoom(curRoom);
                for (var lli = 0; lli < loadLookItems.length; lli++) {
                    loadSeq.push(loadLookItems[lli]);
                }
                pushSeq(loadSeq);
                return;
            }
            if (w === 'input' || w === 'input_word' || w === 'input_password') {
                if (w === 'input_password' && !stripProtocol) {
                    emitRaw('<# password_mode #>\n');
                }
                printPrompt();
                waitState = { kind: w };
                return;
            }
            if (w === 'input_number' || w === 'input_float') {
                isFloat = (w === 'input_float');
                minv = -1e15;
                maxv = 1e15;
                if (stack.length >= 2) {
                    maxv = popNum();
                    minv = popNum();
                    if (minv > maxv) {
                        var tmp = minv;
                        minv = maxv;
                        maxv = tmp;
                    }
                }
                printPrompt();
                waitState = { kind: w, isFloat: isFloat, minv: minv, maxv: maxv };
                return;
            }
            if (w === 'object_describe') {
                var odv = popResolved();
                if (odv.ty !== TY_OBJ || odv.id <= 0) {
                    emitRaw('ERROR: Expected Object.\n');
                    return;
                }
                var odSid = pickObjState(odv.id);
                if (odSid < 0 || findObjByScope(DATA.objStateRoom[odSid], DATA.objStateName[odSid]) < 0) {
                    emitRaw('ERROR: File for object [' + (odv.str || '') + '] does not exist.\n');
                    return;
                }
                var odItems = objectDescribeItems(odSid, ctxRoom, ctxObj, null);
                pushSeq(odItems);
                return;
            }
            if (w === 'object_moved') {
                var omv = popResolved();
                if (omv.ty !== TY_OBJ || omv.id <= 0) {
                    emitRaw('ERROR: Expected Object.\n');
                    return;
                }
                var omSid = pickObjState(omv.id);
                if (omSid < 0 || findObjByScope(DATA.objStateRoom[omSid], DATA.objStateName[omSid]) < 0) {
                    emitRaw('ERROR: File for object [' + (omv.str || '') + '] does not exist.\n');
                    return;
                }
                pushBool(objectMovedSid(omSid));
                return;
            }
            if (w === 'object_children_print') {
                var chOid = popObjId();
                if (chOid > 0) {
                    var chSid = pickObjState(chOid);
                    if (chSid >= 0) {
                        var tgt = -3 - chSid;
                        var sortOrder = DATA.objStateSort || [];
                        var chLines = [];
                        for (var cj = 0; cj < sortOrder.length; cj++) {
                            var csid = sortOrder[cj];
                            if (effectiveParent(csid) === tgt) {
                                var cdisp = DATA.objStateLabel ? DATA.objStateLabel[csid] : DATA.objStateDisp[csid].replace(/_/g, ' ');
                                chLines.push(objAmount[csid] > 1 ? cdisp + ' (x' + objAmount[csid] + ')\n' : cdisp + '\n');
                            }
                        }
                        if (chLines.length > 0) {
                            emitRaw(chLines.join(''));
                        } else {
                            var cEmptyFn = msgFn('_message_contents_empty');
                            if (cEmptyFn >= 0) {
                                pushSeq([fnFrame(cEmptyFn, false), { cont: function () { flowSig = 0; } }]);
                            }
                        }
                    }
                }
                return;
            }
            if (w === 'player_inventory_print') {
                var sortPr = DATA.objStateSort || [];
                var pcodePr = playerParentCode();
                var invLines = [];
                for (var ij = 0; ij < sortPr.length; ij++) {
                    var isid = sortPr[ij];
                    if (effectiveParent(isid) === pcodePr) {
                        var idisp = DATA.objStateLabel ? DATA.objStateLabel[isid] : DATA.objStateDisp[isid].replace(/_/g, ' ');
                        invLines.push(objAmount[isid] > 1 ? idisp + ' (x' + objAmount[isid] + ')\n' : idisp + '\n');
                    }
                }
                if (invLines.length === 0) {
                    var invEmptyFn = msgFn('_message_inventory_empty');
                    if (invEmptyFn >= 0) {
                        pushSeq([fnFrame(invEmptyFn, false), { cont: function () { flowSig = 0; } }]);
                    }
                } else {
                    var invHdrFn = msgFn('_message_inventory_header');
                    if (invHdrFn >= 0) {
                        pushSeq([
                            fnFrame(invHdrFn, false),
                            { cont: function () { flowSig = 0; emitRaw(invLines.join('')); } }
                        ]);
                    } else {
                        emitRaw(invLines.join(''));
                    }
                }
                return;
            }
            execSyncWord(w);
        }

        function startChoice(choiceIdx) {
            var ch = DATA.choices[choiceIdx];
            if (!ch || !ch.options) {
                return;
            }
            var vis = [];
            var autoNum = 1;
            for (var j = 0; j < ch.options.length; j++) {
                var opt = ch.options[j];
                if (!runChoiceCondSync(opt.condFn)) {
                    continue;
                }
                var key, val, valLow, hdr, full;
                if (opt.autoNum || opt.key === '0') {
                    key = String(autoNum);
                    val = opt.value ? opt.value : key;
                    valLow = val.toLowerCase();
                    if (opt.header.length > 0) {
                        hdr = autoNum + ' ' + opt.header;
                    } else {
                        hdr = String(autoNum);
                    }
                    full = hdr.toLowerCase();
                    autoNum++;
                } else {
                    key = opt.key;
                    val = opt.value ? opt.value : opt.key;
                    valLow = val.toLowerCase();
                    hdr = opt.header;
                    full = opt.full;
                }
                vis.push({
                    key: key,
                    value: val,
                    valueLow: valLow,
                    header: hdr,
                    full: full,
                    desc: opt.desc,
                    bodyFn: opt.bodyFn
                });
            }
            if (vis.length === 0) {
                return;
            }
            function showPrompt() {
                if (ch.prompt.length > 0) {
                    emitRaw(ch.prompt + '\n');
                }
                for (var k = 0; k < vis.length; k++) {
                    emitRaw(vis[k].header + '\n');
                }
                printPrompt();
                if (onChoices) {
                    var uiOpts = [];
                    for (var u = 0; u < vis.length; u++) {
                        uiOpts.push({
                            key: vis[u].key,
                            value: vis[u].value,
                            label: vis[u].header,
                            text: vis[u].header,
                            description: vis[u].desc
                        });
                    }
                    onChoices(uiOpts);
                }
                flushOut();
            }
            waitState = { kind: 'choice', vis: vis, show: showPrompt };
            showPrompt();
        }

        function isIgnoredTok(t) {
            if (!DATA.hasIgnore) {
                return false;
            }
            var wid = inpWordId[t];
            return wid !== 0 && DATA.wordIgnore[wid] === 1;
        }

        function isInputSep(s, idx) {
            var ch = s.charAt(idx);
            if (ch === '.') {
                var prevC = idx > 0 ? s.charCodeAt(idx - 1) : 0;
                var nextC = idx + 1 < s.length ? s.charCodeAt(idx + 1) : 0;
                return !(prevC >= 48 && prevC <= 57 && nextC >= 48 && nextC <= 57);
            }
            return ch === ',' || ch === '!' || ch === '?' || ch === ';' || ch === ':';
        }

        function applyPhraseAliases() {
            var phrases = DATA.phraseAliases || [];
            var splits = DATA.splitAliases || [];
            if (inpTokens.length === 0 || (phrases.length === 0 && splits.length === 0)) {
                return;
            }
            var i, j, k, m;
            if (phrases.length > 0) {
                var outToks = [], outWid = [], outNumOk = [], outNumVal = [], outUsed = [];
                i = 0;
                while (i < inpTokens.length && outToks.length < 32) {
                    var matched = false;
                    if (inpTokens[i].charAt(0) !== '"') {
                        for (k = 0; k < phrases.length; k++) {
                            var pa = phrases[k];
                            var plen = pa.pat.length;
                            if (i + plen > inpTokens.length) {
                                continue;
                            }
                            var ok = true;
                            for (m = 0; m < plen; m++) {
                                if (inpTokens[i + m].charAt(0) === '"' || inpWordId[i + m] !== pa.pat[m]) {
                                    ok = false;
                                    break;
                                }
                            }
                            if (ok) {
                                for (m = 0; m < pa.canon.length && outToks.length < 32; m++) {
                                    var cwid = pa.canon[m];
                                    outToks.push(DATA.words[cwid]);
                                    outWid.push(cwid);
                                    outNumOk.push(false);
                                    outNumVal.push(0);
                                    outUsed.push(false);
                                }
                                i += plen;
                                matched = true;
                                break;
                            }
                        }
                    }
                    if (!matched) {
                        outToks.push(inpTokens[i]);
                        outWid.push(inpWordId[i]);
                        outNumOk.push(inpNumOk[i]);
                        outNumVal.push(inpNumVal[i]);
                        outUsed.push(false);
                        i++;
                    }
                }
                inpTokens = outToks;
                inpWordId = outWid;
                inpNumOk = outNumOk;
                inpNumVal = outNumVal;
                inpUsed = outUsed;
            }
            for (k = 0; k < splits.length; k++) {
                var sp = splits[k];
                i = 0;
                while (i + 1 < inpTokens.length) {
                    if (inpTokens[i].charAt(0) === '"' || inpWordId[i] !== sp.first) {
                        i++;
                        continue;
                    }
                    var matchJ = -1;
                    for (j = inpTokens.length - 1; j > i; j--) {
                        if (inpTokens[j].charAt(0) !== '"' && inpWordId[j] === sp.last) {
                            matchJ = j;
                            break;
                        }
                    }
                    if (matchJ < 0) {
                        i++;
                        continue;
                    }
                    var sToks = [], sWid = [], sNumOk = [], sNumVal = [], sUsed = [];
                    var pushExisting = function (idx) {
                        if (sToks.length >= 32) return;
                        sToks.push(inpTokens[idx]);
                        sWid.push(inpWordId[idx]);
                        sNumOk.push(inpNumOk[idx]);
                        sNumVal.push(inpNumVal[idx]);
                        sUsed.push(false);
                    };
                    for (m = 0; m < i; m++) pushExisting(m);
                    for (m = 0; m < sp.canon.length && sToks.length < 32; m++) {
                        var scwid = sp.canon[m];
                        sToks.push(DATA.words[scwid]);
                        sWid.push(scwid);
                        sNumOk.push(false);
                        sNumVal.push(0);
                        sUsed.push(false);
                    }
                    for (m = i + 1; m < matchJ; m++) pushExisting(m);
                    for (m = matchJ + 1; m < inpTokens.length; m++) pushExisting(m);
                    inpTokens = sToks;
                    inpWordId = sWid;
                    inpNumOk = sNumOk;
                    inpNumVal = sNumVal;
                    inpUsed = sUsed;
                    i += sp.canon.length;
                }
            }
        }

        function tokenizeLine(line) {
            var lowered = String(line).toLowerCase();
            inpTokens = [];
            inpWordId = [];
            inpNumOk = [];
            inpNumVal = [];
            inpUsed = [];
            var pos = 0;
            var len = lowered.length;
            while (pos < len && inpTokens.length < 32) {
                while (pos < len && (/\s/.test(lowered.charAt(pos)) || isInputSep(lowered, pos))) {
                    pos++;
                }
                if (pos >= len) {
                    break;
                }
                var start = pos;
                if (lowered.charAt(pos) === '"') {
                    pos++;
                    while (pos < len && lowered.charAt(pos) !== '"') {
                        if (lowered.charAt(pos) === '\\' && pos + 1 < len) {
                            pos++;
                        }
                        pos++;
                    }
                    if (lowered.charAt(pos) === '"') {
                        pos++;
                    }
                } else {
                    while (pos < len && !/\s/.test(lowered.charAt(pos)) && !isInputSep(lowered, pos)) {
                        pos++;
                    }
                }
                var tok = lowered.slice(start, pos);
                inpTokens.push(tok);
                var wid = Object.prototype.hasOwnProperty.call(wordIdMap, tok) ? wordIdMap[tok] : 0;
                inpWordId.push(wid);
                var np = parseDoubleStrict(tok);
                inpNumOk.push(np.ok);
                inpNumVal.push(np.val);
                inpUsed.push(false);
            }
            applyPhraseAliases();
        }

        function clearCmdVars() {
            for (var j = 0; j < DATA.varNameCount; j++) {
                cmdVarSet[j] = false;
            }
        }

        function resetUsed() {
            for (var j = 0; j < inpTokens.length; j++) {
                inpUsed[j] = false;
            }
        }

        function msgFn(key) {
            if (DATA.msgFns && Object.prototype.hasOwnProperty.call(DATA.msgFns, key)) {
                return DATA.msgFns[key];
            }
            return -1;
        }

        function setTempStr(slot, s) {
            if (slot >= 0 && slot < tempVars.length) {
                tempVars[slot] = makeVal(TY_STR, 0, 0, s);
            }
        }

        function objDispStr(sid) {
            if (sid >= 0 && sid < DATA.objStateDisp.length) {
                if (DATA.objStateLabel && sid < DATA.objStateLabel.length) {
                    return DATA.objStateLabel[sid];
                }
                return DATA.objStateDisp[sid].replace(/_/g, ' ');
            }
            return '';
        }

        function cmdDispStr(cmdIdx) {
            var cmd = DATA.cmds[cmdIdx];
            var patStart = cmd[0], patLen = cmd[1];
            var parts = [];
            for (var p = 0; p < patLen; p++) {
                var it = DATA.patterns[patStart + p];
                if (it[0] === 0 && it[1] > 0 && it[1] < DATA.words.length) {
                    parts.push(DATA.words[it[1]]);
                }
            }
            return parts.join(' ');
        }

        function runDiagMsg(msgKey, roomCtx, objCtx) {
            var fnIdx = msgFn(msgKey);
            pushSeq([
                cbItem('_before_unknown_command'),
                { cont: function () { ctxRoom = roomCtx; ctxObj = objCtx; } },
                fnIdx >= 0 ? fnFrame(fnIdx, false) : null,
                { cont: function () { flowSig = 0; } },
                cbItem('_after_unknown_command')
            ]);
        }

        function scoreObjOnTokensEx(oid, baseUsed) {
            var obj = DATA.objs[oid];
            var localUsed = baseUsed.slice();
            var j, t, ok, twid, canon, score;
            var exact = 0;
            var mandStart = obj[6], mandCount = obj[7], optStart = obj[8], optCount = obj[9];
            if (mandCount === 0) {
                twid = obj[1];
                canon = DATA.wordCanon[twid];
                ok = false;
                for (t = 0; t < inpTokens.length; t++) {
                    if (!localUsed[t] && inpWordId[t] !== 0 && inpWordId[t] === twid) {
                        ok = true;
                        exact++;
                        break;
                    }
                }
                if (!ok) {
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!localUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                            ok = true;
                            break;
                        }
                    }
                }
                if (!ok) {
                    return { score: 0, exact: 0 };
                }
                score = 10;
            } else {
                for (j = 0; j < mandCount; j++) {
                    twid = DATA.wordIdList[mandStart + j];
                    canon = DATA.wordCanon[twid];
                    ok = false;
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!localUsed[t] && inpWordId[t] !== 0 && inpWordId[t] === twid) {
                            localUsed[t] = true;
                            ok = true;
                            exact++;
                            break;
                        }
                    }
                    if (!ok) {
                        for (t = 0; t < inpTokens.length; t++) {
                            if (!localUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                                localUsed[t] = true;
                                ok = true;
                                break;
                            }
                        }
                    }
                    if (!ok) {
                        return { score: 0, exact: 0 };
                    }
                }
                score = 10 + mandCount;
            }
            for (j = 0; j < optCount; j++) {
                twid = DATA.wordIdList[optStart + j];
                canon = DATA.wordCanon[twid];
                ok = false;
                for (t = 0; t < inpTokens.length; t++) {
                    if (!localUsed[t] && inpWordId[t] !== 0 && inpWordId[t] === twid) {
                        localUsed[t] = true;
                        ok = true;
                        exact++;
                        break;
                    }
                }
                if (!ok) {
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!localUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                            localUsed[t] = true;
                            ok = true;
                            break;
                        }
                    }
                }
                score += ok ? 5 : -1;
            }
            if (score <= 0) {
                return { score: 0, exact: 0 };
            }
            return { score: score, exact: exact };
        }

        function scoreObjOnTokens(oid, baseUsed) {
            return scoreObjOnTokensEx(oid, baseUsed).score;
        }

        function earliestObjPos(oid, baseUsed) {
            var obj = DATA.objs[oid];
            var earliest = inpTokens.length;
            var j, t, canon;
            var mandStart = obj[6], mandCount = obj[7], optStart = obj[8], optCount = obj[9];
            if (mandCount === 0) {
                canon = DATA.wordCanon[obj[1]];
                for (t = 0; t < inpTokens.length; t++) {
                    if (!baseUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                        if (t < earliest) earliest = t;
                        break;
                    }
                }
            } else {
                for (j = 0; j < mandCount; j++) {
                    canon = DATA.wordCanon[DATA.wordIdList[mandStart + j]];
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!baseUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                            if (t < earliest) earliest = t;
                            break;
                        }
                    }
                }
            }
            for (j = 0; j < optCount; j++) {
                canon = DATA.wordCanon[DATA.wordIdList[optStart + j]];
                for (t = 0; t < inpTokens.length; t++) {
                    if (!baseUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                        if (t < earliest) earliest = t;
                        break;
                    }
                }
            }
            return earliest;
        }

        function consumeObjWords(oid) {
            var obj = DATA.objs[oid];
            var j, t, canon;
            var mandStart = obj[6], mandCount = obj[7], optStart = obj[8], optCount = obj[9];
            if (mandCount === 0) {
                canon = DATA.wordCanon[obj[1]];
                for (t = 0; t < inpTokens.length; t++) {
                    if (!inpUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                        inpUsed[t] = true;
                        break;
                    }
                }
            } else {
                for (j = 0; j < mandCount; j++) {
                    canon = DATA.wordCanon[DATA.wordIdList[mandStart + j]];
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!inpUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                            inpUsed[t] = true;
                            break;
                        }
                    }
                }
            }
            for (j = 0; j < optCount; j++) {
                canon = DATA.wordCanon[DATA.wordIdList[optStart + j]];
                for (t = 0; t < inpTokens.length; t++) {
                    if (!inpUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                        inpUsed[t] = true;
                        break;
                    }
                }
            }
        }

        function inCurRoomList(oid) {
            if (curRoom < 1 || curRoom >= DATA.rooms.length) {
                return false;
            }
            var rm = DATA.rooms[curRoom];
            for (var j = 0; j < rm.objCount; j++) {
                if (DATA.roomObjList[rm.objStart + j] === oid) {
                    return true;
                }
            }
            return false;
        }

        function isObjCurrentlyAccessible(oid) {
            var obj = DATA.objs[oid];
            var sid = obj[2];
            var imp = inCurRoomList(oid) ? curRoom : LOC_HIDDEN;
            if (!sidInScope(sid, imp)) {
                return false;
            }
            if (!runGuardSync(obj[4])) {
                return false;
            }
            return true;
        }

        function matchCmdPooledEx(cmdIdx) {
            var cmd = DATA.cmds[cmdIdx];
            var patStart = cmd[0], patLen = cmd[1];
            clearCmdVars();
            var p, t, it, kind, val, matched;
            var exact = 0;
            var matchPos = [];
            for (p = 0; p < patLen; p++) {
                it = DATA.patterns[patStart + p];
                kind = it[0];
                val = it[1];
                matched = false;
                if (kind === 4) {
                    continue;
                }
                if (kind === 3) {
                    var bestScore = 0;
                    var bestPos = inpTokens.length + 1;
                    var bestOid = -1;
                    for (var oid = 0; oid < DATA.objs.length; oid++) {
                        if (!isObjCurrentlyAccessible(oid)) {
                            continue;
                        }
                        var oRes = scoreObjOnTokensEx(oid, inpUsed);
                        if (oRes.score > 0) {
                            var tot = oRes.score * 64 + oRes.exact * 2;
                            var pos = earliestObjPos(oid, inpUsed);
                            if (tot > bestScore || (tot === bestScore && pos < bestPos)) {
                                bestScore = tot;
                                bestPos = pos;
                                bestOid = oid;
                            }
                        }
                    }
                    if (bestOid >= 0) {
                        consumeObjWords(bestOid);
                        var bo = DATA.objs[bestOid];
                        cmdVars[val] = makeVal(TY_OBJ, 0, bo[0], '@' + DATA.objStateDisp[bo[2]]);
                        cmdVarSet[val] = true;
                        matchPos.push(bestPos);
                        matched = true;
                    }
                } else if (kind === 1) {
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!inpUsed[t] && !(DATA.hasIgnore && isIgnoredTok(t))) {
                            inpUsed[t] = true;
                            cmdVars[val] = makeVal(TY_STR, 0, 0, inpTokens[t]);
                            cmdVarSet[val] = true;
                            matchPos.push(t);
                            matched = true;
                            break;
                        }
                    }
                } else if (kind === 2) {
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!inpUsed[t] && inpNumOk[t]) {
                            inpUsed[t] = true;
                            cmdVars[val] = makeVal(TY_NUM, inpNumVal[t], 0, '');
                            cmdVarSet[val] = true;
                            matchPos.push(t);
                            matched = true;
                            break;
                        }
                    }
                } else {
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!inpUsed[t] && inpWordId[t] === val) {
                            inpUsed[t] = true;
                            exact++;
                            matchPos.push(t);
                            matched = true;
                            break;
                        }
                    }
                    if (!matched) {
                        var canon = DATA.wordCanon[val];
                        for (t = 0; t < inpTokens.length; t++) {
                            if (!inpUsed[t] && inpWordId[t] !== 0 && DATA.wordCanon[inpWordId[t]] === canon) {
                                inpUsed[t] = true;
                                matchPos.push(t);
                                matched = true;
                                break;
                            }
                        }
                    }
                }
                if (!matched) {
                    clearCmdVars();
                    return { ok: false, exact: 0, inOrder: 0 };
                }
            }
            for (p = 0; p < patLen; p++) {
                it = DATA.patterns[patStart + p];
                if (it[0] === 4) {
                    var rem = [];
                    var started = false;
                    for (t = 0; t < inpTokens.length; t++) {
                        if (!inpUsed[t]) {
                            if (DATA.hasIgnore && !started && isIgnoredTok(t)) {
                                continue;
                            }
                            started = true;
                            rem.push(inpTokens[t]);
                            inpUsed[t] = true;
                        }
                    }
                    if (rem.length === 0) {
                        clearCmdVars();
                        return { ok: false, exact: 0, inOrder: 0 };
                    }
                    cmdVars[it[1]] = makeVal(TY_STR, 0, 0, rem.join(' '));
                    cmdVarSet[it[1]] = true;
                }
            }
            if (DATA.hasIgnore) {
                for (t = 0; t < inpTokens.length; t++) {
                    if (!inpUsed[t] && !isIgnoredTok(t)) {
                        clearCmdVars();
                        return { ok: false, exact: 0, inOrder: 0 };
                    }
                }
            }
            var inOrder = 0;
            if (matchPos.length >= 2) {
                inOrder = 1;
                for (t = 1; t < matchPos.length; t++) {
                    if (matchPos[t] <= matchPos[t - 1]) {
                        inOrder = 0;
                        break;
                    }
                }
            }
            return { ok: true, exact: exact, inOrder: inOrder };
        }

        function matchCmdPooled(cmdIdx) {
            return matchCmdPooledEx(cmdIdx).ok;
        }

        function matchCmdEx(cmdIdx) {
            resetUsed();
            return matchCmdPooledEx(cmdIdx);
        }

        function matchCmd(cmdIdx) {
            resetUsed();
            return matchCmdPooled(cmdIdx);
        }

        function scoreObjEx(oid) {
            resetUsed();
            return scoreObjOnTokensEx(oid, inpUsed);
        }

        function scoreObj(oid) {
            resetUsed();
            return scoreObjOnTokens(oid, inpUsed);
        }

        function objAccessible(oid) {
            var obj = DATA.objs[oid];
            if (!sidInScope(obj[2], curRoom)) {
                return false;
            }
            if (!runGuardSync(obj[4])) {
                return false;
            }
            return true;
        }

        function tryObjCmds(oid, targetOid, objScore, objExact, best) {
            var obj = DATA.objs[oid];
            var start = obj[10], count = obj[11];
            var matchedAny = false;
            var savedRoom = ctxRoom;
            var savedObj = ctxObj;
            var targetRoom = DATA.objs[targetOid][12] || curRoom;
            var targetName = DATA.objs[targetOid][0];
            var targetSid = DATA.objs[targetOid][2];
            // Words spent matching the target object stay spent: command
            // matching runs on the remaining pool (each word counts once).
            resetUsed();
            consumeObjWords(targetOid);
            var savedUsed = inpUsed.slice();
            for (var j = 0; j < count; j++) {
                var cidx = start + j;
                var cmd = DATA.cmds[cidx];
                if (cmd[2] >= 0) {
                    ctxRoom = targetRoom;
                    ctxObj = targetName;
                    var guardOk = runGuardSync(cmd[2]);
                    ctxRoom = savedRoom;
                    ctxObj = savedObj;
                    if (!guardOk) {
                        continue;
                    }
                }
                inpUsed = savedUsed.slice();
                var mr = matchCmdPooledEx(cidx);
                if (mr.ok) {
                    var primary = cmd[1] + 1 + objScore;
                    var sc = primary * 64 + (mr.exact + objExact) * 2 + mr.inOrder;
                    matchedAny = true;
                    if (sc > best.score) {
                        best.score = sc;
                        best.cmd = cidx;
                        best.obj = targetOid;
                        best.ambigSids = [targetSid];
                    } else if (sc === best.score) {
                        if (best.ambigSids.indexOf(targetSid) === -1) {
                            best.ambigSids.push(targetSid);
                        }
                    }
                }
            }
            return matchedAny;
        }

        function tryObjChain(oid, objScore, objExact, best) {
            var cur = oid;
            var depth = 0;
            while (cur >= 0 && depth < 16) {
                var matched = tryObjCmds(cur, oid, objScore, objExact, best);
                if (matched) {
                    break;
                }
                cur = DATA.objs[cur][5];
                depth++;
            }
        }

        function seedRoomTempVars(roomId) {
            if (roomId < 1 || roomId >= DATA.rooms.length) {
                return;
            }
            var seeds = DATA.rooms[roomId].seedTemps;
            if (!seeds) {
                return;
            }
            for (var j = 0; j < seeds.length; j++) {
                var st = seeds[j];
                tempVars[st.s] = makeVal(st.t, st.n || 0, st.i || 0, st.v || '');
            }
        }

        function cmdIsGeneric(cmdIdx) {
            var cmd = DATA.cmds[cmdIdx];
            var patStart = cmd[0], patLen = cmd[1];
            for (var p = 0; p < patLen; p++) {
                if (DATA.patterns[patStart + p][0] !== 0) {
                    return true;
                }
            }
            return false;
        }

        function tryFocusMatch() {
            var foid = focusObj;
            if (inpTokens.length === 0 || foid < 0 || foid >= DATA.objs.length) {
                return false;
            }
            if (!isObjCurrentlyAccessible(foid)) {
                focusObj = -1;
                return false;
            }
            var focusSid = DATA.objs[foid][2];
            var focusParent = DATA.objs[foid][5];
            var j;
            if (focusParent >= 0 && focusParent !== DATA.implicitParentId) {
                for (j = 0; j < DATA.objs.length; j++) {
                    if (DATA.objs[j][2] === focusSid) {
                        continue;
                    }
                    if (DATA.objs[j][5] === focusParent && isObjCurrentlyAccessible(j) && scoreObj(j) > 0) {
                        return false;
                    }
                }
            }
            var cur = foid;
            var depth = 0;
            var bestScore = 0;
            var bestCmd = -1;
            var savedRoom = ctxRoom;
            var savedObj = ctxObj;
            var targetRoom = DATA.objs[foid][12] || curRoom;
            var targetName = DATA.objs[foid][0];
            while (cur >= 0 && depth < 16) {
                var obj = DATA.objs[cur];
                var start = obj[10], count = obj[11];
                var matchedAny = false;
                for (j = 0; j < count; j++) {
                    var cidx = start + j;
                    var cmd = DATA.cmds[cidx];
                    if (cmd[1] < 2) {
                        continue;
                    }
                    if (cmd[2] >= 0) {
                        ctxRoom = targetRoom;
                        ctxObj = targetName;
                        var guardOk = runGuardSync(cmd[2]);
                        ctxRoom = savedRoom;
                        ctxObj = savedObj;
                        if (!guardOk) {
                            continue;
                        }
                    }
                    var mr = matchCmdEx(cidx);
                    if (mr.ok) {
                        var sc = (cmd[1] + 2) * 64 + mr.exact * 2 + mr.inOrder;
                        matchedAny = true;
                        if (sc > bestScore) {
                            bestScore = sc;
                            bestCmd = cidx;
                        }
                    }
                }
                if (matchedAny) {
                    break;
                }
                cur = obj[5];
                depth++;
            }
            if (bestCmd < 0) {
                return false;
            }
            matchCmd(bestCmd);
            ctxRoom = targetRoom;
            ctxObj = targetName;
            var bodyFn = DATA.cmds[bestCmd][3];
            pushSeq([
                cbItem('_before_known_command'),
                bodyFn >= 0 ? fnFrame(bodyFn, false) : null,
                { cont: function () { flowSig = 0; clearCmdVars(); } },
                cbItem('_after_known_command')
            ]);
            return true;
        }

        function dispatchInput() {
            ambigObjs = [];
            if (inpTokens.length === 0 && DATA.hasEmptyCfg) {
                var emptyFn = msgFn('_message_empty_input');
                if (emptyFn >= 0) {
                    ctxRoom = curRoom;
                    ctxObj = 0;
                    pushSeq([
                        fnFrame(emptyFn, false),
                        { cont: function () { flowSig = 0; } }
                    ]);
                }
                return;
            }

            var best = { score: 0, cmd: -1, obj: -1, ambigSids: [] };
            var rm = DATA.rooms[curRoom];
            var j, oid, oRes, sc, sid, names, k;

            for (j = 0; j < rm.objCount; j++) {
                oid = DATA.roomObjList[rm.objStart + j];
                if (!objAccessible(oid)) {
                    continue;
                }
                oRes = scoreObjEx(oid);
                if (oRes.score <= 0) {
                    continue;
                }
                tryObjChain(oid, oRes.score, oRes.exact, best);
            }

            for (j = 0; j < DATA.objs.length; j++) {
                sid = DATA.objs[j][2];
                if (!sidChainReaches(sid, curRoom, 0, true, LOC_HIDDEN)) {
                    continue;
                }
                if (!runGuardSync(DATA.objs[j][4])) {
                    continue;
                }
                oRes = scoreObjEx(j);
                if (oRes.score <= 0) {
                    continue;
                }
                tryObjChain(j, oRes.score, oRes.exact, best);
            }

            for (j = 0; j < DATA.objs.length; j++) {
                sid = DATA.objs[j][2];
                if (!sidInInventory(sid, true)) {
                    continue;
                }
                if (!runGuardSync(DATA.objs[j][4])) {
                    continue;
                }
                oRes = scoreObjEx(j);
                if (oRes.score <= 0) {
                    continue;
                }
                tryObjChain(j, oRes.score, oRes.exact, best);
            }

            if (best.ambigSids.length > 1) {
                ambigObjs = best.ambigSids.slice();
                names = [];
                for (k = 0; k < ambigObjs.length; k++) {
                    names.push(objDispStr(ambigObjs[k]));
                }
                setTempStr(DATA.tempSlotObjs, names.join(', '));
                setTempStr(DATA.tempSlotCmd, cmdDispStr(best.cmd));
                runDiagMsg('_message_ambiguous', curRoom, 0);
                return;
            }

            if (best.score > 0 && best.cmd >= 0) {
                var bestObj = best.obj;
                focusObj = bestObj;
                resetUsed();
                consumeObjWords(bestObj);
                matchCmdPooled(best.cmd);
                ctxRoom = DATA.objs[bestObj][12] || curRoom;
                ctxObj = DATA.objs[bestObj][0];
                var bodyFn = DATA.cmds[best.cmd][3];
                pushSeq([
                    cbItem('_before_known_command'),
                    bodyFn >= 0 ? fnFrame(bodyFn, false) : null,
                    { cont: function () { flowSig = 0; clearCmdVars(); } },
                    cbItem('_after_known_command')
                ]);
                return;
            }

            var bestRmScore = -1;
            var bestRmCmd = -1;
            for (j = 0; j < rm.cmdCount; j++) {
                var rcidx = rm.cmdStart + j;
                var rcmd = DATA.cmds[rcidx];
                if (!runGuardSync(rcmd[2])) {
                    continue;
                }
                var rmRes = matchCmdEx(rcidx);
                if (rmRes.ok) {
                    sc = rcmd[1] * 64 + rmRes.exact * 2 + rmRes.inOrder;
                    if (sc > bestRmScore) {
                        bestRmScore = sc;
                        bestRmCmd = rcidx;
                    }
                }
            }
            if (bestRmCmd >= 0) {
                var wrm = DATA.cmds[bestRmCmd];
                matchCmd(bestRmCmd);
                ctxRoom = curRoom;
                ctxObj = 0;
                pushSeq([
                    cbItem('_before_known_command'),
                    wrm[3] >= 0 ? fnFrame(wrm[3], false) : null,
                    { cont: function () { flowSig = 0; clearCmdVars(); } },
                    cbItem('_after_known_command')
                ]);
                return;
            }

            var bestGlScore = -1;
            var bestGlCmd = -1;
            for (j = 0; j < DATA.globalCmdCount; j++) {
                var gcidx = DATA.globalCmdStart + j;
                var gcmd = DATA.cmds[gcidx];
                if (!runGuardSync(gcmd[2])) {
                    continue;
                }
                var glRes = matchCmdEx(gcidx);
                if (glRes.ok) {
                    sc = gcmd[1] * 64 + glRes.exact * 2 + glRes.inOrder;
                    if (sc > bestGlScore) {
                        bestGlScore = sc;
                        bestGlCmd = gcidx;
                    }
                }
            }
            if (bestGlCmd >= 0) {
                var wgl = DATA.cmds[bestGlCmd];
                if (cmdIsGeneric(bestGlCmd)) {
                    if (tryFocusMatch()) {
                        return;
                    }
                }
                matchCmd(bestGlCmd);
                ctxRoom = curRoom;
                ctxObj = 0;
                pushSeq([
                    cbItem('_before_known_command'),
                    wgl[3] >= 0 ? fnFrame(wgl[3], false) : null,
                    { cont: function () { flowSig = 0; clearCmdVars(); } },
                    cbItem('_after_known_command')
                ]);
                return;
            }

            /* Step 3: Unconditionally scan accessible bare objects for display & Step 5 diagnostics */
            var bestBareScore = 0;
            var bareOids = [];
            var bareSids = [];
            function recordBare(coid, csid, csc) {
                if (csc > bestBareScore) {
                    bestBareScore = csc;
                    bareOids = [coid];
                    bareSids = [csid];
                } else if (csc === bestBareScore && bareSids.indexOf(csid) === -1) {
                    bareOids.push(coid);
                    bareSids.push(csid);
                }
            }
            for (j = 0; j < rm.objCount; j++) {
                oid = DATA.roomObjList[rm.objStart + j];
                if (!objAccessible(oid)) {
                    continue;
                }
                oRes = scoreObjEx(oid);
                if (oRes.score > 0) {
                    recordBare(oid, DATA.objs[oid][2], oRes.score * 64 + oRes.exact * 2);
                }
            }
            for (j = 0; j < DATA.objs.length; j++) {
                sid = DATA.objs[j][2];
                if (!sidChainReaches(sid, curRoom, 0, true, LOC_HIDDEN)) {
                    continue;
                }
                if (!runGuardSync(DATA.objs[j][4])) {
                    continue;
                }
                oRes = scoreObjEx(j);
                if (oRes.score > 0) {
                    recordBare(j, sid, oRes.score * 64 + oRes.exact * 2);
                }
            }
            for (j = 0; j < DATA.objs.length; j++) {
                sid = DATA.objs[j][2];
                if (!sidInInventory(sid, true)) {
                    continue;
                }
                if (!runGuardSync(DATA.objs[j][4])) {
                    continue;
                }
                oRes = scoreObjEx(j);
                if (oRes.score > 0) {
                    recordBare(j, sid, oRes.score * 64 + oRes.exact * 2);
                }
            }

            var validOids = [];
            var validSids = [];
            for (k = 0; k < bareOids.length; k++) {
                oid = bareOids[k];
                var okBare = false;
                if (DATA.hasIgnore) {
                    okBare = true;
                    resetUsed();
                    consumeObjWords(oid);
                    for (j = 0; j < inpTokens.length; j++) {
                        if (!inpUsed[j] && !isIgnoredTok(j)) {
                            okBare = false;
                            break;
                        }
                    }
                } else {
                    okBare = (inpTokens.length === 1);
                }
                if (okBare) {
                    validOids.push(oid);
                    validSids.push(bareSids[k]);
                }
            }
            if (validOids.length > 1) {
                ambigObjs = validSids.slice();
                names = [];
                for (k = 0; k < ambigObjs.length; k++) {
                    names.push(objDispStr(ambigObjs[k]));
                }
                setTempStr(DATA.tempSlotObjs, names.join(', '));
                setTempStr(DATA.tempSlotCmd, '');
                runDiagMsg('_message_ambiguous', curRoom, 0);
                return;
            }
            if (validOids.length === 1) {
                var chosenObj = validOids[0];
                focusObj = chosenObj;
                pushSeq([
                    cbItem('_before_known_command'),
                    {
                        cont: function () {
                            ctxRoom = DATA.objs[chosenObj][12];
                            ctxObj = DATA.objs[chosenObj][0];
                        }
                    },
                    DATA.objs[chosenObj][3] >= 0 ? fnFrame(DATA.objs[chosenObj][3], false) : null,
                    { cont: function () { flowSig = 0; } },
                    cbItem('_after_known_command')
                ]);
                return;
            }

            for (j = 0; j < inpTokens.length; j++) {
                if (inpWordId[j] !== 0 && DATA.wordCanon[inpWordId[j]] === DATA.roomCanonId) {
                    var okRoom = true;
                    if (DATA.hasIgnore) {
                        for (var rj = 0; rj < inpTokens.length; rj++) {
                            if (rj !== j && !isIgnoredTok(rj)) {
                                okRoom = false;
                                break;
                            }
                        }
                    }
                    if (okRoom) {
                        var curRmFn = msgFn('_message_current_room');
                        pushSeq([
                            cbItem('_before_known_command'),
                            { cont: function () { ctxRoom = curRoom; ctxObj = 0; } },
                            curRmFn >= 0 ? fnFrame(curRmFn, false) : null,
                            { cont: function () { flowSig = 0; } },
                            cbItem('_after_known_command')
                        ]);
                        return;
                    }
                }
            }

            if (tryFocusMatch()) {
                return;
            }

            /* Step 5: Near-miss diagnostics */
            if (bareOids.length > 0 && msgFn('_message_cant_do_that') >= 0) {
                var bobj = bareOids[0];
                var bsid = bareSids[0];
                resetUsed();
                consumeObjWords(bobj);
                var remCmd = [];
                for (j = 0; j < inpTokens.length; j++) {
                    if (!inpUsed[j] && !(DATA.hasIgnore && isIgnoredTok(j))) {
                        remCmd.push(inpTokens[j]);
                    }
                }
                if (remCmd.length > 0) {
                    setTempStr(DATA.tempSlotCmd, remCmd.join(' '));
                    setTempStr(DATA.tempSlotObj, objDispStr(bsid));
                    runDiagMsg('_message_cant_do_that', DATA.objs[bobj][12] || curRoom, DATA.objs[bobj][0]);
                    return;
                }
            }

            for (j = 0; j < inpTokens.length; j++) {
                if (inpWordId[j] !== 0 && DATA.wordIsObjCmd && DATA.wordIsObjCmd[inpWordId[j]]) {
                    var otherToks = [];
                    for (var oj = 0; oj < inpTokens.length; oj++) {
                        if (oj !== j && !(DATA.hasIgnore && isIgnoredTok(oj))) {
                            otherToks.push(inpTokens[oj]);
                        }
                    }
                    if (otherToks.length > 0 && msgFn('_message_object_not_found') >= 0) {
                        setTempStr(DATA.tempSlotCmd, inpTokens[j]);
                        setTempStr(DATA.tempSlotObj, otherToks.join(' '));
                        runDiagMsg('_message_object_not_found', curRoom, 0);
                        return;
                    }
                    if (otherToks.length === 0 && msgFn('_message_missing_object') >= 0) {
                        setTempStr(DATA.tempSlotCmd, inpTokens[j]);
                        setTempStr(DATA.tempSlotObj, '');
                        runDiagMsg('_message_missing_object', curRoom, 0);
                        return;
                    }
                    break;
                }
            }

            runDiagMsg('_message_unknown_command', curRoom, 0);
        }

        function beginTurn() {
            if (quit) {
                flushOut();
                return;
            }
            resetReq = false;
            var items = [cbItem('_before_input')];
            if (hasStatusFn) {
                items.push({
                    cont: function () {
                        if (!quit) {
                            inStatus = true;
                            statusBuf = '';
                        }
                    }
                });
                items.push(cbItem('_status'));
                items.push({
                    cont: function () {
                        if (inStatus) {
                            inStatus = false;
                            if (onStatus) {
                                onStatus(statusBuf.replace(/[\r\n]+$/, ''));
                            }
                        }
                    }
                });
            }
            items.push({
                cont: function () {
                    if (!quit) {
                        printPrompt();
                        waitState = { kind: 'cmd' };
                    }
                }
            });
            pushSeq(items);
        }

        function findDispatchForObj(roomId, objNameId, nameId) {
            var i, d;
            if (roomId !== 0) {
                for (i = 1; i < DATA.wordDispatches.length; i++) {
                    d = DATA.wordDispatches[i];
                    if (d[1] === 2 && d[2] === roomId && d[3] === objNameId && d[4] === nameId) {
                        return i;
                    }
                }
            }
            for (i = 1; i < DATA.wordDispatches.length; i++) {
                d = DATA.wordDispatches[i];
                if (d[1] === 2 && d[2] !== 0 && d[3] === objNameId && d[4] === nameId) {
                    return i;
                }
            }
            for (i = 1; i < DATA.wordDispatches.length; i++) {
                d = DATA.wordDispatches[i];
                if (d[1] === 2 && d[2] === 0 && d[3] === objNameId && d[4] === nameId) {
                    return i;
                }
            }
            return 0;
        }

        function findDispatchForRoom(roomId, nameId) {
            var i, d;
            for (i = 1; i < DATA.wordDispatches.length; i++) {
                d = DATA.wordDispatches[i];
                if (d[1] === 1 && d[2] === roomId && d[4] === nameId) {
                    return i;
                }
            }
            return 0;
        }

        function findDispatchGlobal(nameId) {
            var i, d;
            for (i = 1; i < DATA.wordDispatches.length; i++) {
                d = DATA.wordDispatches[i];
                if (d[1] === 0 && d[4] === nameId) {
                    return i;
                }
            }
            return 0;
        }

        function findBubbleDispatch(nameId) {
            var did = 0;
            if (ctxObj !== 0) {
                did = findDispatchForObj(ctxRoom, ctxObj, nameId);
                if (did > 0) { return did; }
            }
            if (ctxRoom !== 0) {
                did = findDispatchForRoom(ctxRoom, nameId);
                if (did > 0) { return did; }
            }
            return findDispatchGlobal(nameId);
        }

        function checkParamType(v, ptype) {
            switch (ptype) {
                case 0:
                    return true;
                case 1:
                case 3:
                    if (v.ty === TY_NUM) { return true; }
                    emitRaw('ERROR: Expected Number.\n');
                    return false;
                case 2:
                    if (v.ty === TY_NUM && Math.floor(v.num) === v.num) { return true; }
                    emitRaw('ERROR: Expected Integer.\n');
                    return false;
                case 4:
                    if (v.ty === TY_STR) { return true; }
                    emitRaw('ERROR: Expected String.\n');
                    return false;
                case 5:
                    if (v.ty === TY_BOOL) { return true; }
                    emitRaw('ERROR: Expected Boolean.\n');
                    return false;
                case 6:
                    if (v.ty === TY_ROOM) { return true; }
                    emitRaw('ERROR: Expected Room.\n');
                    return false;
                case 7:
                    if (v.ty === TY_OBJ) { return true; }
                    emitRaw('ERROR: Expected Object.\n');
                    return false;
                case 8:
                    if (v.ty === TY_WORDREF) { return true; }
                    emitRaw('ERROR: Expected WordRef.\n');
                    return false;
                default:
                    return false;
            }
        }

        function pushDispatchCall(did) {
            if (did < 1 || did >= DATA.wordDispatches.length) {
                emitRaw('ERROR: Invalid word reference.\n');
                return;
            }
            var d = DATA.wordDispatches[did];
            var pstart = d[6] || 0;
            var pcount = d[7] || 0;
            var isVariadic = !!d[8];
            var savedTemps = [];
            var i, j, remEnd, wp, slot, ptype, val;
            if (stack.length < pcount) {
                emitRaw('ERROR: Stack is empty.\n');
                return;
            }
            if (isVariadic) {
                remEnd = stack.length - pcount;
                for (i = 0; i < remEnd; i++) {
                    stack[i] = resolveVal(stack[i]);
                }
            }
            if (pcount > 0) {
                for (i = 0; i < pcount; i++) {
                    wp = DATA.wordParams[pstart + i];
                    slot = wp[0];
                    ptype = wp[1];
                    val = popResolved();
                    if (!checkParamType(val, ptype)) {
                        for (j = i - 1; j >= 0; j--) {
                            tempVars[savedTemps[j].slot] = savedTemps[j].val;
                        }
                        return;
                    }
                    savedTemps.push({ slot: slot, val: tempVars[slot] });
                    tempVars[slot] = val;
                }
            }
            var savedStack = isVariadic ? [] : stack;
            var savedRoom = ctxRoom;
            var savedObj = ctxObj;
            var doSwitch = !!d[5];
            if (!isVariadic) {
                stack = [];
            }
            callStack.push({
                cont: function () {
                    var k;
                    if (resetReq) {
                        return;
                    }
                    for (k = savedTemps.length - 1; k >= 0; k--) {
                        tempVars[savedTemps[k].slot] = savedTemps[k].val;
                    }
                    for (k = 0; k < stack.length; k++) {
                        savedStack.push(stack[k]);
                    }
                    stack = savedStack;
                    if (doSwitch) {
                        ctxRoom = savedRoom;
                        ctxObj = savedObj;
                    }
                }
            });
            if (doSwitch) {
                if (d[2] !== 0) {
                    ctxRoom = d[2];
                }
                ctxObj = d[3];
            }
            callStack.push(fnFrame(d[0], true));
        }

        function step() {
            while (callStack.length > 0 && !quit && !waitState) {
                var frame = callStack[callStack.length - 1];
                if (frame.cont) {
                    callStack.pop();
                    frame.cont();
                    continue;
                }
                var code = DATA.funcs[frame.fn] || [];
                if (frame.pc >= code.length) {
                    callStack.pop();
                    if (frame.isCustom) {
                        flowSig = 0;
                    }
                    continue;
                }
                var ins = code[frame.pc++];
                var op = ins[0];
                switch (op) {
                    case OP_LINE_START:
                        inLine = true;
                        lineBuf = '';
                        break;
                    case OP_TEXT:
                        emitRaw(ins[1]);
                        break;
                    case OP_NEWLINE:
                        for (var nl = 0; nl < ins[1]; nl++) {
                            emitRaw('\n');
                        }
                        break;
                    case OP_PRINT_POP:
                        emitRaw(valToDisplay(popResolved()));
                        break;
                    case OP_LINE_END:
                        inLine = false;
                        if (stripProtocol && lineBuf.indexOf('<#') !== -1) {
                            var noTags = lineBuf.replace(/<#.*?#>/g, '');
                            if (trimStr(noTags).length > 0) {
                                var outStr = ins[1] ? noTags.replace(/^\s+/, '') : (trimStr(noTags) + '\n');
                                emitRaw(outStr);
                            }
                        } else {
                            emitRaw(lineBuf);
                            if (!ins[1]) {
                                emitRaw('\n');
                            }
                        }
                        lineBuf = '';
                        break;
                    case OP_CLEAR_STACK:
                        stack = [];
                        break;
                    case OP_BLOCK_OPEN:
                        blockOpen();
                        break;
                    case OP_BLOCK_CLOSE:
                        blockClose();
                        break;
                    case OP_BLOCK_UNWIND:
                        blockUnwind(ins[1] | 0);
                        break;
                    case OP_PUSH_LIT:
                        pushVal(makeVal(ins[1], ins[2], ins[3], ins[4]));
                        break;
                    case OP_PUSH_REF:
                        pushVal(makeVal(ins[1], 0, ins[2], ''));
                        break;
                    case OP_RESOLVE_TOP:
                        pushVal(popResolved());
                        break;
                    case OP_WORD:
                        execWordAsync(ins[1]);
                        break;
                    case OP_JMP:
                        frame.pc = ins[1];
                        break;
                    case OP_JZ:
                        if (!popBool()) {
                            frame.pc = ins[1];
                        }
                        break;
                    case OP_CALL:
                        callStack.push(fnFrame(ins[1], ins[2]));
                        break;
                    case OP_CALL_DISPATCH:
                        pushDispatchCall(ins[1]);
                        break;
                    case OP_CALL_BUBBLE: {
                        var bdid = findBubbleDispatch(ins[1]);
                        if (bdid > 0) {
                            pushDispatchCall(bdid);
                        } else {
                            emitRaw('ERROR: Word not found.\n');
                        }
                        break;
                    }
                    case OP_PUSH_BUBBLE_REF: {
                        var rdid = findBubbleDispatch(ins[1]);
                        pushVal(makeVal(TY_WORDREF, 0, rdid > 0 ? rdid : -ins[1], ''));
                        break;
                    }
                    case OP_ITER_ENTER:
                        if (stack.length === 0) {
                            frame.pc = ins[2];
                        } else {
                            var vals = [];
                            while (stack.length > 0) {
                                vals.push(popRaw());
                            }
                            loopStack.push({ varId: ins[1], vals: vals, idx: 0 });
                        }
                        break;
                    case OP_ITER_NEXT:
                        var topLoop = loopStack[loopStack.length - 1];
                        topLoop.idx++;
                        if (topLoop.idx < topLoop.vals.length) {
                            frame.pc = ins[1];
                        } else {
                            loopStack.pop();
                        }
                        break;
                    case OP_ITER_POP:
                        if (loopStack.length > 0) {
                            loopStack.pop();
                        }
                        break;
                    case OP_CHOICE:
                        startChoice(ins[1]);
                        break;
                    case OP_FLOW:
                        flowSig = ins[1];
                        unwindLoops(frame.entryLoopDepth);
                        callStack.pop();
                        if (frame.isCustom) {
                            flowSig = 0;
                        }
                        break;
                    case OP_FLOW_CHECK:
                        if (flowSig !== 0) {
                            if (flowSig === 1 && ins[1] >= 0) {
                                flowSig = 0;
                                if (ins[3] && loopStack.length > 0) {
                                    loopStack.pop();
                                }
                                frame.pc = ins[1];
                            } else if (flowSig === 2 && ins[2] >= 0) {
                                flowSig = 0;
                                frame.pc = ins[2];
                            } else {
                                unwindLoops(frame.entryLoopDepth);
                                callStack.pop();
                                if (frame.isCustom) {
                                    flowSig = 0;
                                }
                            }
                        }
                        break;
                    case OP_ERR:
                        emitRaw(ins[1] + '\n');
                        break;
                }
            }
            flushOut();
        }

        function start() {
            if (started) {
                return;
            }
            started = true;
            initState();
            callStack = [];
            waitState = null;

            var seq = [];
            if (curRoom >= 1 && curRoom < DATA.rooms.length) {
                var rm = DATA.rooms[curRoom];
                seq.push({ cont: function () { ctxRoom = curRoom; ctxObj = 0; } });
                if (rm.enterFn >= 0) {
                    seq.push(fnFrame(rm.enterFn, false));
                    seq.push({ cont: function () { flowSig = 0; } });
                }
                var startLookItems = lookItemsForRoom(curRoom);
                for (var sli = 0; sli < startLookItems.length; sli++) {
                    seq.push(startLookItems[sli]);
                }
            }
            seq.push({ cont: function () { ctxRoom = 0; ctxObj = 0; } });
            seq.push(cbItem('_load'));
            seq.push({
                cont: function () {
                    flowSig = 0;
                    ctxRoom = curRoom;
                    beginTurn();
                }
            });
            pushSeq(seq);
            step();
        }

        function sendInput(line) {
            if (quit || !waitState) {
                return;
            }
            var raw = (line === null || typeof line === 'undefined') ? '' : String(line);
            raw = raw.replace(/\r?\n$/, '');
            var ws = waitState;

            if (ws.kind === 'cmd') {
                waitState = null;
                lastInput = trimStr(raw);
                tokenizeLine(raw);
                pushSeq([
                    cbItem('_after_input'),
                    cbItem('_before_output'),
                    {
                        cont: function () {
                            ctxRoom = curRoom;
                            ctxObj = 0;
                            seedRoomTempVars(curRoom);
                            dispatchInput();
                        }
                    },
                    cbItem('_after_output'),
                    {
                        cont: function () {
                            for (var t = 0; t < tempVars.length; t++) {
                                tempVars[t] = makeVal(TY_UNSET, 0, 0, '');
                            }
                            stack = [];
                            blockStack = [];
                            if (!quit) {
                                beginTurn();
                            }
                        }
                    }
                ]);
                step();
                return;
            }

            if (ws.kind === 'input' || ws.kind === 'input_password') {
                waitState = null;
                pushVal(makeVal(TY_STR, 0, 0, trimStr(raw)));
                step();
                return;
            }

            if (ws.kind === 'input_word') {
                var tw = trimStr(raw);
                var words = tw ? tw.split(/\s+/) : [];
                if (words.length === 1) {
                    waitState = null;
                    pushVal(makeVal(TY_STR, 0, 0, tw));
                    step();
                } else {
                    printPrompt();
                }
                return;
            }

            if (ws.kind === 'input_number' || ws.kind === 'input_float') {
                var tn = trimStr(raw);
                var res = ws.isFloat ? parseDoubleStrict(tn) : parseIntStrict(tn);
                if (res.ok && res.val >= ws.minv && res.val <= ws.maxv) {
                    waitState = null;
                    pushNum(res.val);
                    step();
                } else {
                    printPrompt();
                }
                return;
            }

            if (ws.kind === 'choice') {
                var lowered = trimStr(raw).toLowerCase();
                for (var c = 0; c < ws.vis.length; c++) {
                    var opt = ws.vis[c];
                    if (lowered === opt.key || (opt.valueLow.length > 0 && lowered === opt.valueLow) || lowered === opt.full || (opt.desc.length > 0 && lowered === opt.desc)) {
                        waitState = null;
                        if (onClearChoices) {
                            onClearChoices();
                        }
                        if (opt.bodyFn >= 0) {
                            callStack.push(fnFrame(opt.bodyFn, false));
                        }
                        step();
                        return;
                    }
                }
                ws.show();
            }
        }

        return {
            start: start,
            sendInput: sendInput,
            isRunning: function () { return !quit; },
            isWaiting: function () { return waitState ? waitState.kind : null; },
            exportState: exportState,
            importState: importState
        };
    }

    return {
        meta: {
            id: DATA.id,
            language: DATA.language,
            rooms: DATA.rooms.length - 1,
            objects: DATA.objs.length
        },
        create: createGame
    };
}));
`
