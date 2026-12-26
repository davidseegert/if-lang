package phpgen

import (
	"encoding/json"
	"strings"

	"github.com/davidseegert/if-lang/pkg/bytecode"
)

type phpPhraseAlias struct {
	Pattern   []int `json:"pat"`
	Canonical []int `json:"canon"`
}

type phpSplitAlias struct {
	First     int   `json:"first"`
	Last      int   `json:"last"`
	Canonical []int `json:"canon"`
}

type phpLitPayload struct {
	S  int     `json:"s"`
	Ty int     `json:"t"`
	N  float64 `json:"n,omitempty"`
	I  int     `json:"i,omitempty"`
	V  string  `json:"v,omitempty"`
}

type phpRoomPayload struct {
	Name      string          `json:"name"`
	NameRef   string          `json:"nameRef"`
	Label     string          `json:"label"`
	EnterFn   int             `json:"enterFn"`
	ExitFn    int             `json:"exitFn"`
	DescFn    int             `json:"descFn"`
	SeedTemps []phpLitPayload `json:"seedTemps,omitempty"`
	ObjStart  int             `json:"objStart"`
	ObjCount  int             `json:"objCount"`
	CmdStart  int             `json:"cmdStart"`
	CmdCount  int             `json:"cmdCount"`
}

type phpChoiceOpt struct {
	Header  string `json:"header"`
	Key     string `json:"key"`
	Value   string `json:"value,omitempty"`
	AutoNum bool   `json:"autoNum,omitempty"`
	Full    string `json:"full"`
	Desc    string `json:"desc"`
	CondFn  int    `json:"condFn"`
	BodyFn  int    `json:"bodyFn"`
}

type phpChoice struct {
	Prompt  string         `json:"prompt"`
	Options []phpChoiceOpt `json:"options"`
}

type phpDataPayload struct {
	ID                     string           `json:"id"`
	Language               string           `json:"language"`
	StartRoomID            int              `json:"startRoomId"`
	PlayerStateID          int              `json:"playerStateId"`
	RoomCanonID            int              `json:"roomCanonId"`
	ImplicitParentID       int              `json:"implicitParentId"`
	HasEmptyCfg            bool             `json:"hasEmptyCfg"`
	HasIgnore              bool             `json:"hasIgnore"`
	DescribeRoomObjects    bool             `json:"describeRoomObjects"`
	DescribeDroppedObjects bool             `json:"describeDroppedObjects"`
	DescribeRoomPlayers    bool             `json:"describeRoomPlayers"`
	SharedDropOnLogout     bool             `json:"sharedDropOnLogout"`
	StatusEnabled          bool             `json:"statusEnabled"`
	Prompt                 string           `json:"prompt"`
	MsgFns                 map[string]int   `json:"msgFns"`
	TempSlotCmd            int              `json:"tempSlotCmd"`
	TempSlotObj            int              `json:"tempSlotObj"`
	TempSlotObjs           int              `json:"tempSlotObjs"`
	VarNames               []string         `json:"varNames"`
	ObjNames               []string         `json:"objNames"`
	PersistCount           int              `json:"persistCount"`
	PersistRoom            []int            `json:"persistRoom"`
	PersistObj             []int            `json:"persistObj"`
	PersistName            []int            `json:"persistName"`
	PersistShared          []int            `json:"persistShared"`
	PersistInit            []phpLitPayload  `json:"persistInit"`
	ObjVarRefs             [][]int          `json:"objVarRefs"`
	TempCount              int              `json:"tempCount"`
	VarNameCount           int              `json:"varNameCount"`
	Words                  []string         `json:"words"`
	WordCanon              []int            `json:"wordCanon"`
	WordIgnore             []int            `json:"wordIgnore"`
	WordIsObjCmd           []int            `json:"wordIsObjCmd"`
	PhraseAliases          []phpPhraseAlias `json:"phraseAliases"`
	SplitAliases           []phpSplitAlias  `json:"splitAliases"`
	WordIDList             []int            `json:"wordIdList"`
	ObjStateRoom           []int            `json:"objStateRoom"`
	ObjStateName           []int            `json:"objStateName"`
	ObjStateDisp           []string         `json:"objStateDisp"`
	ObjStateLabel          []string         `json:"objStateLabel"`
	ObjStateInit           []int            `json:"objStateInit"`
	ObjStateShared         []int            `json:"objStateShared"`
	ObjStateSort           []int            `json:"objStateSort"`
	VarOpenID              int              `json:"varOpenId"`
	VarSysOpenID           int              `json:"varSysOpenId"`
	RoomObjList            []int            `json:"roomObjList"`
	Patterns               [][]int          `json:"patterns"`
	Cmds                   [][]int          `json:"cmds"`
	GlobalCmdStart         int              `json:"globalCmdStart"`
	GlobalCmdCount         int              `json:"globalCmdCount"`
	Objs                   [][]int          `json:"objs"`
	Rooms                  []phpRoomPayload `json:"rooms"`
	Choices                []phpChoice      `json:"choices"`
	Callbacks              map[string]int   `json:"callbacks"`
	WordParams             [][]int          `json:"wordParams"`
	WordDispatches         [][]int          `json:"wordDispatches"`
	Funcs                  [][][]any        `json:"funcs"`
}

func phpSingleQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return "'" + s + "'"
}

func renderPHP(prog *bytecode.Program, opts CompileOptions, tags bool) string {
	pRoom := make([]int, len(prog.PersistSpecs))
	pObj := make([]int, len(prog.PersistSpecs))
	pName := make([]int, len(prog.PersistSpecs))
	pShared := make([]int, len(prog.PersistSpecs))
	for i, sp := range prog.PersistSpecs {
		pRoom[i] = sp.RoomID
		pObj[i] = sp.ObjNameID
		pName[i] = sp.VarNameID
		if sp.Shared {
			pShared[i] = 1
		}
	}

	var pInit []phpLitPayload
	for i, lv := range prog.PersistInit {
		if lv.Ty != bytecode.TyUnset {
			pInit = append(pInit, phpLitPayload{S: i, Ty: lv.Ty, N: lv.Num, I: lv.ID, V: lv.Str})
		}
	}

	osRoom := make([]int, len(prog.ObjStates))
	osName := make([]int, len(prog.ObjStates))
	osDisp := make([]string, len(prog.ObjStates))
	osLabel := make([]string, len(prog.ObjStates))
	osInit := make([]int, len(prog.ObjStates))
	osShared := make([]int, len(prog.ObjStates))
	for i, os := range prog.ObjStates {
		osRoom[i] = os.RoomID
		osName[i] = os.ObjNameID
		osDisp[i] = os.Display
		osLabel[i] = os.Label
		osInit[i] = os.InitLoc
		if os.Shared {
			osShared[i] = 1
		}
	}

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

	rooms := make([]phpRoomPayload, len(prog.Rooms)+1)
	rooms[0] = phpRoomPayload{EnterFn: -1, ExitFn: -1, DescFn: -1}
	for i, rm := range prog.Rooms {
		var seeds []phpLitPayload
		for _, st := range rm.SeedTemps {
			seeds = append(seeds, phpLitPayload{S: st.Slot, Ty: st.Val.Ty, N: st.Val.Num, I: st.Val.ID, V: st.Val.Str})
		}
		rooms[i+1] = phpRoomPayload{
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

	choices := make([]phpChoice, len(prog.Choices))
	for i, ch := range prog.Choices {
		cOpts := make([]phpChoiceOpt, len(ch.Options))
		for j, o := range ch.Options {
			cOpts[j] = phpChoiceOpt{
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
		choices[i] = phpChoice{Prompt: ch.Prompt, Options: cOpts}
	}

	phraseAliases := make([]phpPhraseAlias, len(prog.PhraseAliases))
	for i, pa := range prog.PhraseAliases {
		phraseAliases[i] = phpPhraseAlias{Pattern: pa.Pattern, Canonical: pa.Canonical}
	}
	splitAliases := make([]phpSplitAlias, len(prog.SplitAliases))
	for i, sa := range prog.SplitAliases {
		splitAliases[i] = phpSplitAlias{First: sa.First, Last: sa.Last, Canonical: sa.Canonical}
	}

	wordParams := make([][]int, len(prog.WordParams))
	for i, p := range prog.WordParams {
		wordParams[i] = []int{p.TempSlot, p.Type}
	}
	wordDispatches := make([][]int, len(prog.WordDispatches))
	for i, d := range prog.WordDispatches {
		sw, vr := 0, 0
		if d.SwitchCtx {
			sw = 1
		}
		if d.Variadic {
			vr = 1
		}
		wordDispatches[i] = []int{d.FnIdx, d.ScopeKind, d.RoomID, d.ObjNameID, d.NameID, sw, d.ParamStart, d.ParamCount, vr}
	}

	funcs := make([][][]any, len(prog.Funcs))
	for i, fn := range prog.Funcs {
		out := make([][]any, len(fn))
		for j, in := range fn {
			out[j] = in.ToJSArray()
		}
		funcs[i] = out
	}

	payload := phpDataPayload{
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
		DescribeRoomPlayers:    prog.DescribeRoomPlayers,
		SharedDropOnLogout:     prog.SharedDropOnLogout,
		StatusEnabled:          prog.StatusEnabled,
		Prompt:                 prog.Prompt,
		MsgFns:                 prog.MsgFns,
		TempSlotCmd:            prog.TempSlotCmd,
		TempSlotObj:            prog.TempSlotObj,
		TempSlotObjs:           prog.TempSlotObjs,
		VarNames:               prog.VarNames,
		ObjNames:               prog.ObjNames,
		PersistCount:           len(prog.PersistSpecs),
		PersistRoom:            pRoom,
		PersistObj:             pObj,
		PersistName:            pName,
		PersistShared:          pShared,
		PersistInit:            pInit,
		ObjVarRefs:             objVarRefs,
		TempCount:              len(prog.TempList),
		VarNameCount:           len(prog.VarNames),
		Words:                  prog.Words,
		WordCanon:              prog.WordCanon,
		WordIgnore:             prog.WordIgnore,
		WordIsObjCmd:           prog.WordIsObjCmd,
		PhraseAliases:          phraseAliases,
		SplitAliases:           splitAliases,
		WordIDList:             prog.WordIDList,
		ObjStateRoom:           osRoom,
		ObjStateName:           osName,
		ObjStateDisp:           osDisp,
		ObjStateLabel:          osLabel,
		ObjStateInit:           osInit,
		ObjStateShared:         osShared,
		ObjStateSort:           prog.ObjStateSort,
		VarOpenID:              prog.VarOpenID,
		VarSysOpenID:           prog.VarSysOpenID,
		RoomObjList:            prog.RoomObjList,
		Patterns:               pats,
		Cmds:                   cmds,
		GlobalCmdStart:         prog.GlobalCmdStart,
		GlobalCmdCount:         prog.GlobalCmdCount,
		Objs:                   objs,
		Rooms:                  rooms,
		Choices:                choices,
		Callbacks:              prog.Callbacks,
		WordParams:             wordParams,
		WordDispatches:         wordDispatches,
		Funcs:                  funcs,
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		jsonBytes = []byte("{}")
	}

	mudStr := "false"
	if opts.MudMode {
		mudStr = "true"
	}
	stripStr := "false"
	if !tags {
		stripStr = "true"
	}

	r := strings.NewReplacer(
		"__IF_MUD_MODE__", mudStr,
		"__IF_SAVE_DIR__", phpSingleQuote(opts.SaveDir),
		"__IF_STRIP_PROTOCOL__", stripStr,
		"__IF_DATA_JSON_PHP__", phpSingleQuote(string(jsonBytes)),
	)
	return r.Replace(phpRuntimeTemplate)
}

const phpRuntimeTemplate = `<?php
/* Generated by if-php (if-lang PHP bytecode VM) */
declare(strict_types=1);

const IF_MUD_MODE = __IF_MUD_MODE__;
const IF_DEFAULT_SAVE_DIR = __IF_SAVE_DIR__;
const IF_STRIP_PROTOCOL = __IF_STRIP_PROTOCOL__;
const IF_INV_HOLDER_PREFIX = '@_player:';
const IF_IDLE_TIMEOUT_SEC = 300;
const IF_PBKDF2_ITERS = 100000;
const IF_THROTTLE_MAX = 5;
const IF_THROTTLE_LOCK_SEC = 60;

const TY_UNSET = 0;
const TY_NUM = 1;
const TY_BOOL = 2;
const TY_STR = 3;
const TY_ROOM = 4;
const TY_OBJ = 5;
const TY_VARREF = 6;
const TY_TEMP_VARREF = 7;
const TY_DYN_VARREF = 8;
const TY_SYSVAR = 9;
const TY_ERROR = 10;
const TY_OBJ_VARREF = 11;
const TY_WORDREF = 12;

const SYS_MUD = 0;
const SYS_ROOM = 1;
const SYS_AMOUNT = 2;
const SYS_LOCATION = 3;
const SYS_INPUT = 4;
const SYS_OBJECT = 5;
const SYS_FOCUS = 6;
const SYS_NAME = 7;
const SYS_ROOM_NAME = 8;
const SYS_OBJECT_NAME = 9;
const SYS_GO = 10;
const SYS_JS = 11;
const SYS_C = 12;
const SYS_Z = 13;
const SYS_GLULX = 14;
const SYS_PLAYER = 15;
const SYS_PLAYER_NAME = 16;
const SYS_PHP = 17;
const SYS_MUD_USER = 18;
const SYS_DYN_STATE = 0xFFFF;
const LOC_HIDDEN = -2;

const OP_LINE_START = 0;
const OP_TEXT = 1;
const OP_NEWLINE = 2;
const OP_PRINT_POP = 3;
const OP_LINE_END = 4;
const OP_CLEAR_STACK = 5;
const OP_PUSH_LIT = 6;
const OP_PUSH_REF = 7;
const OP_RESOLVE_TOP = 8;
const OP_WORD = 9;
const OP_JMP = 10;
const OP_JZ = 11;
const OP_CALL = 12;
const OP_ITER_ENTER = 13;
const OP_ITER_NEXT = 14;
const OP_ITER_POP = 15;
const OP_CHOICE = 16;
const OP_FLOW = 17;
const OP_FLOW_CHECK = 18;
const OP_ERR = 19;
const OP_GUARD_NOT = 20;
const OP_GUARD_REQ = 21;
const OP_CALL_DISPATCH = 22;
const OP_CALL_BUBBLE = 23;
const OP_PUSH_BUBBLE_REF = 24;
const OP_BLOCK_OPEN = 25;
const OP_BLOCK_CLOSE = 26;
const OP_BLOCK_UNWIND = 27;

function if_lower(string $s): string {
    return function_exists('mb_strtolower') ? mb_strtolower($s, 'UTF-8') : strtolower($s);
}

function if_upper(string $s): string {
    return function_exists('mb_strtoupper') ? mb_strtoupper($s, 'UTF-8') : strtoupper($s);
}

function if_strlen(string $s): int {
    return function_exists('mb_strlen') ? mb_strlen($s, 'UTF-8') : strlen($s);
}

function if_ensure_dir(string $dir): void {
    if (!is_dir($dir)) {
        @mkdir($dir, 0755, true);
    }
}

function if_protect_save_root(string $root): void {
    if_ensure_dir($root);
    $ht = $root . '/.htaccess';
    if (!file_exists($ht)) {
        @file_put_contents($ht, "Require all denied\nDeny from all\n", LOCK_EX);
    }
}

function if_atomic_write(string $path, string $content): bool {
    if_ensure_dir(dirname($path));
    $tmp = $path . '.tmp.' . getmypid() . '.' . bin2hex(random_bytes(4));
    if (@file_put_contents($tmp, $content) === false) {
        return false;
    }
    if (!@rename($tmp, $path)) {
        @unlink($tmp);
        return @file_put_contents($path, $content) !== false;
    }
    return true;
}

function if_read_kv(string $path): array {
    if (!is_file($path)) {
        return [];
    }
    $raw = @file_get_contents($path);
    if ($raw === false) {
        return [];
    }
    $out = [];
    foreach (preg_split("/\r\n|\n|\r/", $raw) as $line) {
        $t = trim($line);
        if ($t === '' || $t[0] === "'") {
            continue;
        }
        if (str_starts_with($t, '$* ')) {
            $rest = trim(substr($t, 3));
            $sp = strpos($rest, ' ');
            if ($sp !== false) {
                $k = '$* ' . substr($rest, 0, $sp);
                $v = ltrim(substr($rest, $sp + 1));
                $out[$k] = $v;
            }
            continue;
        }
        $sp = strpos($t, ' ');
        if ($sp !== false) {
            $k = substr($t, 0, $sp);
            $v = ltrim(substr($t, $sp + 1));
            $out[$k] = $v;
        }
    }
    return $out;
}

function if_write_kv(string $path, array $map): bool {
    if (count($map) === 0) {
        if (is_file($path)) {
            @unlink($path);
        }
        return true;
    }
    ksort($map);
    $lines = [];
    foreach ($map as $k => $v) {
        $lines[] = $k . ' ' . $v;
    }
    return if_atomic_write($path, implode("\n", $lines) . "\n");
}

function if_quote_str(string $s): string {
    $escaped = str_replace(['\\', '"', "\n", "\r", "\t"], ['\\\\', '\"', '\n', '\r', '\t'], $s);
    return '"' . $escaped . '"';
}

function if_unquote_str(string $s): string {
    $len = strlen($s);
    if ($len >= 2 && $s[0] === '"' && $s[$len - 1] === '"') {
        $inner = substr($s, 1, $len - 2);
        $out = '';
        $n = strlen($inner);
        for ($i = 0; $i < $n; $i++) {
            $ch = $inner[$i];
            if ($ch === '\\' && $i + 1 < $n) {
                $nx = $inner[++$i];
                if ($nx === 'n') { $out .= "\n"; }
                elseif ($nx === 'r') { $out .= "\r"; }
                elseif ($nx === 't') { $out .= "\t"; }
                else { $out .= $nx; }
            } else {
                $out .= $ch;
            }
        }
        return $out;
    }
    return $s;
}

function if_format_num(float $num): string {
    if (abs($num) < 1e15 && floor($num) == $num) {
        if ($num == 0.0) {
            return '0';
        }
        return sprintf('%.0f', $num);
    }
    return rtrim(rtrim(sprintf('%.15g', $num), '0'), '.');
}

function if_parse_double_strict(string $s): array {
    $s = trim($s);
    if ($s === '' || !preg_match('/^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$/', $s)) {
        return [false, 0.0];
    }
    return [true, (float)$s];
}

function if_parse_int_strict(string $s): array {
    $s = trim($s);
    if ($s === '' || !preg_match('/^[+-]?\d+$/', $s)) {
        return [false, 0];
    }
    return [true, (int)$s];
}

function if_sanitize_slot(string $slot): string {
    $s = preg_replace('/[^a-zA-Z0-9_-]/', '_', $slot);
    return ($s === '' || $s === null) ? 'default' : substr($s, 0, 64);
}

function if_validate_username(string $u): bool {
    return (bool)preg_match('/^[a-zA-Z0-9_-]{2,24}$/', $u);
}

function if_canonical_user(string $u): string {
    return strtolower(trim($u));
}

function if_is_valid_sid(string $sid): bool {
    return (bool)preg_match('/^[a-f0-9]{16,64}$/', $sid);
}

function if_load_data(): array {
    static $cached = null;
    if ($cached === null) {
        $cached = json_decode(__IF_DATA_JSON_PHP__, true);
    }
    return $cached;
}

class IFVM {
    private $data;
    private $saveRoot;
    private $sid;
    private $mudMode;

    private $wordIdMap = [];
    private $roomNameToId = [];
    private $objDispToStateId = [];
    private $persistLookup = [];

    private $persistVars = [];
    private $tempVars = [];
    private $cmdVars = [];
    private $cmdVarSet = [];
    private $objAmount = [];
    private $objLoc = [];
    private $objHolder = [];
    private $ambigObjs = [];

    private $curRoom = 1;
    private $curPlayer = 0;
    private $ctxRoom = 0;
    private $ctxObj = 0;
    private $focusObj = -1;
    private $lastInput = '';
    private $quit = false;
    private $resetReq = false;
    private $flowSig = 0;

    private $stack = [];
    private $blockStack = [];
    private $loopStack = [];
    private $callStack = [];
    private $lookStack = [];
    private $waitState = null;

    private $inLine = false;
    private $lineBuf = '';
    private $inStatus = false;
    private $statusBuf = '';
    private $lastStatus = null;
    private $outBuf = '';
    private $outputSeq = 0;
    private $choicesOut = [];

    private $inpTokens = [];
    private $inpWordId = [];
    private $inpNumOk = [];
    private $inpNumVal = [];
    private $inpUsed = [];

    private $currentUser = '';
    private $currentDisplayName = '';
    private $dirtyWorldGlobal = false;
    private $dirtyWorldRooms = [];
    private $dirtyWorldObjs = [];
    private $presence = [];
    private $eventCursor = 0;

    public function __construct(array $data, string $saveRoot, string $sid, bool $mudMode) {
        $this->data = $data;
        $this->saveRoot = rtrim($saveRoot, '/');
        $this->sid = $sid;
        $this->mudMode = $mudMode;

        foreach ($data['words'] as $i => $w) {
            if ($i > 0) {
                $this->wordIdMap[$w] = $i;
            }
        }
        foreach ($data['rooms'] as $rid => $rm) {
            if ($rid > 0 && isset($rm['name'])) {
                $this->roomNameToId[strtolower($rm['name'])] = $rid;
            }
        }
        foreach ($data['objStateDisp'] as $sidIdx => $disp) {
            $roomId = $data['objStateRoom'][$sidIdx];
            $key = ($roomId > 0 ? ('#' . strtolower($data['rooms'][$roomId]['name'])) : '') . '@' . strtolower($disp);
            $this->objDispToStateId[$key] = $sidIdx;
            if (!isset($this->objDispToStateId['@' . strtolower($disp)]) || $roomId === 0) {
                $this->objDispToStateId['@' . strtolower($disp)] = $sidIdx;
            }
        }
        for ($i = 0; $i < $data['persistCount']; $i++) {
            $k = $data['persistRoom'][$i] . ':' . $data['persistObj'][$i] . ':' . $data['persistName'][$i];
            $this->persistLookup[$k] = $i;
        }
        $this->initState();
    }

    private function makeVal(int $ty, float $num = 0.0, int $id = 0, string $str = ''): array {
        return ['ty' => $ty, 'num' => $num, 'id' => $id, 'str' => $str];
    }

    public function initState(): void {
        $d = $this->data;
        $this->curRoom = $d['startRoomId'] > 0 ? $d['startRoomId'] : 1;
        $this->curPlayer = (int)($d['playerStateId'] ?? 0);
        $this->ctxRoom = 0;
        $this->ctxObj = 0;
        $this->focusObj = -1;
        $this->lastInput = '';
        $this->quit = false;
        $this->resetReq = false;
        $this->flowSig = 0;
        $this->stack = [];
        $this->blockStack = [];
        $this->loopStack = [];
        $this->lookStack = [];
        $this->ambigObjs = [];
        $this->inLine = false;
        $this->lineBuf = '';
        $this->inStatus = false;
        $this->statusBuf = '';

        $this->persistVars = array_fill(0, $d['persistCount'], $this->makeVal(TY_UNSET));
        if (!empty($d['persistInit'])) {
            foreach ($d['persistInit'] as $item) {
                $this->persistVars[$item['s']] = $this->makeVal(
                    (int)$item['t'],
                    (float)($item['n'] ?? 0),
                    (int)($item['i'] ?? 0),
                    (string)($item['v'] ?? '')
                );
            }
        }
        $this->tempVars = array_fill(0, $d['tempCount'], $this->makeVal(TY_UNSET));
        $this->cmdVars = array_fill(0, $d['varNameCount'], $this->makeVal(TY_UNSET));
        $this->cmdVarSet = array_fill(0, $d['varNameCount'], false);
        $cnt = count($d['objStateInit']);
        $this->objAmount = array_fill(0, $cnt, 0);
        $this->objLoc = $d['objStateInit'];
        $this->objHolder = array_fill(0, $cnt, '');
    }

    /* ---------- Value / .if Serialization ---------- */
    private function valToIfToken(array $v): string {
        switch ($v['ty']) {
            case TY_NUM: return if_format_num((float)$v['num']);
            case TY_BOOL: return $v['id'] ? 'true' : 'false';
            case TY_ROOM: return (string)$v['str'];
            case TY_OBJ: return (string)$v['str'];
            case TY_STR: return if_quote_str((string)$v['str']);
            default: return '""';
        }
    }

    private function ifTokenToVal(string $raw): array {
        $raw = trim($raw);
        if ($raw === '') {
            return $this->makeVal(TY_STR, 0.0, 0, '');
        }
        if ($raw === 'true') {
            return $this->makeVal(TY_BOOL, 0.0, 1, '');
        }
        if ($raw === 'false') {
            return $this->makeVal(TY_BOOL, 0.0, 0, '');
        }
        if ($raw[0] === '"') {
            return $this->makeVal(TY_STR, 0.0, 0, if_unquote_str($raw));
        }
        if ($raw[0] === '#') {
            $rn = strtolower(substr($raw, 1));
            if ($rn === '_hidden') {
                return $this->makeVal(TY_ROOM, 0.0, LOC_HIDDEN, '#_hidden');
            }
            if (isset($this->roomNameToId[$rn])) {
                $rid = $this->roomNameToId[$rn];
                return $this->makeVal(TY_ROOM, 0.0, $rid, $this->data['rooms'][$rid]['nameRef']);
            }
            return $this->makeVal(TY_STR, 0.0, 0, $raw);
        }
        if ($raw[0] === '@') {
            $on = strtolower(ltrim($raw, '@'));
            foreach ($this->data['objNames'] as $id => $nm) {
                if ($id > 0 && strtolower($nm) === $on) {
                    return $this->makeVal(TY_OBJ, 0.0, $id, '@' . $nm);
                }
            }
            return $this->makeVal(TY_STR, 0.0, 0, $raw);
        }
        [$ok, $num] = if_parse_double_strict($raw);
        if ($ok) {
            return $this->makeVal(TY_NUM, $num, 0, '');
        }
        return $this->makeVal(TY_STR, 0.0, 0, $raw);
    }

    private function playerParentCode(): int {
        return -3 - $this->curPlayer;
    }

    private function sidEnclosingRoom(int $sid): int {
        if ($sid < 0 || $sid >= count($this->objLoc)) { return 0; }
        $cur = $sid;
        for ($depth = 0; $depth < 32; $depth++) {
            $p = $this->effectiveParent($cur);
            if ($p === LOC_HIDDEN) { return 0; }
            if ($p >= 1 && $p < count($this->data['rooms'])) { return $p; }
            if ($p > -3) { return 0; }
            $cur = -3 - $p;
            if ($cur < 0 || $cur >= count($this->objLoc)) { return 0; }
        }
        return 0;
    }

    private function locToIfString(int $sid): string {
        $p = $this->objLoc[$sid];
        if ($p === $this->playerParentCode()) {
            if ($this->mudMode && !empty($this->data['objStateShared'][$sid]) && $this->objHolder[$sid] !== '') {
                return IF_INV_HOLDER_PREFIX . $this->objHolder[$sid];
            }
            return '@' . $this->data['objStateDisp'][$this->curPlayer];
        }
        if ($p === LOC_HIDDEN) {
            return '#_hidden';
        }
        if ($p > 0 && $p < count($this->data['rooms'])) {
            return $this->data['rooms'][$p]['nameRef'];
        }
        if ($p <= -3) {
            $psid = -3 - $p;
            if ($psid >= 0 && $psid < count($this->data['objStateDisp'])) {
                return '@' . $this->data['objStateDisp'][$psid];
            }
        }
        return '#_hidden';
    }

    private function applyIfLocation(int $sid, string $raw): void {
        $raw = trim(if_unquote_str($raw));
        $low = strtolower($raw);
        if (str_starts_with($low, IF_INV_HOLDER_PREFIX)) {
            $this->objLoc[$sid] = -3 - (int)($this->data['playerStateId'] ?? 0);
            $this->objHolder[$sid] = substr($low, strlen(IF_INV_HOLDER_PREFIX));
            return;
        }
        if ($low === '#_hidden') {
            $this->objLoc[$sid] = LOC_HIDDEN;
            $this->objHolder[$sid] = '';
            return;
        }
        if (str_starts_with($low, '#')) {
            $rn = substr($low, 1);
            if (isset($this->roomNameToId[$rn])) {
                $this->objLoc[$sid] = $this->roomNameToId[$rn];
                $this->objHolder[$sid] = '';
            }
            return;
        }
        if (str_starts_with($low, '@')) {
            if (isset($this->objDispToStateId[$low])) {
                $this->objLoc[$sid] = -3 - $this->objDispToStateId[$low];
                $this->objHolder[$sid] = '';
            }
        }
    }

    private function persistKeyForSlot(int $slot): string {
        $rid = $this->data['persistRoom'][$slot];
        $oid = $this->data['persistObj'][$slot];
        $vid = $this->data['persistName'][$slot];
        $vname = $this->data['varNames'][$vid] ?? '';
        $prefix = '';
        if ($rid > 0 && isset($this->data['rooms'][$rid]['name'])) {
            $prefix .= '#' . $this->data['rooms'][$rid]['name'];
        }
        if ($oid > 0 && isset($this->data['objNames'][$oid])) {
            $prefix .= '@' . $this->data['objNames'][$oid];
        }
        return $prefix . '$' . $vname;
    }

    private function objKeyPrefix(int $sid): string {
        $rid = $this->data['objStateRoom'][$sid];
        $disp = $this->data['objStateDisp'][$sid];
        if ($rid > 0 && isset($this->data['rooms'][$rid]['name'])) {
            return '#' . $this->data['rooms'][$rid]['name'] . '@' . $disp;
        }
        return '@' . $disp;
    }

    /* ---------- Personal & Shared World .if Persistence ---------- */
    private function exportPersonalKV(): array {
        $kv = [];
        if ($this->curRoom >= 1 && $this->curRoom < count($this->data['rooms'])) {
            $kv['$_room'] = $this->data['rooms'][$this->curRoom]['nameRef'];
        }
        if ($this->curPlayer >= 0 && $this->curPlayer < count($this->data['objStateDisp'])) {
            $kv['$_player'] = '@' . $this->data['objStateDisp'][$this->curPlayer];
        }
        if ($this->focusObj >= 0 && $this->focusObj < count($this->data['objs'])) {
            $fsid = $this->data['objs'][$this->focusObj][2];
            $kv['$_focus'] = '@' . $this->data['objStateDisp'][$fsid];
        }
        for ($i = 0; $i < $this->data['persistCount']; $i++) {
            if ($this->mudMode && !empty($this->data['persistShared'][$i])) {
                continue;
            }
            $v = $this->persistVars[$i];
            if ($v['ty'] === TY_UNSET) {
                continue;
            }
            $kv[$this->persistKeyForSlot($i)] = $this->valToIfToken($v);
        }
        $nObj = count($this->data['objStateInit']);
        for ($sid = 0; $sid < $nObj; $sid++) {
            if ($this->mudMode && !empty($this->data['objStateShared'][$sid])) {
                continue;
            }
            $pref = $this->objKeyPrefix($sid);
            if ($this->objLoc[$sid] !== $this->data['objStateInit'][$sid]) {
                $kv[$pref . '$_location'] = $this->locToIfString($sid);
            }
            if ($this->objAmount[$sid] !== 0) {
                $kv[$pref . '$_amount'] = (string)$this->objAmount[$sid];
            }
        }
        return $kv;
    }

    private function importPersonalKV(array $kv): void {
        if (isset($kv['$_room'])) {
            $rn = strtolower(ltrim(trim($kv['$_room']), '#'));
            if (isset($this->roomNameToId[$rn])) {
                $this->curRoom = $this->roomNameToId[$rn];
            }
        }
        if (isset($kv['$_player'])) {
            $pn = strtolower(trim($kv['$_player']));
            if (isset($this->objDispToStateId[$pn])) {
                $this->curPlayer = $this->objDispToStateId[$pn];
            }
        }
        if (isset($kv['$_focus'])) {
            $fn = strtolower(ltrim(trim($kv['$_focus']), '@'));
            $this->focusObj = -1;
            foreach ($this->data['objs'] as $oid => $o) {
                if (strtolower($this->data['objStateDisp'][$o[2]]) === $fn) {
                    $this->focusObj = $oid;
                    break;
                }
            }
        }
        for ($i = 0; $i < $this->data['persistCount']; $i++) {
            if ($this->mudMode && !empty($this->data['persistShared'][$i])) {
                continue;
            }
            $k = $this->persistKeyForSlot($i);
            if (isset($kv[$k])) {
                $this->persistVars[$i] = $this->ifTokenToVal($kv[$k]);
            }
        }
        $nObj = count($this->data['objStateInit']);
        for ($sid = 0; $sid < $nObj; $sid++) {
            if ($this->mudMode && !empty($this->data['objStateShared'][$sid])) {
                continue;
            }
            $pref = $this->objKeyPrefix($sid);
            if (isset($kv[$pref . '$_location'])) {
                $this->applyIfLocation($sid, $kv[$pref . '$_location']);
            }
            if (isset($kv[$pref . '$_amount'])) {
                $this->objAmount[$sid] = (int)$kv[$pref . '$_amount'];
            }
        }
    }

    private function worldDir(): string {
        return $this->saveRoot . '/_world';
    }

    public function loadSharedWorld(): void {
        if (!$this->mudMode) {
            return;
        }
        $wdir = $this->worldDir();
        $gkv = if_read_kv($wdir . '/variables.if');
        $roomCache = [];
        $objCache = [];
        for ($i = 0; $i < $this->data['persistCount']; $i++) {
            if (empty($this->data['persistShared'][$i])) {
                continue;
            }
            $rid = $this->data['persistRoom'][$i];
            $oid = $this->data['persistObj'][$i];
            $vname = $this->data['varNames'][$this->data['persistName'][$i]] ?? '';
            $k = '$* ' . $vname;
            if ($oid > 0) {
                $oname = strtolower($this->data['objNames'][$oid] ?? '');
                if (!isset($objCache[$oname])) {
                    $objCache[$oname] = if_read_kv($wdir . '/objects/' . $oname . '.if');
                }
                if (isset($objCache[$oname][$k])) {
                    $this->persistVars[$i] = $this->ifTokenToVal($objCache[$oname][$k]);
                }
            } elseif ($rid > 0) {
                $rname = strtolower($this->data['rooms'][$rid]['name'] ?? '');
                if (!isset($roomCache[$rname])) {
                    $roomCache[$rname] = if_read_kv($wdir . '/rooms/' . $rname . '.if');
                }
                if (isset($roomCache[$rname][$k])) {
                    $this->persistVars[$i] = $this->ifTokenToVal($roomCache[$rname][$k]);
                }
            } else {
                if (isset($gkv[$k])) {
                    $this->persistVars[$i] = $this->ifTokenToVal($gkv[$k]);
                }
            }
        }
        $nObj = count($this->data['objStateInit']);
        for ($sid = 0; $sid < $nObj; $sid++) {
            if (empty($this->data['objStateShared'][$sid])) {
                continue;
            }
            $oname = strtolower($this->data['objStateDisp'][$sid]);
            if (!isset($objCache[$oname])) {
                $objCache[$oname] = if_read_kv($wdir . '/objects/' . $oname . '.if');
            }
            $okv = $objCache[$oname];
            if (isset($okv['$_location'])) {
                $this->applyIfLocation($sid, $okv['$_location']);
            }
            if (isset($okv['$_amount'])) {
                $this->objAmount[$sid] = (int)$okv['$_amount'];
            }
        }
    }

    private function markSharedSlotDirty(int $slot): void {
        if (!$this->mudMode || empty($this->data['persistShared'][$slot])) {
            return;
        }
        $rid = $this->data['persistRoom'][$slot];
        $oid = $this->data['persistObj'][$slot];
        if ($oid > 0) {
            $oname = strtolower($this->data['objNames'][$oid] ?? '');
            $this->dirtyWorldObjs[$oname] = true;
        } elseif ($rid > 0) {
            $rname = strtolower($this->data['rooms'][$rid]['name'] ?? '');
            $this->dirtyWorldRooms[$rname] = true;
        } else {
            $this->dirtyWorldGlobal = true;
        }
    }

    private function markSharedObjDirty(int $sid): void {
        if (!$this->mudMode || empty($this->data['objStateShared'][$sid])) {
            return;
        }
        $oname = strtolower($this->data['objStateDisp'][$sid]);
        $this->dirtyWorldObjs[$oname] = true;
    }

    public function flushSharedWorld(): void {
        if (!$this->mudMode) {
            return;
        }
        $wdir = $this->worldDir();
        if ($this->dirtyWorldGlobal) {
            $kv = [];
            for ($i = 0; $i < $this->data['persistCount']; $i++) {
                if (!empty($this->data['persistShared'][$i]) && $this->data['persistRoom'][$i] === 0 && $this->data['persistObj'][$i] === 0) {
                    $v = $this->persistVars[$i];
                    if ($v['ty'] !== TY_UNSET) {
                        $vname = $this->data['varNames'][$this->data['persistName'][$i]] ?? '';
                        $kv['$* ' . $vname] = $this->valToIfToken($v);
                    }
                }
            }
            if_write_kv($wdir . '/variables.if', $kv);
            $this->dirtyWorldGlobal = false;
        }
        foreach (array_keys($this->dirtyWorldRooms) as $rname) {
            $kv = [];
            for ($i = 0; $i < $this->data['persistCount']; $i++) {
                $rid = $this->data['persistRoom'][$i];
                if (!empty($this->data['persistShared'][$i]) && $rid > 0 && $this->data['persistObj'][$i] === 0) {
                    if (strtolower($this->data['rooms'][$rid]['name'] ?? '') === $rname) {
                        $v = $this->persistVars[$i];
                        if ($v['ty'] !== TY_UNSET) {
                            $vname = $this->data['varNames'][$this->data['persistName'][$i]] ?? '';
                            $kv['$* ' . $vname] = $this->valToIfToken($v);
                        }
                    }
                }
            }
            if_write_kv($wdir . '/rooms/' . $rname . '.if', $kv);
        }
        $this->dirtyWorldRooms = [];
        foreach (array_keys($this->dirtyWorldObjs) as $oname) {
            $kv = [];
            for ($i = 0; $i < $this->data['persistCount']; $i++) {
                $oid = $this->data['persistObj'][$i];
                if (!empty($this->data['persistShared'][$i]) && $oid > 0) {
                    if (strtolower($this->data['objNames'][$oid] ?? '') === $oname) {
                        $v = $this->persistVars[$i];
                        if ($v['ty'] !== TY_UNSET) {
                            $vname = $this->data['varNames'][$this->data['persistName'][$i]] ?? '';
                            $kv['$* ' . $vname] = $this->valToIfToken($v);
                        }
                    }
                }
            }
            $nObj = count($this->data['objStateInit']);
            for ($sid = 0; $sid < $nObj; $sid++) {
                if (!empty($this->data['objStateShared'][$sid]) && strtolower($this->data['objStateDisp'][$sid]) === $oname) {
                    if ($this->objLoc[$sid] !== $this->data['objStateInit'][$sid]) {
                        $kv['$_location'] = $this->locToIfString($sid);
                    }
                    if ($this->objAmount[$sid] !== 0) {
                        $kv['$_amount'] = (string)$this->objAmount[$sid];
                    }
                }
            }
            if_write_kv($wdir . '/objects/' . $oname . '.if', $kv);
        }
        $this->dirtyWorldObjs = [];
    }

    private function soloDir(): string {
        return $this->saveRoot . '/' . $this->sid;
    }

    private function playerPath(string $canonicalUser): string {
        return $this->saveRoot . '/players/' . $canonicalUser . '.if';
    }

    private function userPath(string $canonicalUser): string {
        return $this->saveRoot . '/users/' . $canonicalUser . '.if';
    }

    private function sessionMetaPath(): string {
        return $this->saveRoot . '/_sessions/' . $this->sid . '.if';
    }

    private function vmStatePath(): string {
        if ($this->mudMode) {
            return $this->saveRoot . '/_sessions/' . $this->sid . '.vm';
        }
        return $this->soloDir() . '/_vm.state';
    }

    public function loadSession(): bool {
        if ($this->mudMode) {
            $this->loadSharedWorld();
            $this->loadPresence();
            $this->pruneIdleUsers();
            $meta = if_read_kv($this->sessionMetaPath());
            if (empty($meta) && !is_file($this->vmStatePath())) {
                return false;
            }
            if (!empty($meta['_user'])) {
                $u = if_canonical_user($meta['_user']);
                $uinfo = if_read_kv($this->userPath($u));
                if (!empty($uinfo)) {
                    $this->currentUser = $u;
                    $this->currentDisplayName = $uinfo['_name'] ?? $u;
                    $this->importPersonalKV(if_read_kv($this->playerPath($u)));
                }
            } else {
                $this->importPersonalKV($meta);
            }
            $this->loadEphemeralVMState();
            return true;
        }
        $curPath = $this->soloDir() . '/_current.if';
        if (!is_file($curPath) && !is_file($this->vmStatePath())) {
            return false;
        }
        $this->importPersonalKV(if_read_kv($curPath));
        $this->loadEphemeralVMState();
        return true;
    }

    public function saveSession(): void {
        if ($this->mudMode) {
            $this->flushSharedWorld();
            if ($this->currentUser !== '') {
                if_write_kv($this->playerPath($this->currentUser), $this->exportPersonalKV());
                if_write_kv($this->sessionMetaPath(), ['_user' => $this->currentUser]);
                $this->presence[$this->currentUser] = [
                    'name' => $this->currentDisplayName,
                    'room' => $this->curRoom,
                    'last_seen' => time(),
                    'sid' => $this->sid,
                ];
                $this->savePresence();
            } else {
                $kv = $this->exportPersonalKV();
                if_write_kv($this->sessionMetaPath(), $kv);
            }
            $this->saveEphemeralVMState();
            return;
        }
        if_write_kv($this->soloDir() . '/_current.if', $this->exportPersonalKV());
        $this->saveEphemeralVMState();
    }

    private function loadEphemeralVMState(): void {
        $p = $this->vmStatePath();
        if (!is_file($p)) {
            $this->waitState = ['kind' => 'cmd'];
            return;
        }
        $raw = @file_get_contents($p);
        $st = $raw ? json_decode($raw, true) : null;
        if (!is_array($st)) {
            $this->waitState = ['kind' => 'cmd'];
            return;
        }
        $this->waitState = $st['waitState'] ?? ['kind' => 'cmd'];
        $this->callStack = $st['callStack'] ?? [];
        $this->stack = $st['stack'] ?? [];
        $this->blockStack = $st['blockStack'] ?? [];
        $this->loopStack = $st['loopStack'] ?? [];
        $this->lookStack = $st['lookStack'] ?? [];
        $this->tempVars = $st['tempVars'] ?? $this->tempVars;
        $this->cmdVars = $st['cmdVars'] ?? $this->cmdVars;
        $this->cmdVarSet = $st['cmdVarSet'] ?? $this->cmdVarSet;
        $this->ctxRoom = (int)($st['ctxRoom'] ?? $this->curRoom);
        $this->ctxObj = (int)($st['ctxObj'] ?? 0);
        $this->flowSig = (int)($st['flowSig'] ?? 0);
        $this->lastInput = (string)($st['lastInput'] ?? '');
        $this->quit = !empty($st['quit']);
    }

    private function saveEphemeralVMState(): void {
        $p = $this->vmStatePath();
        if (!$this->quit && is_array($this->waitState) && ($this->waitState['kind'] ?? 'cmd') === 'cmd' && count($this->callStack) === 0) {
            if (is_file($p)) {
                @unlink($p);
            }
            return;
        }
        $st = [
            'waitState' => $this->waitState,
            'callStack' => $this->callStack,
            'stack' => $this->stack,
            'blockStack' => $this->blockStack,
            'loopStack' => $this->loopStack,
            'lookStack' => $this->lookStack,
            'tempVars' => $this->tempVars,
            'cmdVars' => $this->cmdVars,
            'cmdVarSet' => $this->cmdVarSet,
            'ctxRoom' => $this->ctxRoom,
            'ctxObj' => $this->ctxObj,
            'flowSig' => $this->flowSig,
            'lastInput' => $this->lastInput,
            'quit' => $this->quit,
        ];
        if_atomic_write($p, json_encode($st));
    }

    /* ---------- MUD Presence & Events ---------- */
    private function presencePath(): string {
        return $this->saveRoot . '/_presence.json';
    }

    private function eventsPath(): string {
        return $this->saveRoot . '/_events.log';
    }

    private function loadPresence(): void {
        $raw = @file_get_contents($this->presencePath());
        $p = $raw ? json_decode($raw, true) : null;
        $this->presence = is_array($p) ? $p : [];
    }

    private function savePresence(): void {
        if_atomic_write($this->presencePath(), json_encode($this->presence));
    }

    private function pruneIdleUsers(): void {
        $now = time();
        $changed = false;
        foreach ($this->presence as $u => $info) {
            if (($now - (int)($info['last_seen'] ?? 0)) > IF_IDLE_TIMEOUT_SEC) {
                $room = (int)($info['room'] ?? 1);
                $this->releaseSharedForUser($u, $room);
                unset($this->presence[$u]);
                $changed = true;
            }
        }
        if ($changed) {
            $this->savePresence();
            $this->flushSharedWorld();
        }
    }

    private function releaseSharedForUser(string $canonicalUser, int $dropRoom): void {
        if (!$this->mudMode || empty($this->data['sharedDropOnLogout'])) {
            return;
        }
        $nObj = count($this->data['objStateInit']);
        for ($sid = 0; $sid < $nObj; $sid++) {
            if (!empty($this->data['objStateShared'][$sid]) && $this->objHolder[$sid] === $canonicalUser) {
                $this->objLoc[$sid] = $dropRoom > 0 ? $dropRoom : ($this->data['objStateInit'][$sid] ?: LOC_HIDDEN);
                $this->objHolder[$sid] = '';
                $this->objAmount[$sid] = 0;
                $this->markSharedObjDirty($sid);
            }
        }
    }

    private function appendEvent(string $scope, string $target, string $excludeUser, string $msg): void {
        $path = $this->eventsPath();
        if_ensure_dir(dirname($path));
        $lines = is_file($path) ? (@file($path, FILE_IGNORE_NEW_LINES | FILE_SKIP_EMPTY_LINES) ?: []) : [];
        $lastSeq = 0;
        if (count($lines) > 0) {
            $parts = explode("\t", $lines[count($lines) - 1], 2);
            $lastSeq = (int)$parts[0];
        }
        $seq = $lastSeq + 1;
        $lines[] = $seq . "\t" . $scope . "\t" . $target . "\t" . $excludeUser . "\t" . base64_encode($msg);
        if (count($lines) > 400) {
            $lines = array_slice($lines, -200);
        }
        if_atomic_write($path, implode("\n", $lines) . "\n");
    }

    public function drainEvents(int $sinceCursor): array {
        if (!$this->mudMode) {
            return ['', $sinceCursor];
        }
        $path = $this->eventsPath();
        if (!is_file($path)) {
            return ['', $sinceCursor];
        }
        $lines = @file($path, FILE_IGNORE_NEW_LINES | FILE_SKIP_EMPTY_LINES) ?: [];
        $maxSeq = $sinceCursor;
        $out = '';
        foreach ($lines as $ln) {
            $parts = explode("\t", $ln, 5);
            if (count($parts) < 5) {
                continue;
            }
            $seq = (int)$parts[0];
            if ($seq <= $sinceCursor) {
                continue;
            }
            if ($seq > $maxSeq) {
                $maxSeq = $seq;
            }
            $scope = $parts[1];
            $target = $parts[2];
            $excl = $parts[3];
            if ($excl !== '' && $excl === $this->currentUser) {
                continue;
            }
            if ($this->currentUser === '') {
                continue;
            }
            $match = false;
            if ($scope === 'all') {
                $match = true;
            } elseif ($scope === 'room' && (int)$target === $this->curRoom) {
                $match = true;
            } elseif ($scope === 'user' && $target === $this->currentUser) {
                $match = true;
            }
            if ($match) {
                $msg = base64_decode($parts[4], true);
                if ($msg !== false && $msg !== '') {
                    $out .= $msg . "\n";
                }
            }
        }
        return [$out, $maxSeq];
    }

    public function latestEventCursor(): int {
        if (!$this->mudMode) {
            return 0;
        }
        $path = $this->eventsPath();
        if (!is_file($path)) {
            return 0;
        }
        $lines = @file($path, FILE_IGNORE_NEW_LINES | FILE_SKIP_EMPTY_LINES) ?: [];
        if (count($lines) === 0) {
            return 0;
        }
        $parts = explode("\t", $lines[count($lines) - 1], 2);
        return (int)$parts[0];
    }

    /* ---------- Output & Stack Helpers ---------- */
    private function emitRaw(string $s): void {
        if ($s === '') {
            return;
        }
        if ($this->inStatus) {
            $this->statusBuf .= $s;
            return;
        }
        if ($this->inLine) {
            $this->lineBuf .= $s;
            return;
        }
        $this->outputSeq++;
        $this->outBuf .= $s;
    }

    private function printPrompt(): void {
        $this->emitRaw("\n" . $this->data['prompt']);
    }

    private function pushVal(array $v): void {
        if (count($this->stack) >= 256) {
            $this->emitRaw("ERROR: Stack overflow.\n");
            return;
        }
        $this->stack[] = $v;
    }

    private function pushNum(float $n): void { $this->pushVal($this->makeVal(TY_NUM, $n)); }
    private function pushBool(bool $b): void { $this->pushVal($this->makeVal(TY_BOOL, 0.0, $b ? 1 : 0)); }

    private function stackBase(): int {
        $n = count($this->blockStack);
        return $n > 0 ? $this->blockStack[$n - 1] : 0;
    }

    private function popRaw(): array {
        if (count($this->stack) <= $this->stackBase()) {
            $this->emitRaw("ERROR: Stack is empty.\n");
            return $this->makeVal(TY_ERROR);
        }
        return array_pop($this->stack);
    }

    private function blockOpen(): void { $this->blockStack[] = count($this->stack); }
    private function blockClose(): void {
        if (count($this->blockStack) === 0) {
            $this->emitRaw("ERROR: Unmatched block delimiter.\n");
            return;
        }
        array_pop($this->blockStack);
    }
    private function blockUnwind(int $n): void {
        while ($n > 0 && count($this->blockStack) > 0) {
            $base = array_pop($this->blockStack);
            if ($base < count($this->stack)) {
                $this->stack = array_slice($this->stack, 0, $base);
            }
            $n--;
        }
    }

    /* ---------- Scope & Variable Resolution ---------- */
    private function lookupPersist(int $roomId, int $objNameId, int $varNameId): int {
        $k = $roomId . ':' . $objNameId . ':' . $varNameId;
        return $this->persistLookup[$k] ?? -1;
    }

    private function readScoped(int $roomId, int $objNameId, int $varNameId): ?array {
        $slot = $this->lookupPersist($roomId, $objNameId, $varNameId);
        if ($slot >= 0 && $this->persistVars[$slot]['ty'] !== TY_UNSET) {
            return $this->persistVars[$slot];
        }
        return null;
    }

    private function findObjByScope(int $roomId, int $objNameId): int {
        foreach ($this->data['objs'] as $i => $o) {
            if ($o[12] === $roomId && $o[0] === $objNameId) {
                return $i;
            }
        }
        return -1;
    }

    private function readObjVar(int $roomId, int $objNameId, int $varNameId): ?array {
        $v = $this->readScoped($roomId, $objNameId, $varNameId);
        if ($v !== null) { return $v; }
        $oid = $this->findObjByScope($roomId, $objNameId);
        if ($oid < 0) { return null; }
        $p = $this->data['objs'][$oid][5];
        $depth = 0;
        while ($p >= 0 && $depth < 16) {
            $v = $this->readScoped(0, $this->data['objs'][$p][0], $varNameId);
            if ($v !== null) { return $v; }
            $p = $this->data['objs'][$p][5];
            $depth++;
        }
        return null;
    }

    private function hasInheritedVar(int $roomId, int $objNameId, int $varNameId): bool {
        $oid = $this->findObjByScope($roomId, $objNameId);
        if ($oid < 0) { return false; }
        $p = $this->data['objs'][$oid][5];
        $depth = 0;
        while ($p >= 0 && $depth < 16) {
            if ($this->readScoped(0, $this->data['objs'][$p][0], $varNameId) !== null) { return true; }
            $p = $this->data['objs'][$p][5];
            $depth++;
        }
        return false;
    }

    private function resolveObjVar(int $refId): array {
        if (!isset($this->data['objVarRefs'][$refId])) { return $this->makeVal(TY_ERROR); }
        [$oname, $vname] = $this->data['objVarRefs'][$refId];
        if ($this->ctxRoom !== 0) {
            $v = $this->readObjVar($this->ctxRoom, $oname, $vname);
            if ($v !== null) { return $v; }
        }
        $v = $this->readObjVar(0, $oname, $vname);
        return $v !== null ? $v : $this->makeVal(TY_ERROR);
    }

    private function resolveDynVar(int $varNameId): array {
        if ($varNameId >= 0 && $varNameId < count($this->cmdVarSet) && $this->cmdVarSet[$varNameId]) {
            return $this->cmdVars[$varNameId];
        }
        for ($d = count($this->loopStack) - 1; $d >= 0; $d--) {
            if ($this->loopStack[$d]['varId'] === $varNameId) {
                return $this->loopStack[$d]['vals'][$this->loopStack[$d]['idx']];
            }
        }
        if ($this->ctxObj !== 0 && $this->ctxRoom !== 0) {
            $v = $this->readObjVar($this->ctxRoom, $this->ctxObj, $varNameId);
            if ($v !== null) { return $v; }
        }
        if ($this->ctxRoom !== 0) {
            $v = $this->readScoped($this->ctxRoom, 0, $varNameId);
            if ($v !== null) { return $v; }
        }
        if ($this->ctxObj !== 0) {
            $v = $this->readObjVar(0, $this->ctxObj, $varNameId);
            if ($v !== null) { return $v; }
        }
        $v = $this->readScoped(0, 0, $varNameId);
        return $v !== null ? $v : $this->makeVal(TY_ERROR);
    }

    private function ctxObjStateId(): int {
        if ($this->ctxObj === 0) { return -1; }
        if ($this->ctxRoom !== 0) {
            $oid = $this->findObjByScope($this->ctxRoom, $this->ctxObj);
            if ($oid >= 0) { return $this->data['objs'][$oid][2]; }
        }
        $oid = $this->findObjByScope(0, $this->ctxObj);
        return $oid >= 0 ? $this->data['objs'][$oid][2] : -1;
    }

    private function effectiveParent(int $sid): int {
        if ($sid < 0 || $sid >= count($this->objLoc)) { return LOC_HIDDEN; }
        if ($this->objLoc[$sid] !== 0) { return $this->objLoc[$sid]; }
        if ($this->data['objStateRoom'][$sid] > 0) { return $this->data['objStateRoom'][$sid]; }
        return LOC_HIDDEN;
    }

    private function authoredParent(int $sid): int {
        if ($sid < 0 || $sid >= count($this->data['objStateInit'])) { return LOC_HIDDEN; }
        if ($this->data['objStateInit'][$sid] !== 0) { return $this->data['objStateInit'][$sid]; }
        if ($this->data['objStateRoom'][$sid] > 0) { return $this->data['objStateRoom'][$sid]; }
        return LOC_HIDDEN;
    }

    private function objectMovedSid(int $sid): bool {
        return $this->effectiveParent($sid) !== $this->authoredParent($sid);
    }

    private function makeObjValFromSid(int $sid): array {
        if ($sid < 0 || $sid >= count($this->data['objStateDisp'])) { return $this->makeVal(TY_ERROR); }
        return $this->makeVal(TY_OBJ, 0.0, $this->data['objStateName'][$sid], '@' . $this->data['objStateDisp'][$sid]);
    }

    private function parentCodeToVal(int $p, int $sid = -1): array {
        if ($p === LOC_HIDDEN) { return $this->makeVal(TY_ROOM, 0.0, LOC_HIDDEN, '#_hidden'); }
        if ($p > 0 && $p < count($this->data['rooms'])) {
            return $this->makeVal(TY_ROOM, 0.0, $p, $this->data['rooms'][$p]['nameRef']);
        }
        if ($p <= -3) { return $this->makeObjValFromSid(-3 - $p); }
        return $this->makeVal(TY_ROOM, 0.0, LOC_HIDDEN, '#_hidden');
    }

    private function valIsFalse(array $v): bool {
        if ($v['ty'] === TY_BOOL) { return $v['id'] === 0; }
        if ($v['ty'] === TY_STR) { return if_lower((string)$v['str']) === 'false'; }
        return false;
    }

    private function isClosedContainer(int $sid): bool {
        if ($sid < 0 || $sid >= count($this->objLoc)) { return false; }
        $v = $this->readObjVar($this->data['objStateRoom'][$sid], $this->data['objStateName'][$sid], $this->data['varOpenId']);
        if ($v !== null) { return $this->valIsFalse($v); }
        $v = $this->readObjVar($this->data['objStateRoom'][$sid], $this->data['objStateName'][$sid], $this->data['varSysOpenId']);
        if ($v !== null) { return $this->valIsFalse($v); }
        return false;
    }

    private function isHeldByCurrentPlayer(int $sid): bool {
        if ($this->effectiveParent($sid) !== $this->playerParentCode()) { return false; }
        if ($this->mudMode && !empty($this->data['objStateShared'][$sid])) {
            return $this->currentUser !== '' && $this->objHolder[$sid] === $this->currentUser;
        }
        return true;
    }

    private function sidChainReaches(int $sid, int $target1, int $target2, bool $respectClosed, int $implicitLoc): bool {
        $cur = $sid;
        $imp = $implicitLoc;
        $pcode = $this->playerParentCode();
        if ($sid < 0 || $sid >= count($this->objLoc)) { return false; }
        for ($depth = 0; $depth < 32; $depth++) {
            $p = $this->objLoc[$cur];
            if ($p === 0) {
                $p = $this->data['objStateRoom'][$cur] > 0 ? $this->data['objStateRoom'][$cur] : $imp;
            }
            $imp = LOC_HIDDEN;
            if ($p === $pcode && $this->mudMode && !empty($this->data['objStateShared'][$cur]) && $this->objHolder[$cur] !== $this->currentUser) {
                return false;
            }
            if ($p === $target1 || ($target2 !== 0 && $p === $target2)) { return true; }
            if ($p > -3) { return false; }
            $psid = -3 - $p;
            if ($psid < 0 || $psid >= count($this->objLoc)) { return false; }
            if ($respectClosed && $this->isClosedContainer($psid)) { return false; }
            $cur = $psid;
        }
        return false;
    }

    private function sidInScope(int $sid, int $implicitLoc): bool {
        return $this->sidChainReaches($sid, $this->curRoom, $this->playerParentCode(), true, $implicitLoc);
    }

    private function sidInInventory(int $sid, bool $respectClosed): bool {
        return $this->sidChainReaches($sid, $this->playerParentCode(), 0, $respectClosed, LOC_HIDDEN);
    }

    private function sidIsInside(int $childSid, int $ancLoc): bool {
        $cur = $childSid;
        $pcode = $this->playerParentCode();
        if ($childSid < 0 || $childSid >= count($this->objLoc)) { return false; }
        for ($depth = 0; $depth < 32; $depth++) {
            $p = $this->effectiveParent($cur);
            if ($p === $ancLoc) {
                if ($ancLoc === $pcode && $this->mudMode && !empty($this->data['objStateShared'][$cur])) {
                    return $this->currentUser !== '' && $this->objHolder[$cur] === $this->currentUser;
                }
                return true;
            }
            if ($p > -3) { return false; }
            $psid = -3 - $p;
            if ($psid < 0 || $psid >= count($this->objLoc)) { return false; }
            $cur = $psid;
        }
        return false;
    }

    private function resolveVal(array $v): array {
        if ($v['ty'] === TY_VARREF) {
            $id = $v['id'];
            if ($id >= 0 && $id < count($this->persistVars)) {
                if ($this->persistVars[$id]['ty'] !== TY_UNSET) { return $this->persistVars[$id]; }
                if ($this->data['persistObj'][$id] !== 0) {
                    $r = $this->readObjVar($this->data['persistRoom'][$id], $this->data['persistObj'][$id], $this->data['persistName'][$id]);
                    if ($r !== null) { return $r; }
                }
            }
            return $this->makeVal(TY_ERROR);
        }
        if ($v['ty'] === TY_TEMP_VARREF) {
            $id = $v['id'];
            if ($id >= 0 && $id < count($this->tempVars) && $this->tempVars[$id]['ty'] !== TY_UNSET) {
                return $this->tempVars[$id];
            }
            return $this->makeVal(TY_ERROR);
        }
        if ($v['ty'] === TY_DYN_VARREF) { return $this->resolveDynVar($v['id']); }
        if ($v['ty'] === TY_OBJ_VARREF) { return $this->resolveObjVar($v['id']); }
        if ($v['ty'] === TY_SYSVAR) {
            $kind = ($v['id'] >> 16) & 0xFFFF;
            $sid = $v['id'] & 0xFFFF;
            if ($kind === SYS_MUD) { return $this->makeVal(TY_BOOL, 0.0, $this->mudMode ? 1 : 0); }
            if ($kind === SYS_PHP) { return $this->makeVal(TY_BOOL, 0.0, $this->mudMode ? 0 : 1); }
            if ($kind === SYS_GO || $kind === SYS_JS || $kind === SYS_C || $kind === SYS_Z || $kind === SYS_GLULX) {
                return $this->makeVal(TY_BOOL, 0.0, 0);
            }
            if ($kind === SYS_PLAYER) { return $this->makeObjValFromSid($this->curPlayer); }
            if ($kind === SYS_PLAYER_NAME) {
                $lbl = (string)($this->data['objStateLabel'][$this->curPlayer] ?? '');
                if ($lbl === '' && $this->mudMode && $this->curPlayer === (int)($this->data['playerStateId'] ?? 0)) {
                    $lbl = $this->currentDisplayName;
                }
                return $this->makeVal(TY_STR, 0.0, 0, $lbl);
            }
            if ($kind === SYS_MUD_USER) { return $this->makeVal(TY_STR, 0.0, 0, $this->mudMode ? $this->currentUser : ''); }
            if ($kind === SYS_ROOM) {
                return $this->makeVal(TY_ROOM, 0.0, $this->curRoom, $this->data['rooms'][$this->curRoom]['nameRef'] ?? '');
            }
            if ($kind === SYS_OBJECT) {
                if ($this->ctxObj === 0) { return $this->makeVal(TY_ERROR); }
                $csid = $this->ctxObjStateId();
                return $this->makeVal(TY_OBJ, 0.0, $this->ctxObj, '@' . ($csid >= 0 ? $this->data['objStateDisp'][$csid] : ''));
            }
            if ($kind === SYS_NAME) {
                if ($this->ctxObj !== 0) {
                    $csid = $this->ctxObjStateId();
                    return $this->makeVal(TY_STR, 0.0, 0, $csid >= 0 ? $this->data['objStateLabel'][$csid] : '');
                }
                if ($this->ctxRoom >= 1 && $this->ctxRoom < count($this->data['rooms'])) {
                    return $this->makeVal(TY_STR, 0.0, 0, $this->data['rooms'][$this->ctxRoom]['label'] ?? '');
                }
                return $this->makeVal(TY_STR, 0.0, 0, '');
            }
            if ($kind === SYS_ROOM_NAME) {
                return $this->makeVal(TY_STR, 0.0, 0, $this->data['rooms'][$this->curRoom]['label'] ?? '');
            }
            if ($kind === SYS_OBJECT_NAME) {
                if ($this->ctxObj === 0) { return $this->makeVal(TY_STR, 0.0, 0, ''); }
                $csid = $this->ctxObjStateId();
                return $this->makeVal(TY_STR, 0.0, 0, $csid >= 0 ? $this->data['objStateLabel'][$csid] : '');
            }
            if ($kind === SYS_AMOUNT || $kind === SYS_LOCATION) {
                if ($sid === SYS_DYN_STATE) {
                    $sid = $this->ctxObjStateId();
                    if ($sid < 0 || $sid >= count($this->objLoc)) { return $this->makeVal(TY_ERROR); }
                }
            }
            if ($kind === SYS_AMOUNT) { return $this->makeVal(TY_NUM, (float)$this->objAmount[$sid]); }
            if ($kind === SYS_LOCATION) { return $this->parentCodeToVal($this->effectiveParent($sid), $sid); }
            if ($kind === SYS_INPUT) { return $this->makeVal(TY_STR, 0.0, 0, $this->lastInput); }
            if ($kind === SYS_FOCUS) {
                if ($this->focusObj < 0 || $this->focusObj >= count($this->data['objs'])) {
                    return $this->makeVal(TY_STR, 0.0, 0, '');
                }
                return $this->makeObjValFromSid($this->data['objs'][$this->focusObj][2]);
            }
        }
        if ($v['ty'] === TY_UNSET) { return $this->makeVal(TY_ERROR); }
        return $v;
    }

    private function popResolved(): array { return $this->resolveVal($this->popRaw()); }
    private function popBool(): bool {
        $v = $this->popResolved();
        if ($v['ty'] !== TY_BOOL) {
            $this->emitRaw("ERROR: Expected Boolean.\n");
            return false;
        }
        return $v['id'] !== 0;
    }
    private function popNum(): float {
        $v = $this->popResolved();
        if ($v['ty'] === TY_NUM) { return (float)$v['num']; }
        if ($v['ty'] === TY_STR) {
            [$ok, $n] = if_parse_double_strict((string)$v['str']);
            if ($ok) { return $n; }
        }
        $this->emitRaw("ERROR: Expected Number.\n");
        return 0.0;
    }

    private function valToDisplay(array $v): string {
        if ($v['ty'] === TY_NUM) { return if_format_num((float)$v['num']); }
        if ($v['ty'] === TY_BOOL) { return $v['id'] ? 'true' : 'false'; }
        if ($v['ty'] === TY_STR || $v['ty'] === TY_ROOM || $v['ty'] === TY_OBJ) { return (string)$v['str']; }
        return 'ERROR';
    }

    private function valToStr(array $v): array {
        if ($v['ty'] === TY_STR || $v['ty'] === TY_ROOM || $v['ty'] === TY_OBJ) { return [true, (string)$v['str']]; }
        if ($v['ty'] === TY_NUM) { return [true, if_format_num((float)$v['num'])]; }
        if ($v['ty'] === TY_BOOL) { return [true, $v['id'] ? 'true' : 'false']; }
        $this->emitRaw("ERROR: Expected String.\n");
        return [false, ''];
    }

    private function valsEqual(array $a, array $b): bool {
        if ($a['ty'] === $b['ty']) {
            if ($a['ty'] === TY_NUM) { return (float)$a['num'] == (float)$b['num']; }
            if ($a['ty'] === TY_BOOL || $a['ty'] === TY_ROOM || $a['ty'] === TY_OBJ || $a['ty'] === TY_WORDREF) { return $a['id'] === $b['id']; }
            if ($a['ty'] === TY_STR) { return (string)$a['str'] === (string)$b['str']; }
            if ($a['ty'] === TY_ERROR) { return true; }
            return false;
        }
        if ($a['ty'] === TY_NUM && $b['ty'] === TY_STR) {
            [$ok, $n] = if_parse_double_strict((string)$b['str']);
            return $ok && (float)$a['num'] == $n;
        }
        if ($b['ty'] === TY_NUM && $a['ty'] === TY_STR) {
            [$ok, $n] = if_parse_double_strict((string)$a['str']);
            return $ok && (float)$b['num'] == $n;
        }
        return false;
    }

    private function writePersistSlot(int $slot, array $val): void {
        if ($slot < 0 || $slot >= count($this->persistVars)) {
            $this->emitRaw("ERROR: Variable does not exist.\n");
            return;
        }
        if ($this->mudMode && !empty($this->data['persistShared'][$slot]) && $this->currentUser === '') {
            $this->emitRaw("ERROR: You must be logged in to do that.\n");
            return;
        }
        $this->persistVars[$slot] = $val;
        $this->markSharedSlotDirty($slot);
    }

    private function updateExistingScoped(int $roomId, int $objNameId, int $varNameId, array $val): bool {
        $slot = $this->lookupPersist($roomId, $objNameId, $varNameId);
        if ($slot >= 0 && $this->persistVars[$slot]['ty'] !== TY_UNSET) {
            $this->writePersistSlot($slot, $val);
            return true;
        }
        return false;
    }

    private function writeObjVar(int $refId, array $val): void {
        if (!isset($this->data['objVarRefs'][$refId])) {
            $this->emitRaw("ERROR: Variable does not exist.\n");
            return;
        }
        [$oname, $vname] = $this->data['objVarRefs'][$refId];
        if ($this->ctxRoom !== 0 && $this->findObjByScope($this->ctxRoom, $oname) >= 0) {
            $slot = $this->lookupPersist($this->ctxRoom, $oname, $vname);
            if ($slot >= 0) { $this->writePersistSlot($slot, $val); return; }
            $this->emitRaw("ERROR: Variable does not exist.\n");
            return;
        }
        $slot = $this->lookupPersist(0, $oname, $vname);
        if ($slot >= 0) { $this->writePersistSlot($slot, $val); return; }
        $this->emitRaw("ERROR: Variable does not exist.\n");
    }

    private function writeDynVar(int $varNameId, array $val): void {
        if ($this->ctxObj !== 0 && $this->ctxRoom !== 0) {
            if ($this->updateExistingScoped($this->ctxRoom, $this->ctxObj, $varNameId, $val)) { return; }
            if ($this->hasInheritedVar($this->ctxRoom, $this->ctxObj, $varNameId)) {
                $slot = $this->lookupPersist($this->ctxRoom, $this->ctxObj, $varNameId);
                if ($slot >= 0) { $this->writePersistSlot($slot, $val); return; }
            }
        }
        if ($this->ctxRoom !== 0 && $this->updateExistingScoped($this->ctxRoom, 0, $varNameId, $val)) { return; }
        if ($this->ctxObj !== 0) {
            if ($this->updateExistingScoped(0, $this->ctxObj, $varNameId, $val)) { return; }
            if ($this->hasInheritedVar(0, $this->ctxObj, $varNameId)) {
                $slot = $this->lookupPersist(0, $this->ctxObj, $varNameId);
                if ($slot >= 0) { $this->writePersistSlot($slot, $val); return; }
            }
        }
        if ($this->updateExistingScoped(0, 0, $varNameId, $val)) { return; }
        $this->emitRaw("ERROR: Variable does not exist.\n");
    }

    private function persistInitVal(int $slot): array {
        if (!empty($this->data['persistInit'])) {
            foreach ($this->data['persistInit'] as $item) {
                if ($item['s'] === $slot) {
                    return $this->makeVal((int)$item['t'], (float)($item['n'] ?? 0), (int)($item['i'] ?? 0), (string)($item['v'] ?? ''));
                }
            }
        }
        return $this->makeVal(TY_UNSET);
    }

    private function unsetScoped(int $roomId, int $objNameId, int $varNameId): void {
        $slot = $this->lookupPersist($roomId, $objNameId, $varNameId);
        if ($slot >= 0) {
            $this->writePersistSlot($slot, $this->persistInitVal($slot));
        }
    }

    private function scopedHasValue(int $roomId, int $objNameId, int $varNameId): bool {
        $slot = $this->lookupPersist($roomId, $objNameId, $varNameId);
        return $slot >= 0 && $this->persistVars[$slot]['ty'] !== TY_UNSET;
    }

    private function unsetDynVar(int $varNameId): void {
        $targetObj = $this->ctxRoom ? $this->ctxObj : 0;
        if ($this->ctxObj !== 0 && $this->ctxRoom !== 0) {
            if ($this->scopedHasValue($this->ctxRoom, $this->ctxObj, $varNameId) || $this->hasInheritedVar($this->ctxRoom, $this->ctxObj, $varNameId)) {
                $this->unsetScoped($this->ctxRoom, $this->ctxObj, $varNameId);
                return;
            }
        }
        if ($this->ctxRoom !== 0 && $this->scopedHasValue($this->ctxRoom, 0, $varNameId)) {
            $this->unsetScoped($this->ctxRoom, 0, $varNameId);
            return;
        }
        if ($this->ctxObj !== 0) {
            if ($this->scopedHasValue(0, $this->ctxObj, $varNameId) || $this->hasInheritedVar(0, $this->ctxObj, $varNameId)) {
                $this->unsetScoped(0, $this->ctxObj, $varNameId);
                return;
            }
        }
        if ($this->scopedHasValue(0, 0, $varNameId)) {
            $this->unsetScoped(0, 0, $varNameId);
            return;
        }
        $this->unsetScoped($this->ctxRoom, $targetObj, $varNameId);
    }

    /* ---------- Frame / Continuation Helpers ---------- */
    private function fnFrame(int $fnIdx, bool $isCustom = false): array {
        return ['k' => 'fn', 'fn' => $fnIdx, 'pc' => 0, 'cust' => $isCustom, 'ld' => count($this->loopStack)];
    }

    private function contFrame(string $op, array $args = []): array {
        return ['k' => 'cont', 'op' => $op, 'a' => $args];
    }

    private function pushSeq(array $items): void {
        for ($i = count($items) - 1; $i >= 0; $i--) {
            if ($items[$i] === null) { continue; }
            if ($items[$i]['k'] === 'fn' && $items[$i]['fn'] < 0) { continue; }
            $this->callStack[] = $items[$i];
        }
    }

    private function cbFrame(string $name): ?array {
        $fn = $this->data['callbacks'][$name] ?? -1;
        return $fn >= 0 ? $this->fnFrame($fn, false) : null;
    }

    private function msgFn(string $key): int {
        return $this->data['msgFns'][$key] ?? -1;
    }

    private function unwindLoops(int $targetDepth): void {
        while (count($this->loopStack) > $targetDepth) {
            array_pop($this->loopStack);
        }
    }

    private function pickObjState(int $objNameId): int {
        $n = count($this->data['objStateName']);
        for ($i = 0; $i < $n; $i++) {
            if ($this->data['objStateName'][$i] === $objNameId && $this->data['objStateRoom'][$i] === 0) { return $i; }
        }
        for ($i = 0; $i < $n; $i++) {
            if ($this->data['objStateName'][$i] === $objNameId && $this->objLoc[$i] !== 0) { return $i; }
        }
        for ($i = 0; $i < $n; $i++) {
            if ($this->data['objStateName'][$i] === $objNameId && $this->data['objStateRoom'][$i] === $this->curRoom) { return $i; }
        }
        for ($i = 0; $i < $n; $i++) {
            if ($this->data['objStateName'][$i] === $objNameId) { return $i; }
        }
        return -1;
    }

    private function popObjId(): int {
        $v = $this->popResolved();
        if ($v['ty'] !== TY_OBJ || $v['id'] <= 0) {
            $this->emitRaw("ERROR: Expected Object.\n");
            return 0;
        }
        return (int)$v['id'];
    }

    private function updateInv(int $objNameId, int $delta): int {
        $sid = $this->pickObjState($objNameId);
        if ($sid < 0) { return -1; }
        $isShared = $this->mudMode && !empty($this->data['objStateShared'][$sid]);
        if ($isShared) {
            if ($this->currentUser === '') {
                $this->emitRaw("ERROR: You must be logged in to do that.\n");
                return -1;
            }
            if ($delta > 0) {
                if ($this->objHolder[$sid] !== '' && $this->objHolder[$sid] !== $this->currentUser) {
                    $this->emitRaw("ERROR: That object is already held by another player.\n");
                    return -1;
                }
                $this->objLoc[$sid] = $this->playerParentCode();
                $this->objHolder[$sid] = $this->currentUser;
                $this->objAmount[$sid] = 1;
                $this->markSharedObjDirty($sid);
                return $sid;
            } else {
                if ($this->objHolder[$sid] === $this->currentUser) {
                    $this->objAmount[$sid] = 0;
                    $this->objHolder[$sid] = '';
                    $this->objLoc[$sid] = LOC_HIDDEN;
                    $this->markSharedObjDirty($sid);
                }
                return $sid;
            }
        }
        if ($delta < 0 && $this->objAmount[$sid] === 0 && $this->effectiveParent($sid) === $this->playerParentCode()) {
            $this->objAmount[$sid] = 1;
        }
        $amt = $this->objAmount[$sid] + $delta;
        if ($amt < 0) { $amt = 0; }
        $this->objAmount[$sid] = $amt;
        if ($delta > 0) { $this->objLoc[$sid] = $this->playerParentCode(); }
        return $sid;
    }

    /* ---------- Look / Describe Helpers ---------- */
    private function pushLookForRoom(int $room): void {
        $this->lookStack[] = ['room' => $room, 'done' => false];
        $idx = count($this->lookStack) - 1;
        $seq = [
            $this->contFrame('set_ctx', [$room, 0]),
            $this->cbFrame('_before_look'),
            $this->contFrame('clear_flow'),
            $this->contFrame('look_after_before', [$idx, $room]),
            $this->contFrame('look_pop'),
        ];
        $this->pushSeq($seq);
    }

    private function pushLookFinalize(int $idx): void {
        if ($idx < 0 || $idx >= count($this->lookStack) || $this->lookStack[$idx]['done']) {
            return;
        }
        $this->lookStack[$idx]['done'] = true;
        $room = $this->lookStack[$idx]['room'];
        $sids = [];
        if ($this->data['describeRoomObjects'] || $this->data['describeDroppedObjects']) {
            foreach ($this->data['objStateSort'] as $sid) {
                if ($sid === $this->curPlayer) { continue; }
                if ($this->effectiveParent($sid) !== $room) { continue; }
                if ($this->findObjByScope($this->data['objStateRoom'][$sid], $this->data['objStateName'][$sid]) < 0) { continue; }
                if (!$this->data['describeRoomObjects'] && !($this->data['describeDroppedObjects'] && $this->objectMovedSid($sid))) { continue; }
                $sids[] = $sid;
            }
        }
        $seq = [];
        if (count($sids) > 0) {
            $seq[] = $this->contFrame('emit_raw', ["\n"]);
            foreach ($sids as $sid) {
                $seq[] = $this->contFrame('desc_obj_start', [$sid, 1]);
            }
        }
        $seq[] = $this->cbFrame('_after_look');
        $seq[] = $this->contFrame('clear_flow');
        $this->pushSeq($seq);
    }

    private function flushActiveLook(): void {
        for ($i = count($this->lookStack) - 1; $i >= 0; $i--) {
            if (!$this->lookStack[$i]['done']) {
                $this->pushLookFinalize($i);
                return;
            }
        }
    }

    private function pushBeginTurn(): void {
        if ($this->quit) { return; }
        $this->resetReq = false;
        $seq = [$this->cbFrame('_before_input'), $this->contFrame('clear_flow')];
        if (isset($this->data['callbacks']['_status']) && $this->data['callbacks']['_status'] >= 0) {
            $seq[] = $this->contFrame('status_start');
            $seq[] = $this->cbFrame('_status');
            $seq[] = $this->contFrame('status_end');
        }
        $seq[] = $this->contFrame('prompt_wait');
        $this->pushSeq($seq);
    }

    /* ---------- Sync Eval for Guards & Choice Conditions ---------- */
    private function evalSyncBool(int $fnIdx, bool $isGuard): bool {
        if ($fnIdx < 0) { return true; }
        $saved = [
            $this->stack, $this->blockStack, $this->loopStack, $this->callStack,
            $this->flowSig, $this->waitState
        ];
        $this->stack = [];
        $this->blockStack = [];
        $this->loopStack = [];
        $this->callStack = [$this->fnFrame($fnIdx, false)];
        $this->flowSig = 0;
        $this->waitState = null;
        $guardRes = true;
        $this->stepLoop($isGuard, $guardRes);
        $res = $isGuard ? $guardRes : (count($this->stack) > 0 ? $this->popBool() : false);
        [$this->stack, $this->blockStack, $this->loopStack, $this->callStack, $this->flowSig, $this->waitState] = $saved;
        return $res;
    }

    /* ---------- Word Dispatch ---------- */
    private function findDispatchForObj(int $roomId, int $objNameId, int $nameId): int {
        $ds = $this->data['wordDispatches'];
        if ($roomId !== 0) {
            for ($i = 1; $i < count($ds); $i++) {
                $d = $ds[$i];
                if ($d[1] === 2 && $d[2] === $roomId && $d[3] === $objNameId && $d[4] === $nameId) { return $i; }
            }
        }
        for ($i = 1; $i < count($ds); $i++) {
            $d = $ds[$i];
            if ($d[1] === 2 && $d[2] !== 0 && $d[3] === $objNameId && $d[4] === $nameId) { return $i; }
        }
        for ($i = 1; $i < count($ds); $i++) {
            $d = $ds[$i];
            if ($d[1] === 2 && $d[2] === 0 && $d[3] === $objNameId && $d[4] === $nameId) { return $i; }
        }
        return 0;
    }

    private function findDispatchForRoom(int $roomId, int $nameId): int {
        $ds = $this->data['wordDispatches'];
        for ($i = 1; $i < count($ds); $i++) {
            $d = $ds[$i];
            if ($d[1] === 1 && $d[2] === $roomId && $d[4] === $nameId) { return $i; }
        }
        return 0;
    }

    private function findDispatchGlobal(int $nameId): int {
        $ds = $this->data['wordDispatches'];
        for ($i = 1; $i < count($ds); $i++) {
            $d = $ds[$i];
            if ($d[1] === 0 && $d[4] === $nameId) { return $i; }
        }
        return 0;
    }

    private function findBubbleDispatch(int $nameId): int {
        if ($this->ctxObj !== 0) {
            $did = $this->findDispatchForObj($this->ctxRoom, $this->ctxObj, $nameId);
            if ($did > 0) { return $did; }
        }
        if ($this->ctxRoom !== 0) {
            $did = $this->findDispatchForRoom($this->ctxRoom, $nameId);
            if ($did > 0) { return $did; }
        }
        return $this->findDispatchGlobal($nameId);
    }

    private function checkParamType(array $v, int $ptype): bool {
        switch ($ptype) {
            case 0: return true;
            case 1:
            case 3:
                if ($v['ty'] === TY_NUM) { return true; }
                $this->emitRaw("ERROR: Expected Number.\n"); return false;
            case 2:
                if ($v['ty'] === TY_NUM && floor((float)$v['num']) == (float)$v['num']) { return true; }
                $this->emitRaw("ERROR: Expected Integer.\n"); return false;
            case 4:
                if ($v['ty'] === TY_STR) { return true; }
                $this->emitRaw("ERROR: Expected String.\n"); return false;
            case 5:
                if ($v['ty'] === TY_BOOL) { return true; }
                $this->emitRaw("ERROR: Expected Boolean.\n"); return false;
            case 6:
                if ($v['ty'] === TY_ROOM) { return true; }
                $this->emitRaw("ERROR: Expected Room.\n"); return false;
            case 7:
                if ($v['ty'] === TY_OBJ) { return true; }
                $this->emitRaw("ERROR: Expected Object.\n"); return false;
            case 8:
                if ($v['ty'] === TY_WORDREF) { return true; }
                $this->emitRaw("ERROR: Expected WordRef.\n"); return false;
            default: return false;
        }
    }

    private function pushDispatchCall(int $did): void {
        if ($did < 1 || $did >= count($this->data['wordDispatches'])) {
            $this->emitRaw("ERROR: Invalid word reference.\n");
            return;
        }
        $d = $this->data['wordDispatches'][$did];
        $pstart = $d[6]; $pcount = $d[7]; $isVariadic = !empty($d[8]);
        if (count($this->stack) - $this->stackBase() < $pcount) {
            $this->emitRaw("ERROR: Stack is empty.\n");
            return;
        }
        if ($isVariadic) {
            $remEnd = count($this->stack) - $pcount;
            for ($i = $this->stackBase(); $i < $remEnd; $i++) {
                $this->stack[$i] = $this->resolveVal($this->stack[$i]);
            }
        }
        $savedTemps = [];
        for ($i = 0; $i < $pcount; $i++) {
            [$slot, $ptype] = $this->data['wordParams'][$pstart + $i];
            $val = $this->popResolved();
            if (!$this->checkParamType($val, $ptype)) {
                for ($j = count($savedTemps) - 1; $j >= 0; $j--) {
                    $this->tempVars[$savedTemps[$j][0]] = $savedTemps[$j][1];
                }
                return;
            }
            $savedTemps[] = [$slot, $this->tempVars[$slot]];
            $this->tempVars[$slot] = $val;
        }
        $savedStack = $isVariadic ? [] : $this->stack;
        $savedBlock = $isVariadic ? $this->blockStack : $this->blockStack;
        $savedRoom = $this->ctxRoom;
        $savedObj = $this->ctxObj;
        $doSwitch = !empty($d[5]);
        if (!$isVariadic) {
            $this->stack = [];
            $this->blockStack = [];
        }
        $this->callStack[] = $this->contFrame('end_dispatch', [
            'temps' => $savedTemps,
            'stack' => $savedStack,
            'block' => $savedBlock,
            'variadic' => $isVariadic,
            'switch' => $doSwitch,
            'room' => $savedRoom,
            'obj' => $savedObj,
        ]);
        if ($doSwitch) {
            if ($d[2] !== 0) { $this->ctxRoom = $d[2]; }
            $this->ctxObj = $d[3];
        }
        $this->callStack[] = $this->fnFrame($d[0], true);
    }

    /* ---------- Choice Handling ---------- */
    private function startChoice(int $choiceIdx): void {
        if (!isset($this->data['choices'][$choiceIdx])) { return; }
        $ch = $this->data['choices'][$choiceIdx];
        $vis = [];
        $autoNum = 1;
        foreach ($ch['options'] as $opt) {
            if ($opt['condFn'] >= 0 && !$this->evalSyncBool($opt['condFn'], false)) { continue; }
            if (!empty($opt['autoNum']) || $opt['key'] === '0') {
                $key = (string)$autoNum;
                $val = !empty($opt['value']) ? $opt['value'] : $key;
                $hdr = ($opt['header'] !== '') ? ($autoNum . ' ' . $opt['header']) : $key;
                $full = if_lower($hdr);
                $autoNum++;
            } else {
                $key = $opt['key'];
                $val = !empty($opt['value']) ? $opt['value'] : $opt['key'];
                $hdr = $opt['header'];
                $full = $opt['full'];
            }
            $vis[] = [
                'key' => $key,
                'value' => $val,
                'valueLow' => if_lower($val),
                'header' => $hdr,
                'full' => $full,
                'desc' => $opt['desc'],
                'bodyFn' => $opt['bodyFn'],
            ];
        }
        if (count($vis) === 0) { return; }
        $this->waitState = ['kind' => 'choice', 'prompt' => $ch['prompt'], 'vis' => $vis];
        $this->showChoicePrompt($ch['prompt'], $vis);
    }

    private function showChoicePrompt(string $prompt, array $vis): void {
        if ($prompt !== '') { $this->emitRaw($prompt . "\n"); }
        $ui = [];
        foreach ($vis as $v) {
            $this->emitRaw($v['header'] . "\n");
            $ui[] = [
                'key' => $v['key'],
                'value' => $v['value'],
                'label' => $v['header'],
                'text' => $v['header'],
                'description' => $v['desc'],
            ];
        }
        $this->printPrompt();
        $this->choicesOut = $ui;
    }

    /* ---------- MUD Account & Social Words ---------- */
    private function checkThrottle(string $canonical): bool {
        $p = $this->saveRoot . '/_throttle/' . $canonical . '.if';
        $kv = if_read_kv($p);
        $until = (int)($kv['_until'] ?? 0);
        return $until > time();
    }

    private function recordLoginFailure(string $canonical): void {
        $p = $this->saveRoot . '/_throttle/' . $canonical . '.if';
        $kv = if_read_kv($p);
        $fails = (int)($kv['_failures'] ?? 0) + 1;
        $until = ($fails >= IF_THROTTLE_MAX) ? (time() + IF_THROTTLE_LOCK_SEC) : 0;
        if_write_kv($p, ['_failures' => (string)$fails, '_until' => (string)$until]);
    }

    private function clearThrottle(string $canonical): void {
        $p = $this->saveRoot . '/_throttle/' . $canonical . '.if';
        if (is_file($p)) { @unlink($p); }
    }

    private function execMudWord(string $w): void {
        if (!$this->mudMode) {
            $this->emitRaw("ERROR: This command is only available in MUD mode.\n");
            return;
        }
        switch ($w) {
            case 'mud_say': {
                [, $msg] = $this->valToStr($this->popResolved());
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                $this->appendEvent('room', (string)$this->curRoom, $this->currentUser, $this->currentDisplayName . ' says: ' . $msg);
                $this->emitRaw("You say: " . $msg . "\n");
                return;
            }
            case 'mud_emote': {
                [, $msg] = $this->valToStr($this->popResolved());
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                $this->appendEvent('room', (string)$this->curRoom, $this->currentUser, $this->currentDisplayName . ' ' . $msg);
                $this->emitRaw("You " . $msg . "\n");
                return;
            }
            case 'mud_broadcast': {
                [, $msg] = $this->valToStr($this->popResolved());
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                $this->appendEvent('room', (string)$this->curRoom, $this->currentUser, $msg);
                return;
            }
            case 'mud_online': {
                $names = [];
                foreach ($this->presence as $info) {
                    $names[] = (string)($info['name'] ?? '');
                }
                sort($names);
                $this->emitRaw("Online users: " . implode(', ', $names) . "\n");
                return;
            }
            case 'mud_players_here': {
                $names = [];
                foreach ($this->presence as $u => $info) {
                    if ($u === $this->currentUser) { continue; }
                    if ((int)($info['room'] ?? 0) === $this->curRoom) {
                        $names[] = (string)($info['name'] ?? $u);
                    }
                }
                sort($names);
                for ($i = count($names) - 1; $i >= 0; $i--) {
                    $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $names[$i]));
                }
                return;
            }
            case 'mud_whisper': {
                [, $target] = $this->valToStr($this->popResolved());
                [, $msg] = $this->valToStr($this->popResolved());
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                $tc = if_canonical_user($target);
                if (!isset($this->presence[$tc])) {
                    $this->emitRaw("User " . $target . " is not online.\n");
                    return;
                }
                $this->appendEvent('user', $tc, '', $this->currentDisplayName . ' whispers: ' . $msg);
                $this->emitRaw("You whisper to " . $target . ": " . $msg . "\n");
                return;
            }
            case 'mud_give': {
                [, $target] = $this->valToStr($this->popResolved());
                $itemVal = $this->popResolved();
                $amount = (int)$this->popNum();
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                if ($itemVal['ty'] !== TY_OBJ || $itemVal['id'] <= 0) { $this->emitRaw("ERROR: Expected Object.\n"); return; }
                if ($amount <= 0) { $this->emitRaw("Amount must be greater than 0.\n"); return; }
                $sid = $this->pickObjState((int)$itemVal['id']);
                if ($sid < 0 || !$this->isHeldByCurrentPlayer($sid) || $this->objAmount[$sid] < $amount) {
                    $this->emitRaw("You don't have enough " . $itemVal['str'] . ".\n");
                    return;
                }
                $tc = if_canonical_user($target);
                if (!isset($this->presence[$tc]) || (int)$this->presence[$tc]['room'] !== $this->curRoom) {
                    $this->emitRaw("User " . $target . " is not here.\n");
                    return;
                }
                if ($tc === $this->currentUser) {
                    $this->emitRaw("You can't give items to yourself.\n");
                    return;
                }
                $tdisp = (string)($this->presence[$tc]['name'] ?? $target);
                $isShared = !empty($this->data['objStateShared'][$sid]);
                if ($isShared) {
                    if ($amount !== 1) {
                        $this->emitRaw("You can only give 1 of a unique shared object.\n");
                        return;
                    }
                    $this->objLoc[$sid] = -3 - (int)($this->data['playerStateId'] ?? 0);
                    $this->objHolder[$sid] = $tc;
                    $this->objAmount[$sid] = 1;
                    $this->markSharedObjDirty($sid);
                } else {
                    $this->objAmount[$sid] -= $amount;
                    $tkv = if_read_kv($this->playerPath($tc));
                    $pref = $this->objKeyPrefix($sid);
                    $cur = (int)($tkv[$pref . '$_amount'] ?? 0);
                    $tkv[$pref . '$_amount'] = (string)($cur + $amount);
                    $tkv[$pref . '$_location'] = '@_player';
                    if_write_kv($this->playerPath($tc), $tkv);
                }
                if ($amount === 1) {
                    $this->emitRaw("You gave " . $itemVal['str'] . " to " . $tdisp . ".\n");
                    $this->appendEvent('room', (string)$this->curRoom, $this->currentUser, $this->currentDisplayName . ' gave ' . $itemVal['str'] . ' to ' . $tdisp . '.');
                } else {
                    $this->emitRaw("You gave " . $amount . " " . $itemVal['str'] . " to " . $tdisp . ".\n");
                    $this->appendEvent('room', (string)$this->curRoom, $this->currentUser, $this->currentDisplayName . ' gave ' . $amount . ' ' . $itemVal['str'] . ' to ' . $tdisp . '.');
                }
                return;
            }
            case 'mud_create_user': {
                [, $username] = $this->valToStr($this->popResolved());
                [, $password] = $this->valToStr($this->popResolved());
                $username = trim($username);
                if (!if_validate_username($username) || $password === '') {
                    $this->emitRaw("ERROR: User creation failed: invalid username or password.\n");
                    return;
                }
                $cu = if_canonical_user($username);
                if (is_file($this->userPath($cu))) {
                    $this->emitRaw("ERROR: User creation failed: user already exists.\n");
                    return;
                }
                $salt = random_bytes(16);
                $hash = hash_pbkdf2('sha256', $password, $salt, IF_PBKDF2_ITERS, 32, false);
                $now = (string)time();
                if_write_kv($this->userPath($cu), [
                    '_name' => $username,
                    '_salt' => bin2hex($salt),
                    '_hash' => $hash,
                    '_created' => $now,
                    '_last_login' => $now,
                ]);
                if_write_kv($this->playerPath($cu), ['$_room' => '#_main']);
                $this->emitRaw("User " . $username . " created.\n");
                return;
            }
            case 'mud_login': {
                [, $username] = $this->valToStr($this->popResolved());
                [, $password] = $this->valToStr($this->popResolved());
                if ($this->currentUser !== '') {
                    $this->emitRaw("ERROR: Already logged in as " . $this->currentDisplayName . ".\n");
                    return;
                }
                $cu = if_canonical_user($username);
                if ($cu === '' || $this->checkThrottle($cu)) {
                    $this->emitRaw("ERROR: Login failed.\n");
                    return;
                }
                $uinfo = if_read_kv($this->userPath($cu));
                if (empty($uinfo) || empty($uinfo['_salt']) || empty($uinfo['_hash'])) {
                    $this->recordLoginFailure($cu);
                    $this->emitRaw("ERROR: Login failed.\n");
                    return;
                }
                $saltBin = @hex2bin($uinfo['_salt']);
                if ($saltBin === false) {
                    $this->emitRaw("ERROR: Login failed.\n");
                    return;
                }
                $calc = hash_pbkdf2('sha256', $password, $saltBin, IF_PBKDF2_ITERS, 32, false);
                if (!hash_equals($uinfo['_hash'], $calc)) {
                    $this->recordLoginFailure($cu);
                    $this->emitRaw("ERROR: Login failed.\n");
                    return;
                }
                $this->clearThrottle($cu);
                $uinfo['_last_login'] = (string)time();
                if_write_kv($this->userPath($cu), $uinfo);

                $this->currentUser = $cu;
                $this->currentDisplayName = $uinfo['_name'] ?? $username;
                $this->stack = [];
                $this->initState();
                $this->loadSharedWorld();
                $pkv = if_read_kv($this->playerPath($cu));
                if (!isset($pkv['$_room']) || !isset($this->roomNameToId[strtolower(ltrim($pkv['$_room'], '#'))])) {
                    $pkv['$_room'] = '#_main';
                    if_write_kv($this->playerPath($cu), $pkv);
                }
                $this->importPersonalKV($pkv);
                $this->emitRaw("Logged in as " . $this->currentDisplayName . ".\n");
                $this->ctxRoom = $this->curRoom;
                $this->ctxObj = 0;
                $this->flushActiveLook();
                $this->pushLookForRoom($this->curRoom);
                return;
            }
            case 'mud_logout': {
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                $this->releaseSharedForUser($this->currentUser, $this->curRoom);
                if_write_kv($this->playerPath($this->currentUser), $this->exportPersonalKV());
                unset($this->presence[$this->currentUser]);
                $this->savePresence();
                $disp = $this->currentDisplayName;
                $this->currentUser = '';
                $this->currentDisplayName = '';
                $this->stack = [];
                $this->emitRaw("Logged out (" . $disp . ").\n");
                return;
            }
            case 'mud_change_password': {
                [, $oldPass] = $this->valToStr($this->popResolved());
                [, $newPass] = $this->valToStr($this->popResolved());
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                if ($newPass === '') { $this->emitRaw("ERROR: Password change failed.\n"); return; }
                $uinfo = if_read_kv($this->userPath($this->currentUser));
                $saltBin = isset($uinfo['_salt']) ? @hex2bin($uinfo['_salt']) : false;
                if ($saltBin === false || !hash_equals($uinfo['_hash'] ?? '', hash_pbkdf2('sha256', $oldPass, $saltBin, IF_PBKDF2_ITERS, 32, false))) {
                    $this->emitRaw("ERROR: Password change failed.\n");
                    return;
                }
                $newSalt = random_bytes(16);
                $uinfo['_salt'] = bin2hex($newSalt);
                $uinfo['_hash'] = hash_pbkdf2('sha256', $newPass, $newSalt, IF_PBKDF2_ITERS, 32, false);
                if_write_kv($this->userPath($this->currentUser), $uinfo);
                $this->emitRaw("Password changed.\n");
                return;
            }
            case 'mud_change_username': {
                [, $newName] = $this->valToStr($this->popResolved());
                $newName = trim($newName);
                if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                if (!if_validate_username($newName)) { $this->emitRaw("Invalid username.\n"); return; }
                $oldCu = $this->currentUser;
                $newCu = if_canonical_user($newName);
                if ($newCu !== $oldCu && is_file($this->userPath($newCu))) {
                    $this->emitRaw("Error changing username: user already exists.\n");
                    return;
                }
                $uinfo = if_read_kv($this->userPath($oldCu));
                $uinfo['_name'] = $newName;
                if_write_kv($this->userPath($newCu), $uinfo);
                if ($newCu !== $oldCu) {
                    @unlink($this->userPath($oldCu));
                    if (is_file($this->playerPath($oldCu))) {
                        @rename($this->playerPath($oldCu), $this->playerPath($newCu));
                    }
                    $nObj = count($this->data['objStateInit']);
                    for ($sid = 0; $sid < $nObj; $sid++) {
                        if (!empty($this->data['objStateShared'][$sid]) && $this->objLoc[$sid] === -1 && $this->objHolder[$sid] === $oldCu) {
                            $this->objHolder[$sid] = $newCu;
                            $this->markSharedObjDirty($sid);
                        }
                    }
                    unset($this->presence[$oldCu]);
                }
                $this->currentUser = $newCu;
                $this->currentDisplayName = $newName;
                $this->emitRaw("Username changed to " . $newName . ".\nLogged in as " . $newName . ".\n");
                return;
            }
            case 'mud_delete_user': {
                [, $target] = $this->valToStr($this->popResolved());
                $tc = if_canonical_user($target);
                if ($this->currentUser === '' || $tc !== $this->currentUser) {
                    $this->emitRaw("Error: You can only delete your own user.\n");
                    return;
                }
                @unlink($this->userPath($tc));
                @unlink($this->playerPath($tc));
                $nObj = count($this->data['objStateInit']);
                for ($sid = 0; $sid < $nObj; $sid++) {
                    if (!empty($this->data['objStateShared'][$sid]) && $this->objLoc[$sid] === -1 && $this->objHolder[$sid] === $tc) {
                        $this->objLoc[$sid] = $this->data['objStateInit'][$sid];
                        $this->objHolder[$sid] = '';
                        $this->objAmount[$sid] = 0;
                        $this->markSharedObjDirty($sid);
                    }
                }
                unset($this->presence[$tc]);
                $this->savePresence();
                $this->currentUser = '';
                $this->currentDisplayName = '';
                $this->emitRaw("User " . $target . " deleted.\n");
                return;
            }
        }
    }

    /* ---------- Built-in Words ---------- */
    private function execWord(string $w): void {
        if (str_starts_with($w, 'mud_')) {
            if ($w === 'mud_unsupported') {
                $this->emitRaw("ERROR: This command is only available in MUD mode.\n");
                return;
            }
            $this->execMudWord($w);
            return;
        }
        switch ($w) {
            case 'goto': {
                $v = $this->popResolved();
                if ($v['ty'] !== TY_ROOM || $v['id'] < 1 || $v['id'] >= count($this->data['rooms'])) {
                    $this->emitRaw("ERROR: Expected Room.\n");
                    return;
                }
                if ($this->curPlayer >= 0 && $this->curPlayer < count($this->objLoc)) {
                    $this->objLoc[$this->curPlayer] = (int)$v['id'];
                }
                $seq = [];
                $curRm = $this->data['rooms'][$this->curRoom] ?? null;
                if ($curRm && $curRm['exitFn'] >= 0) {
                    $seq[] = $this->contFrame('set_ctx', [$this->curRoom, 0]);
                    $seq[] = $this->fnFrame($curRm['exitFn'], false);
                    $seq[] = $this->contFrame('clear_flow');
                }
                $seq[] = $this->contFrame('goto_enter', [$v['id']]);
                $this->pushSeq($seq);
                $this->flushActiveLook();
                return;
            }
            case 'look':
                $this->pushLookForRoom($this->curRoom);
                $this->flushActiveLook();
                return;
            case 'reset':
                $this->initState();
                $this->loadSharedWorld();
                $this->resetReq = true;
                $seq = [$this->contFrame('goto_enter', [$this->curRoom]), $this->contFrame('reset_after')];
                $this->pushSeq($seq);
                return;
            case 'quit':
                $this->quit = true;
                return;
            case 'save': {
                $slot = 'default';
                if (count($this->stack) > $this->stackBase()) {
                    $v = $this->popResolved();
                    if ($v['ty'] === TY_STR && $v['str'] !== '') { $slot = (string)$v['str']; }
                }
                $slot = if_sanitize_slot($slot);
                $path = $this->mudMode
                    ? ($this->currentUser !== '' ? $this->saveRoot . '/players/' . $this->currentUser . '_' . $slot . '.if' : '')
                    : ($this->soloDir() . '/' . $slot . '.if');
                if ($path === '' || !if_write_kv($path, $this->exportPersonalKV())) {
                    $this->emitRaw("ERROR: Could not save game.\n");
                }
                return;
            }
            case 'load': {
                $slot = 'default';
                if (count($this->stack) > $this->stackBase()) {
                    $v = $this->popResolved();
                    if ($v['ty'] === TY_STR && $v['str'] !== '') { $slot = (string)$v['str']; }
                }
                $slot = if_sanitize_slot($slot);
                $path = $this->mudMode
                    ? ($this->currentUser !== '' ? $this->saveRoot . '/players/' . $this->currentUser . '_' . $slot . '.if' : '')
                    : ($this->soloDir() . '/' . $slot . '.if');
                if ($path === '' || !is_file($path)) {
                    $this->emitRaw("ERROR: Could not load game.\n");
                    return;
                }
                $this->initState();
                $this->loadSharedWorld();
                $this->importPersonalKV(if_read_kv($path));
                $this->pushLookForRoom($this->curRoom);
                $this->flushActiveLook();
                return;
            }
            case 'stack': {
                $parts = [];
                for ($i = $this->stackBase(); $i < count($this->stack); $i++) {
                    $parts[] = $this->valToDisplay($this->stack[$i]);
                }
                $this->emitRaw('STACK: [' . implode(' ', $parts) . "].\n");
                return;
            }
            case 'stack_size': $this->pushNum((float)(count($this->stack) - $this->stackBase())); return;
            case 'dup':
                if (count($this->stack) <= $this->stackBase()) { $this->emitRaw("ERROR: Stack is empty.\n"); return; }
                $this->pushVal($this->stack[count($this->stack) - 1]);
                return;
            case 'drop': $this->popRaw(); return;
            case 'swap':
                if (count($this->stack) - $this->stackBase() < 2) { $this->emitRaw("ERROR: Stack is empty.\n"); return; }
                $a = $this->popRaw(); $b = $this->popRaw();
                $this->pushVal($a); $this->pushVal($b);
                return;
            case 'over':
                if (count($this->stack) - $this->stackBase() < 2) { $this->emitRaw("ERROR: Stack is empty.\n"); return; }
                $this->pushVal($this->stack[count($this->stack) - 2]);
                return;
            case 'print': $this->emitRaw($this->valToDisplay($this->popResolved())); return;
            case 'not': $this->pushBool(!$this->popBool()); return;
            case 'and': $a = $this->popBool(); $b = $this->popBool(); $this->pushBool($a && $b); return;
            case 'or': $a = $this->popBool(); $b = $this->popBool(); $this->pushBool($a || $b); return;
            case 'and_all':
            case 'or_all': {
                $cnt = count($this->stack) - $this->stackBase();
                if ($cnt <= 0) { $this->emitRaw("ERROR: Stack is empty.\n"); $this->pushBool(false); return; }
                $isAnd = ($w === 'and_all');
                $res = $isAnd;
                for ($i = 0; $i < $cnt; $i++) { $b = $this->popBool(); $res = $isAnd ? ($res && $b) : ($res || $b); }
                $this->pushBool($res);
                return;
            }
            case 'and_n':
            case 'or_n': {
                $n = (int)$this->popNum();
                if ($n <= 0) { $this->emitRaw("ERROR: Missing argument.\n"); $this->pushBool(false); return; }
                $isAnd = ($w === 'and_n');
                $res = $isAnd;
                for ($i = 0; $i < $n; $i++) { $b = $this->popBool(); $res = $isAnd ? ($res && $b) : ($res || $b); }
                $this->pushBool($res);
                return;
            }
            case '+': $a = $this->popNum(); $b = $this->popNum(); $this->pushNum($a + $b); return;
            case '-': $a = $this->popNum(); $b = $this->popNum(); $this->pushNum($a - $b); return;
            case '*': $a = $this->popNum(); $b = $this->popNum(); $this->pushNum($a * $b); return;
            case '/':
                $a = $this->popNum(); $b = $this->popNum();
                if ($b == 0.0) { $this->emitRaw("ERROR: Division by zero.\n"); $this->pushVal($this->makeVal(TY_ERROR)); return; }
                $this->pushNum($a / $b); return;
            case 'mod':
                $a = $this->popNum(); $b = $this->popNum();
                if ($b == 0.0) { $this->emitRaw("ERROR: Division by zero.\n"); $this->pushVal($this->makeVal(TY_ERROR)); return; }
                $this->pushNum(fmod($a, $b)); return;
            case 'min': $a = $this->popNum(); $b = $this->popNum(); $this->pushNum($a < $b ? $a : $b); return;
            case 'max': $a = $this->popNum(); $b = $this->popNum(); $this->pushNum($a > $b ? $a : $b); return;
            case 'floor': $this->pushNum(floor($this->popNum())); return;
            case 'abs': $this->pushNum(abs($this->popNum())); return;
            case 'time_ms': $this->pushNum(floor(microtime(true) * 1000.0)); return;
            case 'random': {
                $b = (int)$this->popNum(); $a = (int)$this->popNum();
                if ($a > $b) { [$a, $b] = [$b, $a]; }
                $this->pushNum((float)random_int($a, $b));
                return;
            }
            case 'pick': {
                $n = (int)$this->popNum();
                if ($n <= 0) { $this->emitRaw("ERROR: Missing argument.\n"); $this->pushVal($this->makeVal(TY_ERROR)); return; }
                $items = [];
                for ($i = 0; $i < $n; $i++) { $items[] = $this->popRaw(); }
                $this->pushVal($items[random_int(0, count($items) - 1)]);
                return;
            }
            case 'str_concat':
                [$ok1, $a] = $this->valToStr($this->popResolved());
                [$ok2, $b] = $this->valToStr($this->popResolved());
                if (!$ok1 || !$ok2) { $this->pushVal($this->makeVal(TY_ERROR)); return; }
                $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $a . $b)); return;
            case 'str_contains':
                [$ok1, $a] = $this->valToStr($this->popResolved());
                [$ok2, $b] = $this->valToStr($this->popResolved());
                $this->pushBool($ok1 && $ok2 && ($b === '' || strpos($a, $b) !== false)); return;
            case 'str_len':
                [$ok, $a] = $this->valToStr($this->popResolved());
                $this->pushNum($ok ? (float)if_strlen($a) : 0.0); return;
            case 'str_lower':
                [$ok, $a] = $this->valToStr($this->popResolved());
                $this->pushVal($ok ? $this->makeVal(TY_STR, 0.0, 0, if_lower($a)) : $this->makeVal(TY_ERROR)); return;
            case 'str_upper':
                [$ok, $a] = $this->valToStr($this->popResolved());
                $this->pushVal($ok ? $this->makeVal(TY_STR, 0.0, 0, if_upper($a)) : $this->makeVal(TY_ERROR)); return;
            case 'str_trim':
                [$ok, $a] = $this->valToStr($this->popResolved());
                $this->pushVal($ok ? $this->makeVal(TY_STR, 0.0, 0, trim($a)) : $this->makeVal(TY_ERROR)); return;
            case 'str_starts_with':
                [$ok1, $a] = $this->valToStr($this->popResolved());
                [$ok2, $b] = $this->valToStr($this->popResolved());
                $this->pushBool($ok1 && $ok2 && str_starts_with($a, $b)); return;
            case 'str_ends_with':
                [$ok1, $a] = $this->valToStr($this->popResolved());
                [$ok2, $b] = $this->valToStr($this->popResolved());
                $this->pushBool($ok1 && $ok2 && str_ends_with($a, $b)); return;
            case 'str_split':
                [$ok1, $s] = $this->valToStr($this->popResolved());
                [$ok2, $sep] = $this->valToStr($this->popResolved());
                if (!$ok1 || !$ok2) { $this->pushVal($this->makeVal(TY_ERROR)); return; }
                if ($sep === '') { $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $s)); return; }
                $parts = explode($sep, $s);
                for ($i = count($parts) - 1; $i >= 0; $i--) {
                    $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $parts[$i]));
                }
                return;
            case 'to_number': {
                $v = $this->popResolved();
                if ($v['ty'] === TY_NUM) { $this->pushVal($v); return; }
                if ($v['ty'] === TY_STR) {
                    [$ok, $n] = if_parse_double_strict((string)$v['str']);
                    if ($ok) { $this->pushNum($n); return; }
                }
                $this->pushVal($this->makeVal(TY_ERROR)); return;
            }
            case '=': $this->pushBool($this->valsEqual($this->popResolved(), $this->popResolved())); return;
            case '!=': $this->pushBool(!$this->valsEqual($this->popResolved(), $this->popResolved())); return;
            case '>': $a = $this->popNum(); $b = $this->popNum(); $this->pushBool($a > $b); return;
            case '<': $a = $this->popNum(); $b = $this->popNum(); $this->pushBool($a < $b); return;
            case '>=': $a = $this->popNum(); $b = $this->popNum(); $this->pushBool($a >= $b); return;
            case '<=': $a = $this->popNum(); $b = $this->popNum(); $this->pushBool($a <= $b); return;
            case 'player_set': {
                $oid = $this->popObjId();
                if ($oid <= 0) { $this->emitRaw("ERROR: Expected Object.\n"); return; }
                $sid = $this->pickObjState($oid);
                if ($sid < 0) { $this->emitRaw("ERROR: Object does not exist.\n"); return; }
                $targetRoom = $this->sidEnclosingRoom($sid);
                if ($targetRoom < 1 || $targetRoom >= count($this->data['rooms'])) {
                    $this->emitRaw("ERROR: Cannot switch player to hidden object.\n"); return;
                }
                $this->curPlayer = $sid;
                if ($targetRoom !== $this->curRoom) {
                    $seq = [];
                    $curRm = $this->data['rooms'][$this->curRoom] ?? null;
                    if ($curRm && $curRm['exitFn'] >= 0) {
                        $seq[] = $this->contFrame('set_ctx', [$this->curRoom, 0]);
                        $seq[] = $this->fnFrame($curRm['exitFn'], false);
                        $seq[] = $this->contFrame('clear_flow');
                    }
                    $seq[] = $this->contFrame('goto_enter', [$targetRoom]);
                    $this->pushSeq($seq);
                    $this->flushActiveLook();
                }
                return;
            }
            case 'player_take': {
                $oid = $this->popObjId();
                if ($oid > 0) {
                    $sid = $this->pickObjState($oid);
                    if ($sid === $this->curPlayer) { $this->emitRaw("ERROR: Cannot take the active player object.\n"); return; }
                    $this->updateInv($oid, 1);
                }
                return;
            }
            case 'player_use': {
                $oid = $this->popObjId();
                if ($oid > 0) {
                    $sid = $this->pickObjState($oid);
                    if ($sid === $this->curPlayer) { $this->emitRaw("ERROR: Cannot consume the active player object.\n"); return; }
                    $sid = $this->updateInv($oid, -1);
                    if ($sid >= 0 && $this->objAmount[$sid] <= 0) { $this->objLoc[$sid] = LOC_HIDDEN; }
                }
                return;
            }
            case 'player_drop': {
                $oid = $this->popObjId();
                if ($oid > 0) {
                    $sid = $this->pickObjState($oid);
                    if ($sid === $this->curPlayer) { $this->emitRaw("ERROR: Cannot drop the active player object.\n"); return; }
                    if ($sid >= 0) {
                        $isShared = $this->mudMode && !empty($this->data['objStateShared'][$sid]);
                        if ($isShared) {
                            if ($this->currentUser === '') { $this->emitRaw("ERROR: You must be logged in to do that.\n"); return; }
                            if ($this->objHolder[$sid] !== '' && $this->objHolder[$sid] !== $this->currentUser) {
                                return;
                            }
                            $this->objLoc[$sid] = $this->curRoom;
                            $this->objHolder[$sid] = '';
                            $this->objAmount[$sid] = 0;
                            $this->markSharedObjDirty($sid);
                        } else {
                            $this->updateInv($oid, -1);
                            $this->objLoc[$sid] = $this->curRoom;
                        }
                    }
                }
                return;
            }
            case 'player_has': {
                $oid = $this->popObjId();
                $found = false;
                if ($oid > 0) {
                    foreach ($this->data['objStateName'] as $sid => $nm) {
                        if ($nm === $oid && $this->sidInInventory($sid, false)) { $found = true; break; }
                    }
                }
                $this->pushBool($found);
                return;
            }
            case 'object_holder': {
                $oid = $this->popObjId();
                $holder = '';
                if ($oid > 0 && $this->mudMode) {
                    $sid = $this->pickObjState($oid);
                    if ($sid >= 0 && !empty($this->data['objStateShared'][$sid]) && $this->objHolder[$sid] !== '') {
                        $holder = $this->objHolder[$sid];
                    }
                }
                $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $holder));
                return;
            }
            case 'player_inventory': {
                $sort = $this->data['objStateSort'];
                for ($i = count($sort) - 1; $i >= 0; $i--) {
                    $sid = $sort[$i];
                    if ($this->isHeldByCurrentPlayer($sid)) { $this->pushVal($this->makeObjValFromSid($sid)); }
                }
                return;
            }
            case 'player_inventory_print': {
                $lines = [];
                foreach ($this->data['objStateSort'] as $sid) {
                    if ($this->isHeldByCurrentPlayer($sid)) {
                        $lbl = $this->data['objStateLabel'][$sid];
                        $lines[] = ($this->objAmount[$sid] > 1) ? ($lbl . ' (x' . $this->objAmount[$sid] . ')') : $lbl;
                    }
                }
                if (count($lines) === 0) {
                    $efn = $this->msgFn('_message_inventory_empty');
                    if ($efn >= 0) { $this->pushSeq([$this->fnFrame($efn), $this->contFrame('clear_flow')]); }
                } else {
                    $hfn = $this->msgFn('_message_inventory_header');
                    if ($hfn >= 0) {
                        $this->pushSeq([$this->fnFrame($hfn), $this->contFrame('clear_flow'), $this->contFrame('emit_raw', [implode("\n", $lines) . "\n"])]);
                    } else {
                        $this->emitRaw(implode("\n", $lines) . "\n");
                    }
                }
                return;
            }
            case 'ambiguous_objects':
                for ($i = count($this->ambigObjs) - 1; $i >= 0; $i--) {
                    $this->pushVal($this->makeObjValFromSid($this->ambigObjs[$i]));
                }
                return;
            case 'object_move': {
                $oid = $this->popObjId();
                $target = $this->popResolved();
                if ($oid <= 0) { return; }
                $sid = $this->pickObjState($oid);
                if ($sid < 0) { return; }
                if ($this->mudMode && !empty($this->data['objStateShared'][$sid]) && $this->currentUser === '') {
                    $this->emitRaw("ERROR: You must be logged in to do that.\n"); return;
                }
                if ($target['ty'] === TY_ROOM && ($target['id'] === LOC_HIDDEN || ($target['id'] >= 1 && $target['id'] < count($this->data['rooms'])))) {
                    if ($sid === $this->curPlayer && $target['id'] === LOC_HIDDEN) {
                        $this->emitRaw("ERROR: Cannot move active player to #_hidden.\n"); return;
                    }
                    $this->objLoc[$sid] = (int)$target['id']; $this->objHolder[$sid] = ''; $this->objAmount[$sid] = 0;
                    $this->markSharedObjDirty($sid);
                    if ($sid === $this->curPlayer && (int)$target['id'] !== $this->curRoom) {
                        $seq = [];
                        $curRm = $this->data['rooms'][$this->curRoom] ?? null;
                        if ($curRm && $curRm['exitFn'] >= 0) {
                            $seq[] = $this->contFrame('set_ctx', [$this->curRoom, 0]);
                            $seq[] = $this->fnFrame($curRm['exitFn'], false);
                            $seq[] = $this->contFrame('clear_flow');
                        }
                        $seq[] = $this->contFrame('goto_enter', [(int)$target['id']]);
                        $this->pushSeq($seq);
                        $this->flushActiveLook();
                    }
                    return;
                }
                if ($target['ty'] === TY_OBJ && $target['id'] > 0) {
                    $psid = $this->pickObjState((int)$target['id']);
                    if ($psid < 0) { return; }
                    if ($psid === $this->curPlayer) {
                        if ($sid === $this->curPlayer) { $this->emitRaw("ERROR: Cannot move object into itself.\n"); return; }
                        $this->updateInv($oid, 1); return;
                    }
                    if ($sid === $psid || $this->sidIsInside($psid, -3 - $sid)) {
                        $this->emitRaw("ERROR: Cannot move object into its own descendant.\n"); return;
                    }
                    $this->objLoc[$sid] = -3 - $psid; $this->objHolder[$sid] = ''; $this->objAmount[$sid] = 0;
                    $this->markSharedObjDirty($sid);
                    if ($sid === $this->curPlayer) {
                        $nr = $this->sidEnclosingRoom($sid);
                        if ($nr >= 1 && $nr < count($this->data['rooms']) && $nr !== $this->curRoom) {
                            $seq = [];
                            $curRm = $this->data['rooms'][$this->curRoom] ?? null;
                            if ($curRm && $curRm['exitFn'] >= 0) {
                                $seq[] = $this->contFrame('set_ctx', [$this->curRoom, 0]);
                                $seq[] = $this->fnFrame($curRm['exitFn'], false);
                                $seq[] = $this->contFrame('clear_flow');
                            }
                            $seq[] = $this->contFrame('goto_enter', [$nr]);
                            $this->pushSeq($seq);
                            $this->flushActiveLook();
                        }
                    }
                    return;
                }
                $this->emitRaw("ERROR: Expected Room or Object.\n"); return;
            }
            case 'object_hide': {
                $oid = $this->popObjId();
                if ($oid > 0) {
                    $sid = $this->pickObjState($oid);
                    if ($sid === $this->curPlayer) { $this->emitRaw("ERROR: Cannot hide the active player object.\n"); return; }
                    if ($sid >= 0) {
                        if ($this->mudMode && !empty($this->data['objStateShared'][$sid]) && $this->currentUser === '') {
                            $this->emitRaw("ERROR: You must be logged in to do that.\n"); return;
                        }
                        $this->objLoc[$sid] = LOC_HIDDEN; $this->objHolder[$sid] = ''; $this->objAmount[$sid] = 0;
                        $this->markSharedObjDirty($sid);
                    }
                }
                return;
            }
            case 'object_show': {
                $oid = $this->popObjId();
                if ($oid > 0) {
                    $sid = $this->pickObjState($oid);
                    if ($sid >= 0) {
                        if ($this->mudMode && !empty($this->data['objStateShared'][$sid]) && $this->currentUser === '') {
                            $this->emitRaw("ERROR: You must be logged in to do that.\n"); return;
                        }
                        $this->objLoc[$sid] = $this->curRoom; $this->objHolder[$sid] = ''; $this->objAmount[$sid] = 0;
                        $this->markSharedObjDirty($sid);
                    }
                }
                return;
            }
            case 'object_parent': {
                $oid = $this->popObjId();
                if ($oid <= 0) { $this->pushVal($this->makeVal(TY_ROOM, 0.0, LOC_HIDDEN, '#_hidden')); return; }
                $sid = $this->pickObjState($oid);
                $this->pushVal($this->parentCodeToVal($this->effectiveParent($sid), $sid)); return;
            }
            case 'object_inside': {
                $oid = $this->popObjId();
                $anc = $this->popResolved();
                if ($oid <= 0) { $this->pushBool(false); return; }
                $csid = $this->pickObjState($oid);
                if ($csid < 0) { $this->pushBool(false); return; }
                $ancLoc = 0;
                if ($anc['ty'] === TY_ROOM && ($anc['id'] === LOC_HIDDEN || ($anc['id'] >= 1 && $anc['id'] < count($this->data['rooms'])))) { $ancLoc = (int)$anc['id']; }
                elseif ($anc['ty'] === TY_OBJ && $anc['id'] > 0) {
                    $psid = $this->pickObjState((int)$anc['id']);
                    if ($psid < 0) { $this->pushBool(false); return; }
                    $ancLoc = -3 - $psid;
                } else { $this->pushBool(false); return; }
                $this->pushBool($this->sidIsInside($csid, $ancLoc)); return;
            }
            case 'object_count': {
                $oid = $this->popObjId();
                if ($oid <= 0) { $this->pushNum(0.0); return; }
                $psid = $this->pickObjState($oid);
                if ($psid < 0) { $this->pushNum(0.0); return; }
                $tgt = -3 - $psid; $cnt = 0;
                for ($i = 0; $i < count($this->objLoc); $i++) { if ($this->effectiveParent($i) === $tgt) { $cnt++; } }
                $this->pushNum((float)$cnt); return;
            }
            case 'object_children': {
                $oid = $this->popObjId();
                if ($oid <= 0) { return; }
                $psid = $this->pickObjState($oid);
                if ($psid < 0) { return; }
                $tgt = -3 - $psid; $sort = $this->data['objStateSort'];
                for ($i = count($sort) - 1; $i >= 0; $i--) {
                    if ($this->effectiveParent($sort[$i]) === $tgt) { $this->pushVal($this->makeObjValFromSid($sort[$i])); }
                }
                return;
            }
            case 'object_children_print': {
                $oid = $this->popObjId();
                if ($oid <= 0) { return; }
                $psid = $this->pickObjState($oid);
                if ($psid < 0) { return; }
                $tgt = -3 - $psid; $lines = [];
                foreach ($this->data['objStateSort'] as $sid) {
                    if ($this->effectiveParent($sid) === $tgt) {
                        $lbl = $this->data['objStateLabel'][$sid];
                        $lines[] = ($this->objAmount[$sid] > 1) ? ($lbl . ' (x' . $this->objAmount[$sid] . ')') : $lbl;
                    }
                }
                if (count($lines) > 0) { $this->emitRaw(implode("\n", $lines) . "\n"); }
                else {
                    $fn = $this->msgFn('_message_contents_empty');
                    if ($fn >= 0) { $this->pushSeq([$this->fnFrame($fn), $this->contFrame('clear_flow')]); }
                }
                return;
            }
            case 'object_moved': {
                $v = $this->popResolved();
                if ($v['ty'] !== TY_OBJ || $v['id'] <= 0) { $this->emitRaw("ERROR: Expected Object.\n"); return; }
                $sid = $this->pickObjState((int)$v['id']);
                if ($sid < 0 || $this->findObjByScope($this->data['objStateRoom'][$sid], $this->data['objStateName'][$sid]) < 0) {
                    $this->emitRaw("ERROR: File for object [" . $v['str'] . "] does not exist.\n"); return;
                }
                $this->pushBool($this->objectMovedSid($sid)); return;
            }
            case 'object_describe': {
                $v = $this->popResolved();
                if ($v['ty'] !== TY_OBJ || $v['id'] <= 0) { $this->emitRaw("ERROR: Expected Object.\n"); return; }
                $sid = $this->pickObjState((int)$v['id']);
                if ($sid < 0 || $this->findObjByScope($this->data['objStateRoom'][$sid], $this->data['objStateName'][$sid]) < 0) {
                    $this->emitRaw("ERROR: File for object [" . $v['str'] . "] does not exist.\n"); return;
                }
                $this->pushSeq([$this->contFrame('desc_obj_start', [$sid, 0])]); return;
            }
            case 'objects_here': {
                if ($this->curRoom <= 0) { return; }
                $sort = $this->data['objStateSort'];
                for ($i = count($sort) - 1; $i >= 0; $i--) {
                    if ($sort[$i] === $this->curPlayer) { continue; }
                    if ($this->effectiveParent($sort[$i]) === $this->curRoom) { $this->pushVal($this->makeObjValFromSid($sort[$i])); }
                }
                return;
            }
            case 'room_name': {
                $v = $this->popResolved();
                if ($v['ty'] === TY_ROOM && $v['id'] >= 1 && $v['id'] < count($this->data['rooms'])) {
                    $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $this->data['rooms'][$v['id']]['label'] ?? '')); return;
                }
                if ($v['ty'] === TY_STR) {
                    $rn = strtolower(ltrim((string)$v['str'], '#'));
                    if (isset($this->roomNameToId[$rn])) {
                        $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $this->data['rooms'][$this->roomNameToId[$rn]]['label'] ?? '')); return;
                    }
                }
                $this->pushVal($this->makeVal(TY_STR, 0.0, 0, '')); return;
            }
            case 'object_name': {
                $v = $this->popResolved();
                if ($v['ty'] !== TY_OBJ || $v['id'] <= 0) { $this->pushVal($this->makeVal(TY_STR, 0.0, 0, '')); return; }
                $sid = $this->pickObjState((int)$v['id']);
                $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $sid >= 0 ? $this->data['objStateLabel'][$sid] : '')); return;
            }
            case 'current_room_name':
                $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $this->data['rooms'][$this->curRoom]['label'] ?? '')); return;
            case 'current_object_name': {
                if ($this->ctxObj === 0) { $this->pushVal($this->makeVal(TY_STR, 0.0, 0, '')); return; }
                $sid = $this->ctxObjStateId();
                $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $sid >= 0 ? $this->data['objStateLabel'][$sid] : '')); return;
            }
            case 'set': {
                $key = $this->popRaw(); $val = $this->popResolved();
                if ($key['ty'] === TY_VARREF) { $this->writePersistSlot((int)$key['id'], $val); }
                elseif ($key['ty'] === TY_TEMP_VARREF && $key['id'] >= 0 && $key['id'] < count($this->tempVars)) { $this->tempVars[$key['id']] = $val; }
                elseif ($key['ty'] === TY_DYN_VARREF) { $this->writeDynVar((int)$key['id'], $val); }
                elseif ($key['ty'] === TY_OBJ_VARREF) { $this->writeObjVar((int)$key['id'], $val); }
                elseif ($key['ty'] === TY_SYSVAR) { $this->emitRaw("ERROR: System variable is read-only.\n"); }
                else { $this->emitRaw("ERROR: Expected Variable.\n"); }
                return;
            }
            case 'get': $this->pushVal($this->popResolved()); return;
            case 'unset': {
                $key = $this->popRaw();
                if ($key['ty'] === TY_VARREF) { $this->writePersistSlot((int)$key['id'], $this->persistInitVal((int)$key['id'])); }
                elseif ($key['ty'] === TY_TEMP_VARREF && $key['id'] >= 0 && $key['id'] < count($this->tempVars)) { $this->tempVars[$key['id']] = $this->makeVal(TY_UNSET); }
                elseif ($key['ty'] === TY_DYN_VARREF) { $this->unsetDynVar((int)$key['id']); }
                elseif ($key['ty'] === TY_OBJ_VARREF) {
                    if (isset($this->data['objVarRefs'][$key['id']])) {
                        [$on, $vn] = $this->data['objVarRefs'][$key['id']];
                        if ($this->ctxRoom !== 0 && $this->findObjByScope($this->ctxRoom, $on) >= 0) { $this->unsetScoped($this->ctxRoom, $on, $vn); }
                        else { $this->unsetScoped(0, $on, $vn); }
                    }
                } elseif ($key['ty'] === TY_SYSVAR) { $this->emitRaw("ERROR: System variable is read-only.\n"); }
                else { $this->emitRaw("ERROR: Expected Variable.\n"); }
                return;
            }
            case 'exists': {
                $v = $this->popRaw();
                $exists = false;
                if ($v['ty'] === TY_WORDREF) { $exists = $v['id'] > 0; }
                elseif ($v['ty'] === TY_STR) { $exists = $this->existsFromString((string)$v['str']); }
                else {
                    $r = $this->resolveVal($v);
                    if ($v['ty'] === TY_TEMP_VARREF && $r['ty'] === TY_WORDREF) { $exists = $r['id'] > 0; }
                    elseif ($r['ty'] === TY_STR) { $exists = $this->existsFromString((string)$r['str']); }
                    elseif ($r['ty'] === TY_OBJ) {
                        foreach ($this->data['objs'] as $o) { if ($o[0] === $r['id']) { $exists = true; break; } }
                    } else { $exists = ($r['ty'] !== TY_ERROR); }
                }
                $this->pushBool($exists); return;
            }
            case 'call': {
                $v = $this->popResolved();
                if ($v['ty'] !== TY_WORDREF || $v['id'] < 1 || $v['id'] >= count($this->data['wordDispatches'])) {
                    $this->emitRaw("ERROR: Invalid word reference.\n"); return;
                }
                $this->pushDispatchCall((int)$v['id']); return;
            }
            case 'word_of': {
                $target = $this->popResolved(); $wref = $this->popResolved();
                $nameId = 0; $did = 0;
                if ($wref['ty'] === TY_WORDREF) {
                    if ($wref['id'] >= 1 && $wref['id'] < count($this->data['wordDispatches'])) { $nameId = $this->data['wordDispatches'][$wref['id']][4]; }
                    elseif ($wref['id'] < 0) { $nameId = -$wref['id']; }
                }
                if ($nameId > 0) {
                    if ($target['ty'] === TY_OBJ && $target['id'] > 0) { $did = $this->findDispatchForObj($this->curRoom, (int)$target['id'], $nameId); }
                    elseif ($target['ty'] === TY_ROOM && $target['id'] >= 1 && $target['id'] < count($this->data['rooms'])) { $did = $this->findDispatchForRoom((int)$target['id'], $nameId); }
                }
                $this->pushVal($did > 0 ? $this->makeVal(TY_WORDREF, 0.0, $did) : $this->makeVal(TY_STR, 0.0, 0, ''));
                return;
            }
            case 'input':
            case 'input_word':
            case 'input_password':
                if ($w === 'input_password' && !IF_STRIP_PROTOCOL) { $this->emitRaw("<# password_mode #>\n"); }
                $this->printPrompt();
                $this->waitState = ['kind' => $w];
                return;
            case 'input_number':
            case 'input_float': {
                $isFloat = ($w === 'input_float');
                $minv = -1e15; $maxv = 1e15;
                if (count($this->stack) - $this->stackBase() >= 2) {
                    $maxv = $this->popNum(); $minv = $this->popNum();
                    if ($minv > $maxv) { [$minv, $maxv] = [$maxv, $minv]; }
                }
                $this->printPrompt();
                $this->waitState = ['kind' => $w, 'isFloat' => $isFloat, 'minv' => $minv, 'maxv' => $maxv];
                return;
            }
        }
    }

    private function existsFromString(string $s): bool {
        if ($s === '') { return false; }
        if ($s[0] === '$') {
            $nm = str_starts_with($s, '$$') ? substr($s, 2) : substr($s, 1);
            $vid = array_search($nm, $this->data['varNames'], true);
            if ($vid === false) { return false; }
            return $this->resolveDynVar((int)$vid)['ty'] !== TY_ERROR;
        }
        if ($s[0] === '#') {
            $dp = strpos($s, '$');
            if ($dp === false) { return isset($this->roomNameToId[strtolower(substr($s, 1))]); }
            $path = substr($s, 0, $dp); $vnm = substr($s, $dp + 1);
            $vid = array_search($vnm, $this->data['varNames'], true);
            if ($vid === false) { return false; }
            $ap = strpos($path, '@');
            if ($ap !== false) {
                $rid = $this->roomNameToId[strtolower(substr($path, 1, $ap - 1))] ?? 0;
                $oid = array_search(substr($path, $ap + 1), $this->data['objNames'], true);
                if ($rid === 0 || $oid === false) { return false; }
                return $this->readObjVar($rid, (int)$oid, (int)$vid) !== null || $this->readObjVar(0, (int)$oid, (int)$vid) !== null;
            }
            $rid = $this->roomNameToId[strtolower(substr($path, 1))] ?? 0;
            return $rid > 0 && $this->readScoped($rid, 0, (int)$vid) !== null;
        }
        if ($s[0] === '@') {
            $dp = strpos($s, '$');
            if ($dp === false) { return in_array(substr($s, 1), $this->data['objStateDisp'], true); }
            $onm = substr($s, 1, $dp - 1); $vnm = substr($s, $dp + 1);
            $oid = array_search($onm, $this->data['objNames'], true);
            $vid = array_search($vnm, $this->data['varNames'], true);
            if ($oid === false || $vid === false) { return false; }
            return $this->readObjVar($this->ctxRoom, (int)$oid, (int)$vid) !== null || $this->readObjVar(0, (int)$oid, (int)$vid) !== null;
        }
        return false;
    }

    /* ---------- Tokenizer & Command Dispatch ---------- */
    private function isIgnoredTok(int $t): bool {
        if (empty($this->data['hasIgnore'])) { return false; }
        $wid = $this->inpWordId[$t];
        return $wid !== 0 && !empty($this->data['wordIgnore'][$wid]);
    }

    private function isInputSep(string $s, int $idx): bool {
        $ch = $s[$idx];
        if ($ch === '.') {
            $prevD = $idx > 0 && ctype_digit($s[$idx - 1]);
            $nextD = $idx + 1 < strlen($s) && ctype_digit($s[$idx + 1]);
            return !($prevD && $nextD);
        }
        return $ch === ',' || $ch === '!' || $ch === '?' || $ch === ';' || $ch === ':';
    }

    private function applyPhraseAliases(): void {
        $phrases = $this->data['phraseAliases'] ?? [];
        $splits = $this->data['splitAliases'] ?? [];
        if (count($this->inpTokens) === 0 || (count($phrases) === 0 && count($splits) === 0)) { return; }
        if (count($phrases) > 0) {
            $ot = []; $ow = []; $ono = []; $onv = []; $ou = [];
            $i = 0; $n = count($this->inpTokens);
            while ($i < $n && count($ot) < 32) {
                $matched = false;
                if ($this->inpTokens[$i][0] !== '"') {
                    foreach ($phrases as $pa) {
                        $plen = count($pa['pat']);
                        if ($i + $plen > $n) { continue; }
                        $ok = true;
                        for ($m = 0; $m < $plen; $m++) {
                            if ($this->inpTokens[$i + $m][0] === '"' || $this->inpWordId[$i + $m] !== $pa['pat'][$m]) { $ok = false; break; }
                        }
                        if ($ok) {
                            foreach ($pa['canon'] as $cwid) {
                                if (count($ot) >= 32) { break; }
                                $ot[] = $this->data['words'][$cwid]; $ow[] = $cwid; $ono[] = false; $onv[] = 0.0; $ou[] = false;
                            }
                            $i += $plen; $matched = true; break;
                        }
                    }
                }
                if (!$matched) {
                    $ot[] = $this->inpTokens[$i]; $ow[] = $this->inpWordId[$i]; $ono[] = $this->inpNumOk[$i]; $onv[] = $this->inpNumVal[$i]; $ou[] = false;
                    $i++;
                }
            }
            $this->inpTokens = $ot; $this->inpWordId = $ow; $this->inpNumOk = $ono; $this->inpNumVal = $onv; $this->inpUsed = $ou;
        }
        foreach ($splits as $sp) {
            $i = 0;
            while ($i + 1 < count($this->inpTokens)) {
                if ($this->inpTokens[$i][0] === '"' || $this->inpWordId[$i] !== $sp['first']) { $i++; continue; }
                $matchJ = -1;
                for ($j = count($this->inpTokens) - 1; $j > $i; $j--) {
                    if ($this->inpTokens[$j][0] !== '"' && $this->inpWordId[$j] === $sp['last']) { $matchJ = $j; break; }
                }
                if ($matchJ < 0) { $i++; continue; }
                $st = []; $sw = []; $sno = []; $snv = []; $su = [];
                $pushIdx = function(int $idx) use (&$st, &$sw, &$sno, &$snv, &$su) {
                    if (count($st) >= 32) { return; }
                    $st[] = $this->inpTokens[$idx]; $sw[] = $this->inpWordId[$idx];
                    $sno[] = $this->inpNumOk[$idx]; $snv[] = $this->inpNumVal[$idx]; $su[] = false;
                };
                for ($m = 0; $m < $i; $m++) { $pushIdx($m); }
                foreach ($sp['canon'] as $cwid) {
                    if (count($st) >= 32) { break; }
                    $st[] = $this->data['words'][$cwid]; $sw[] = $cwid; $sno[] = false; $snv[] = 0.0; $su[] = false;
                }
                for ($m = $i + 1; $m < $matchJ; $m++) { $pushIdx($m); }
                for ($m = $matchJ + 1; $m < count($this->inpTokens); $m++) { $pushIdx($m); }
                $this->inpTokens = $st; $this->inpWordId = $sw; $this->inpNumOk = $sno; $this->inpNumVal = $snv; $this->inpUsed = $su;
                $i += count($sp['canon']);
            }
        }
    }

    private function tokenizeLine(string $line): void {
        $lowered = if_lower($line);
        $this->inpTokens = []; $this->inpWordId = []; $this->inpNumOk = []; $this->inpNumVal = []; $this->inpUsed = [];
        $pos = 0; $len = strlen($lowered);
        while ($pos < $len && count($this->inpTokens) < 32) {
            while ($pos < $len && (ctype_space($lowered[$pos]) || $this->isInputSep($lowered, $pos))) { $pos++; }
            if ($pos >= $len) { break; }
            $start = $pos;
            if ($lowered[$pos] === '"') {
                $pos++;
                while ($pos < $len && $lowered[$pos] !== '"') {
                    if ($lowered[$pos] === '\\' && $pos + 1 < $len) { $pos++; }
                    $pos++;
                }
                if ($pos < $len && $lowered[$pos] === '"') { $pos++; }
            } else {
                while ($pos < $len && !ctype_space($lowered[$pos]) && !$this->isInputSep($lowered, $pos)) { $pos++; }
            }
            $tok = substr($lowered, $start, $pos - $start);
            $this->inpTokens[] = $tok;
            $this->inpWordId[] = $this->wordIdMap[$tok] ?? 0;
            [$ok, $nv] = if_parse_double_strict($tok);
            $this->inpNumOk[] = $ok;
            $this->inpNumVal[] = $nv;
            $this->inpUsed[] = false;
        }
        $this->applyPhraseAliases();
    }

    private function clearCmdVars(): void { $this->cmdVarSet = array_fill(0, $this->data['varNameCount'], false); }
    private function resetUsed(): void { $this->inpUsed = array_fill(0, count($this->inpTokens), false); }
    private function setTempStr(int $slot, string $s): void {
        if ($slot >= 0 && $slot < count($this->tempVars)) { $this->tempVars[$slot] = $this->makeVal(TY_STR, 0.0, 0, $s); }
    }

    private function scoreObjOnTokensEx(int $oid, array $baseUsed): array {
        $obj = $this->data['objs'][$oid];
        $localUsed = $baseUsed;
        $exact = 0; $n = count($this->inpTokens);
        $mandStart = $obj[6]; $mandCount = $obj[7]; $optStart = $obj[8]; $optCount = $obj[9];
        if ($mandCount === 0) {
            $twid = $obj[1]; $canon = $this->data['wordCanon'][$twid]; $ok = false;
            for ($t = 0; $t < $n; $t++) { if (!$localUsed[$t] && $this->inpWordId[$t] === $twid && $twid !== 0) { $ok = true; $exact++; break; } }
            if (!$ok) {
                for ($t = 0; $t < $n; $t++) { if (!$localUsed[$t] && $this->inpWordId[$t] !== 0 && $this->data['wordCanon'][$this->inpWordId[$t]] === $canon) { $ok = true; break; } }
            }
            if (!$ok) { return [0, 0]; }
            $score = 10;
        } else {
            for ($j = 0; $j < $mandCount; $j++) {
                $twid = $this->data['wordIdList'][$mandStart + $j]; $canon = $this->data['wordCanon'][$twid]; $ok = false;
                for ($t = 0; $t < $n; $t++) { if (!$localUsed[$t] && $this->inpWordId[$t] === $twid && $twid !== 0) { $localUsed[$t] = true; $ok = true; $exact++; break; } }
                if (!$ok) {
                    for ($t = 0; $t < $n; $t++) { if (!$localUsed[$t] && $this->inpWordId[$t] !== 0 && $this->data['wordCanon'][$this->inpWordId[$t]] === $canon) { $localUsed[$t] = true; $ok = true; break; } }
                }
                if (!$ok) { return [0, 0]; }
            }
            $score = 10 + $mandCount;
        }
        for ($j = 0; $j < $optCount; $j++) {
            $twid = $this->data['wordIdList'][$optStart + $j]; $canon = $this->data['wordCanon'][$twid]; $ok = false;
            for ($t = 0; $t < $n; $t++) { if (!$localUsed[$t] && $this->inpWordId[$t] === $twid && $twid !== 0) { $localUsed[$t] = true; $ok = true; $exact++; break; } }
            if (!$ok) {
                for ($t = 0; $t < $n; $t++) { if (!$localUsed[$t] && $this->inpWordId[$t] !== 0 && $this->data['wordCanon'][$this->inpWordId[$t]] === $canon) { $localUsed[$t] = true; $ok = true; break; } }
            }
            $score += $ok ? 5 : -1;
        }
        return $score > 0 ? [$score, $exact] : [0, 0];
    }

    private function earliestObjPos(int $oid, array $baseUsed): int {
        $obj = $this->data['objs'][$oid]; $n = count($this->inpTokens); $earliest = $n;
        $mandStart = $obj[6]; $mandCount = $obj[7]; $optStart = $obj[8]; $optCount = $obj[9];
        $checkCanon = function(int $canon) use ($n, $baseUsed, &$earliest) {
            for ($t = 0; $t < $n; $t++) {
                if (!$baseUsed[$t] && $this->inpWordId[$t] !== 0 && $this->data['wordCanon'][$this->inpWordId[$t]] === $canon) {
                    if ($t < $earliest) { $earliest = $t; }
                    break;
                }
            }
        };
        if ($mandCount === 0) { $checkCanon($this->data['wordCanon'][$obj[1]]); }
        else { for ($j = 0; $j < $mandCount; $j++) { $checkCanon($this->data['wordCanon'][$this->data['wordIdList'][$mandStart + $j]]); } }
        for ($j = 0; $j < $optCount; $j++) { $checkCanon($this->data['wordCanon'][$this->data['wordIdList'][$optStart + $j]]); }
        return $earliest;
    }

    private function consumeObjWords(int $oid): void {
        $obj = $this->data['objs'][$oid]; $n = count($this->inpTokens);
        $mandStart = $obj[6]; $mandCount = $obj[7]; $optStart = $obj[8]; $optCount = $obj[9];
        $consume = function(int $canon) use ($n) {
            for ($t = 0; $t < $n; $t++) {
                if (!$this->inpUsed[$t] && $this->inpWordId[$t] !== 0 && $this->data['wordCanon'][$this->inpWordId[$t]] === $canon) {
                    $this->inpUsed[$t] = true; break;
                }
            }
        };
        if ($mandCount === 0) { $consume($this->data['wordCanon'][$obj[1]]); }
        else { for ($j = 0; $j < $mandCount; $j++) { $consume($this->data['wordCanon'][$this->data['wordIdList'][$mandStart + $j]]); } }
        for ($j = 0; $j < $optCount; $j++) { $consume($this->data['wordCanon'][$this->data['wordIdList'][$optStart + $j]]); }
    }

    private function inCurRoomList(int $oid): bool {
        if ($this->curRoom < 1 || $this->curRoom >= count($this->data['rooms'])) { return false; }
        $rm = $this->data['rooms'][$this->curRoom];
        for ($j = 0; $j < $rm['objCount']; $j++) {
            if ($this->data['roomObjList'][$rm['objStart'] + $j] === $oid) { return true; }
        }
        return false;
    }

    private function isObjCurrentlyAccessible(int $oid): bool {
        $obj = $this->data['objs'][$oid];
        $imp = $this->inCurRoomList($oid) ? $this->curRoom : LOC_HIDDEN;
        if (!$this->sidInScope($obj[2], $imp)) { return false; }
        if ($obj[4] >= 0 && !$this->evalSyncBool($obj[4], true)) { return false; }
        return true;
    }

    private function matchCmdPooledEx(int $cmdIdx): array {
        $cmd = $this->data['cmds'][$cmdIdx];
        $patStart = $cmd[0]; $patLen = $cmd[1]; $n = count($this->inpTokens);
        $this->clearCmdVars();
        $exact = 0; $matchPos = [];
        for ($p = 0; $p < $patLen; $p++) {
            [$kind, $val] = $this->data['patterns'][$patStart + $p];
            if ($kind === 4) { continue; }
            $matched = false;
            if ($kind === 3) {
                $bestScore = 0; $bestPos = $n + 1; $bestOid = -1;
                foreach ($this->data['objs'] as $oid => $o) {
                    if (!$this->isObjCurrentlyAccessible($oid)) { continue; }
                    [$sc, $oex] = $this->scoreObjOnTokensEx($oid, $this->inpUsed);
                    if ($sc > 0) {
                        $tot = $sc * 64 + $oex * 2;
                        $pos = $this->earliestObjPos($oid, $this->inpUsed);
                        if ($tot > $bestScore || ($tot === $bestScore && $pos < $bestPos)) {
                            $bestScore = $tot; $bestPos = $pos; $bestOid = $oid;
                        }
                    }
                }
                if ($bestOid >= 0) {
                    $this->consumeObjWords($bestOid);
                    $bo = $this->data['objs'][$bestOid];
                    $this->cmdVars[$val] = $this->makeVal(TY_OBJ, 0.0, $bo[0], '@' . $this->data['objStateDisp'][$bo[2]]);
                    $this->cmdVarSet[$val] = true;
                    $matchPos[] = $bestPos; $matched = true;
                }
            } elseif ($kind === 1) {
                for ($t = 0; $t < $n; $t++) {
                    if (!$this->inpUsed[$t] && !($this->data['hasIgnore'] && $this->isIgnoredTok($t))) {
                        $this->inpUsed[$t] = true;
                        $this->cmdVars[$val] = $this->makeVal(TY_STR, 0.0, 0, $this->inpTokens[$t]);
                        $this->cmdVarSet[$val] = true;
                        $matchPos[] = $t; $matched = true; break;
                    }
                }
            } elseif ($kind === 2) {
                for ($t = 0; $t < $n; $t++) {
                    if (!$this->inpUsed[$t] && $this->inpNumOk[$t]) {
                        $this->inpUsed[$t] = true;
                        $this->cmdVars[$val] = $this->makeVal(TY_NUM, (float)$this->inpNumVal[$t]);
                        $this->cmdVarSet[$val] = true;
                        $matchPos[] = $t; $matched = true; break;
                    }
                }
            } else {
                for ($t = 0; $t < $n; $t++) {
                    if (!$this->inpUsed[$t] && $this->inpWordId[$t] === $val) {
                        $this->inpUsed[$t] = true; $exact++; $matchPos[] = $t; $matched = true; break;
                    }
                }
                if (!$matched) {
                    $canon = $this->data['wordCanon'][$val];
                    for ($t = 0; $t < $n; $t++) {
                        if (!$this->inpUsed[$t] && $this->inpWordId[$t] !== 0 && $this->data['wordCanon'][$this->inpWordId[$t]] === $canon) {
                            $this->inpUsed[$t] = true; $matchPos[] = $t; $matched = true; break;
                        }
                    }
                }
            }
            if (!$matched) { $this->clearCmdVars(); return [false, 0, 0]; }
        }
        for ($p = 0; $p < $patLen; $p++) {
            [$kind, $val] = $this->data['patterns'][$patStart + $p];
            if ($kind === 4) {
                $parts = []; $started = false;
                for ($t = 0; $t < $n; $t++) {
                    if (!$this->inpUsed[$t]) {
                        if ($this->data['hasIgnore'] && !$started && $this->isIgnoredTok($t)) { continue; }
                        $started = true;
                        $parts[] = $this->inpTokens[$t];
                        $this->inpUsed[$t] = true;
                    }
                }
                if (count($parts) === 0) { $this->clearCmdVars(); return [false, 0, 0]; }
                $this->cmdVars[$val] = $this->makeVal(TY_STR, 0.0, 0, implode(' ', $parts));
                $this->cmdVarSet[$val] = true;
            }
        }
        if ($this->data['hasIgnore']) {
            for ($t = 0; $t < $n; $t++) {
                if (!$this->inpUsed[$t] && !$this->isIgnoredTok($t)) { $this->clearCmdVars(); return [false, 0, 0]; }
            }
        }
        $inOrder = 0;
        if (count($matchPos) >= 2) {
            $inOrder = 1;
            for ($k = 1; $k < count($matchPos); $k++) { if ($matchPos[$k] <= $matchPos[$k - 1]) { $inOrder = 0; break; } }
        }
        return [true, $exact, $inOrder];
    }

    private function runDiagMsg(string $msgKey, int $roomCtx, int $objCtx): void {
        $fn = $this->msgFn($msgKey);
        $this->pushSeq([
            $this->cbFrame('_before_unknown_command'),
            $this->contFrame('clear_flow'),
            $this->contFrame('set_ctx', [$roomCtx, $objCtx]),
            $fn >= 0 ? $this->fnFrame($fn) : null,
            $this->contFrame('clear_flow'),
            $this->cbFrame('_after_unknown_command'),
        ]);
    }

    private function runKnownCmd(int $bodyFn, int $roomCtx, int $objCtx, bool $clearVars): void {
        $this->pushSeq([
            $this->contFrame('set_ctx', [$roomCtx, $objCtx]),
            $this->cbFrame('_before_known_command'),
            $this->contFrame('clear_flow'),
            $bodyFn >= 0 ? $this->fnFrame($bodyFn) : null,
            $this->contFrame($clearVars ? 'clear_cmd_vars' : 'clear_flow'),
            $this->cbFrame('_after_known_command'),
        ]);
    }

    private function tryObjChain(int $oid, int $osc, int $oex, int &$bestScore, int &$bestCmd, int &$bestObj, array &$ambigSids): void {
        $cur = $oid; $depth = 0; $targetSid = $this->data['objs'][$oid][2];
        while ($cur >= 0 && $depth < 16) {
            $co = $this->data['objs'][$cur];
            $matchedAny = false;
            $savedRoom = $this->ctxRoom; $savedObj = $this->ctxObj;
            $this->resetUsed(); $this->consumeObjWords($oid); $savedUsed = $this->inpUsed;
            for ($i = 0; $i < $co[11]; $i++) {
                $cidx = $co[10] + $i; $cm = $this->data['cmds'][$cidx];
                if ($cm[2] >= 0) {
                    $this->ctxRoom = $this->data['objs'][$oid][12] !== 0 ? $this->data['objs'][$oid][12] : $this->curRoom;
                    $this->ctxObj = $this->data['objs'][$oid][0];
                    $ok = $this->evalSyncBool($cm[2], true);
                    $this->ctxRoom = $savedRoom; $this->ctxObj = $savedObj;
                    if (!$ok) { continue; }
                }
                $this->inpUsed = $savedUsed;
                [$ok, $cex, $cord] = $this->matchCmdPooledEx($cidx);
                if ($ok) {
                    $sc = ($cm[1] + 1 + $osc) * 64 + ($cex + $oex) * 2 + $cord;
                    $matchedAny = true;
                    if ($sc > $bestScore) {
                        $bestScore = $sc; $bestCmd = $cidx; $bestObj = $oid; $ambigSids = [$targetSid];
                    } elseif ($sc === $bestScore && !in_array($targetSid, $ambigSids, true)) {
                        $ambigSids[] = $targetSid;
                    }
                }
            }
            if ($matchedAny) { break; }
            $cur = $co[5]; $depth++;
        }
    }

    private function tryFocusMatch(): bool {
        $foid = $this->focusObj;
        if (count($this->inpTokens) === 0 || $foid < 0 || $foid >= count($this->data['objs'])) { return false; }
        if (!$this->isObjCurrentlyAccessible($foid)) { $this->focusObj = -1; return false; }
        $fo = $this->data['objs'][$foid]; $fsid = $fo[2]; $fparent = $fo[5];
        if ($fparent >= 0 && $fparent !== $this->data['implicitParentId']) {
            foreach ($this->data['objs'] as $i => $o) {
                if ($o[2] === $fsid) { continue; }
                if ($o[5] === $fparent && $this->isObjCurrentlyAccessible($i)) {
                    $this->resetUsed();
                    [$sc] = $this->scoreObjOnTokensEx($i, $this->inpUsed);
                    if ($sc > 0) { return false; }
                }
            }
        }
        $cur = $foid; $depth = 0; $bestScore = 0; $bestCmd = -1;
        while ($cur >= 0 && $depth < 16) {
            $co = $this->data['objs'][$cur]; $matchedAny = false;
            $savedRoom = $this->ctxRoom; $savedObj = $this->ctxObj;
            for ($i = 0; $i < $co[11]; $i++) {
                $cidx = $co[10] + $i; $cm = $this->data['cmds'][$cidx];
                if ($cm[1] < 2) { continue; }
                if ($cm[2] >= 0) {
                    $this->ctxRoom = $fo[12] !== 0 ? $fo[12] : $this->curRoom; $this->ctxObj = $fo[0];
                    $ok = $this->evalSyncBool($cm[2], true);
                    $this->ctxRoom = $savedRoom; $this->ctxObj = $savedObj;
                    if (!$ok) { continue; }
                }
                $this->resetUsed();
                [$ok, $cex, $cord] = $this->matchCmdPooledEx($cidx);
                if ($ok) {
                    $sc = ($cm[1] + 2) * 64 + $cex * 2 + $cord; $matchedAny = true;
                    if ($sc > $bestScore) { $bestScore = $sc; $bestCmd = $cidx; }
                }
            }
            if ($matchedAny) { break; }
            $cur = $co[5]; $depth++;
        }
        if ($bestCmd < 0) { return false; }
        $this->resetUsed(); $this->matchCmdPooledEx($bestCmd);
        $this->runKnownCmd($this->data['cmds'][$bestCmd][3], $fo[12] !== 0 ? $fo[12] : $this->curRoom, $fo[0], true);
        return true;
    }

    private function dispatchInput(): void {
        $this->ambigObjs = [];
        if (count($this->inpTokens) === 0 && !empty($this->data['hasEmptyCfg'])) {
            $fn = $this->msgFn('_message_empty_input');
            $this->pushSeq([$this->contFrame('set_ctx', [$this->curRoom, 0]), $fn >= 0 ? $this->fnFrame($fn) : null, $this->contFrame('clear_flow')]);
            return;
        }
        $rm = $this->data['rooms'][$this->curRoom];
        $bestScore = 0; $bestCmd = -1; $bestObj = -1; $ambigSids = [];
        for ($j = 0; $j < $rm['objCount']; $j++) {
            $oid = $this->data['roomObjList'][$rm['objStart'] + $j];
            $o = $this->data['objs'][$oid];
            if (!$this->sidInScope($o[2], $this->curRoom) || ($o[4] >= 0 && !$this->evalSyncBool($o[4], true))) { continue; }
            $this->resetUsed(); [$osc, $oex] = $this->scoreObjOnTokensEx($oid, $this->inpUsed);
            if ($osc > 0) { $this->tryObjChain($oid, $osc, $oex, $bestScore, $bestCmd, $bestObj, $ambigSids); }
        }
        foreach ($this->data['objs'] as $oid => $o) {
            if (!$this->sidChainReaches($o[2], $this->curRoom, 0, true, LOC_HIDDEN)) { continue; }
            if ($o[4] >= 0 && !$this->evalSyncBool($o[4], true)) { continue; }
            $this->resetUsed(); [$osc, $oex] = $this->scoreObjOnTokensEx($oid, $this->inpUsed);
            if ($osc > 0) { $this->tryObjChain($oid, $osc, $oex, $bestScore, $bestCmd, $bestObj, $ambigSids); }
        }
        foreach ($this->data['objs'] as $oid => $o) {
            if (!$this->sidInInventory($o[2], true)) { continue; }
            if ($o[4] >= 0 && !$this->evalSyncBool($o[4], true)) { continue; }
            $this->resetUsed(); [$osc, $oex] = $this->scoreObjOnTokensEx($oid, $this->inpUsed);
            if ($osc > 0) { $this->tryObjChain($oid, $osc, $oex, $bestScore, $bestCmd, $bestObj, $ambigSids); }
        }
        if (count($ambigSids) > 1) {
            $this->ambigObjs = $ambigSids;
            $names = array_map(fn($s) => $this->data['objStateLabel'][$s], $ambigSids);
            $this->setTempStr($this->data['tempSlotObjs'], implode(', ', $names));
            $this->setTempStr($this->data['tempSlotCmd'], $this->cmdDispStr($bestCmd));
            $this->runDiagMsg('_message_ambiguous', $this->curRoom, 0);
            return;
        }
        if ($bestScore > 0 && $bestCmd >= 0) {
            $this->focusObj = $bestObj;
            $this->resetUsed(); $this->consumeObjWords($bestObj); $this->matchCmdPooledEx($bestCmd);
            $bo = $this->data['objs'][$bestObj];
            $this->runKnownCmd($this->data['cmds'][$bestCmd][3], $bo[12] !== 0 ? $bo[12] : $this->curRoom, $bo[0], true);
            return;
        }
        $bestRmScore = -1; $bestRmCmd = -1;
        for ($j = 0; $j < $rm['cmdCount']; $j++) {
            $cidx = $rm['cmdStart'] + $j; $cm = $this->data['cmds'][$cidx];
            if ($cm[2] >= 0 && !$this->evalSyncBool($cm[2], true)) { continue; }
            $this->resetUsed(); [$ok, $cex, $cord] = $this->matchCmdPooledEx($cidx);
            if ($ok) { $sc = $cm[1] * 64 + $cex * 2 + $cord; if ($sc > $bestRmScore) { $bestRmScore = $sc; $bestRmCmd = $cidx; } }
        }
        if ($bestRmCmd >= 0) {
            $this->resetUsed(); $this->matchCmdPooledEx($bestRmCmd);
            $this->runKnownCmd($this->data['cmds'][$bestRmCmd][3], $this->curRoom, 0, true);
            return;
        }
        $bestGlScore = -1; $bestGlCmd = -1;
        for ($j = 0; $j < $this->data['globalCmdCount']; $j++) {
            $cidx = $this->data['globalCmdStart'] + $j; $cm = $this->data['cmds'][$cidx];
            if ($cm[2] >= 0 && !$this->evalSyncBool($cm[2], true)) { continue; }
            $this->resetUsed(); [$ok, $cex, $cord] = $this->matchCmdPooledEx($cidx);
            if ($ok) { $sc = $cm[1] * 64 + $cex * 2 + $cord; if ($sc > $bestGlScore) { $bestGlScore = $sc; $bestGlCmd = $cidx; } }
        }
        if ($bestGlCmd >= 0) {
            $isGen = false;
            $gcm = $this->data['cmds'][$bestGlCmd];
            for ($p = 0; $p < $gcm[1]; $p++) { if ($this->data['patterns'][$gcm[0] + $p][0] !== 0) { $isGen = true; break; } }
            if ($isGen && $this->tryFocusMatch()) { return; }
            $this->resetUsed(); $this->matchCmdPooledEx($bestGlCmd);
            $this->runKnownCmd($gcm[3], $this->curRoom, 0, true);
            return;
        }

        // Bare object scan
        $bestBare = 0; $bareOids = []; $bareSids = [];
        $recBare = function(int $oid, int $sid, int $sc) use (&$bestBare, &$bareOids, &$bareSids) {
            if ($sc > $bestBare) { $bestBare = $sc; $bareOids = [$oid]; $bareSids = [$sid]; }
            elseif ($sc === $bestBare && !in_array($sid, $bareSids, true)) { $bareOids[] = $oid; $bareSids[] = $sid; }
        };
        for ($j = 0; $j < $rm['objCount']; $j++) {
            $oid = $this->data['roomObjList'][$rm['objStart'] + $j]; $o = $this->data['objs'][$oid];
            if (!$this->sidInScope($o[2], $this->curRoom) || ($o[4] >= 0 && !$this->evalSyncBool($o[4], true))) { continue; }
            $this->resetUsed(); [$osc, $oex] = $this->scoreObjOnTokensEx($oid, $this->inpUsed);
            if ($osc > 0) { $recBare($oid, $o[2], $osc * 64 + $oex * 2); }
        }
        foreach ($this->data['objs'] as $oid => $o) {
            if (!$this->sidChainReaches($o[2], $this->curRoom, 0, true, LOC_HIDDEN)) { continue; }
            if ($o[4] >= 0 && !$this->evalSyncBool($o[4], true)) { continue; }
            $this->resetUsed(); [$osc, $oex] = $this->scoreObjOnTokensEx($oid, $this->inpUsed);
            if ($osc > 0) { $recBare($oid, $o[2], $osc * 64 + $oex * 2); }
        }
        foreach ($this->data['objs'] as $oid => $o) {
            if (!$this->sidInInventory($o[2], true)) { continue; }
            if ($o[4] >= 0 && !$this->evalSyncBool($o[4], true)) { continue; }
            $this->resetUsed(); [$osc, $oex] = $this->scoreObjOnTokensEx($oid, $this->inpUsed);
            if ($osc > 0) { $recBare($oid, $o[2], $osc * 64 + $oex * 2); }
        }
        $validOids = []; $validSids = [];
        foreach ($bareOids as $k => $oid) {
            $okBare = false;
            if ($this->data['hasIgnore']) {
                $okBare = true; $this->resetUsed(); $this->consumeObjWords($oid);
                for ($t = 0; $t < count($this->inpTokens); $t++) { if (!$this->inpUsed[$t] && !$this->isIgnoredTok($t)) { $okBare = false; break; } }
            } else { $okBare = (count($this->inpTokens) === 1); }
            if ($okBare) { $validOids[] = $oid; $validSids[] = $bareSids[$k]; }
        }
        if (count($validOids) > 1) {
            $this->ambigObjs = $validSids;
            $names = array_map(fn($s) => $this->data['objStateLabel'][$s], $validSids);
            $this->setTempStr($this->data['tempSlotObjs'], implode(', ', $names));
            $this->setTempStr($this->data['tempSlotCmd'], '');
            $this->runDiagMsg('_message_ambiguous', $this->curRoom, 0); return;
        }
        if (count($validOids) === 1) {
            $bo = $this->data['objs'][$validOids[0]];
            $this->focusObj = $validOids[0];
            $this->runKnownCmd($bo[3], $bo[12], $bo[0], false); return;
        }
        for ($i = 0; $i < count($this->inpTokens); $i++) {
            if ($this->inpWordId[$i] !== 0 && $this->data['wordCanon'][$this->inpWordId[$i]] === $this->data['roomCanonId']) {
                $okRm = true;
                if ($this->data['hasIgnore']) {
                    for ($j = 0; $j < count($this->inpTokens); $j++) { if ($j !== $i && !$this->isIgnoredTok($j)) { $okRm = false; break; } }
                }
                if ($okRm) { $this->runKnownCmd($this->msgFn('_message_current_room'), $this->curRoom, 0, false); return; }
            }
        }
        if ($this->tryFocusMatch()) { return; }

        if (count($bareOids) > 0 && $this->msgFn('_message_cant_do_that') >= 0) {
            $bobj = $bareOids[0]; $bsid = $bareSids[0];
            $this->resetUsed(); $this->consumeObjWords($bobj);
            $rem = [];
            for ($j = 0; $j < count($this->inpTokens); $j++) {
                if (!$this->inpUsed[$j] && !($this->data['hasIgnore'] && $this->isIgnoredTok($j))) { $rem[] = $this->inpTokens[$j]; }
            }
            if (count($rem) > 0) {
                $this->setTempStr($this->data['tempSlotCmd'], implode(' ', $rem));
                $this->setTempStr($this->data['tempSlotObj'], $this->data['objStateLabel'][$bsid]);
                $bo = $this->data['objs'][$bobj];
                $this->runDiagMsg('_message_cant_do_that', $bo[12] ?: $this->curRoom, $bo[0]); return;
            }
        }
        for ($j = 0; $j < count($this->inpTokens); $j++) {
            if ($this->inpWordId[$j] !== 0 && !empty($this->data['wordIsObjCmd'][$this->inpWordId[$j]])) {
                $other = [];
                for ($oj = 0; $oj < count($this->inpTokens); $oj++) {
                    if ($oj !== $j && !($this->data['hasIgnore'] && $this->isIgnoredTok($oj))) { $other[] = $this->inpTokens[$oj]; }
                }
                if (count($other) > 0 && $this->msgFn('_message_object_not_found') >= 0) {
                    $this->setTempStr($this->data['tempSlotCmd'], $this->inpTokens[$j]);
                    $this->setTempStr($this->data['tempSlotObj'], implode(' ', $other));
                    $this->runDiagMsg('_message_object_not_found', $this->curRoom, 0); return;
                }
                if (count($other) === 0 && $this->msgFn('_message_missing_object') >= 0) {
                    $this->setTempStr($this->data['tempSlotCmd'], $this->inpTokens[$j]);
                    $this->setTempStr($this->data['tempSlotObj'], '');
                    $this->runDiagMsg('_message_missing_object', $this->curRoom, 0); return;
                }
                break;
            }
        }
        $this->runDiagMsg('_message_unknown_command', $this->curRoom, 0);
    }

    private function cmdDispStr(int $cmdIdx): string {
        $cm = $this->data['cmds'][$cmdIdx];
        $parts = [];
        for ($p = 0; $p < $cm[1]; $p++) {
            [$k, $v] = $this->data['patterns'][$cm[0] + $p];
            if ($k === 0 && $v > 0 && isset($this->data['words'][$v])) { $parts[] = $this->data['words'][$v]; }
        }
        return implode(' ', $parts);
    }

    /* ---------- Main VM Step Loop ---------- */
    private function execCont(array $f): void {
        $op = $f['op']; $a = $f['a'] ?? [];
        switch ($op) {
            case 'set_ctx': $this->ctxRoom = (int)$a[0]; $this->ctxObj = (int)$a[1]; break;
            case 'clear_flow': $this->flowSig = 0; break;
            case 'clear_cmd_vars': $this->flowSig = 0; $this->clearCmdVars(); break;
            case 'emit_raw': $this->emitRaw((string)$a[0]); break;
            case 'status_start':
                if (!$this->quit) { $this->inStatus = true; $this->statusBuf = ''; }
                break;
            case 'status_end':
                if ($this->inStatus) {
                    $this->inStatus = false;
                    $this->lastStatus = rtrim($this->statusBuf, "\r\n");
                }
                break;
            case 'prompt_wait':
                if (!$this->quit) {
                    $this->printPrompt();
                    $this->waitState = ['kind' => 'cmd'];
                }
                break;
            case 'begin_turn': $this->pushBeginTurn(); break;
            case 'dispatch_input':
                $this->ctxRoom = $this->curRoom; $this->ctxObj = 0;
                $rm = $this->data['rooms'][$this->curRoom] ?? null;
                if ($rm && !empty($rm['seedTemps'])) {
                    foreach ($rm['seedTemps'] as $st) {
                        $this->tempVars[$st['s']] = $this->makeVal((int)$st['t'], (float)($st['n'] ?? 0), (int)($st['i'] ?? 0), (string)($st['v'] ?? ''));
                    }
                }
                $this->dispatchInput();
                break;
            case 'end_turn':
                $this->tempVars = array_fill(0, $this->data['tempCount'], $this->makeVal(TY_UNSET));
                $this->stack = [];
                $this->blockStack = [];
                if (!$this->quit) { $this->pushBeginTurn(); }
                break;
            case 'goto_enter': {
                $nr = (int)$a[0];
                $this->curRoom = $nr; $this->ctxRoom = $nr; $this->ctxObj = 0; $this->focusObj = -1;
                $this->pushLookForRoom($nr);
                $nrm = $this->data['rooms'][$nr] ?? null;
                if ($nrm && $nrm['enterFn'] >= 0) {
                    $this->pushSeq([$this->fnFrame($nrm['enterFn']), $this->contFrame('clear_flow')]);
                }
                break;
            }
            case 'look_after_before': {
                $idx = (int)$a[0]; $room = (int)$a[1];
                if ($idx < 0 || $idx >= count($this->lookStack) || $this->lookStack[$idx]['done'] || $this->curRoom !== $room) { break; }
                $seq = [];
                $rm = $this->data['rooms'][$room] ?? null;
                if ($rm && $rm['descFn'] >= 0) {
                    $seq[] = $this->fnFrame($rm['descFn']);
                    $seq[] = $this->contFrame('clear_flow');
                }
                $seq[] = $this->contFrame('look_finalize', [$idx]);
                $this->pushSeq($seq);
                break;
            }
            case 'look_finalize': $this->pushLookFinalize((int)$a[0]); break;
            case 'look_pop': if (count($this->lookStack) > 0) { array_pop($this->lookStack); } break;
            case 'desc_obj_start': {
                $sid = (int)$a[0]; $fb = (int)$a[1];
                $idx = $this->findObjByScope($this->data['objStateRoom'][$sid], $this->data['objStateName'][$sid]);
                if ($idx < 0) { break; }
                $seq = [
                    $this->contFrame('set_ctx', [$this->data['objStateRoom'][$sid], $this->data['objStateName'][$sid]]),
                    $this->data['objs'][$idx][3] >= 0 ? $this->fnFrame($this->data['objs'][$idx][3]) : null,
                    $this->contFrame('desc_obj_after', [$sid, $fb, $this->ctxRoom, $this->ctxObj, $this->outputSeq]),
                ];
                $this->pushSeq($seq);
                break;
            }
            case 'desc_obj_after':
                $this->flowSig = 0;
                if ((int)$a[1] && $this->outputSeq === (int)$a[4]) {
                    $this->emitRaw($this->data['objStateLabel'][(int)$a[0]] . "\n");
                }
                $this->ctxRoom = (int)$a[2]; $this->ctxObj = (int)$a[3];
                break;
            case 'reset_after':
                $this->pushSeq([
                    $this->contFrame('set_ctx', [0, 0]),
                    $this->cbFrame('_load'),
                    $this->contFrame('clear_flow'),
                    $this->contFrame('set_ctx', [$this->curRoom, 0]),
                ]);
                break;
            case 'end_dispatch':
                if (!$this->resetReq) {
                    $temps = $a['temps'] ?? [];
                    for ($k = count($temps) - 1; $k >= 0; $k--) {
                        $this->tempVars[$temps[$k][0]] = $temps[$k][1];
                    }
                    if (empty($a['variadic'])) {
                        $savedStack = $a['stack'] ?? [];
                        foreach ($this->stack as $item) { $savedStack[] = $item; }
                        $this->stack = $savedStack;
                        $this->blockStack = $a['block'] ?? [];
                    }
                    if (!empty($a['switch'])) {
                        $this->ctxRoom = (int)$a['room']; $this->ctxObj = (int)$a['obj'];
                    }
                }
                break;
        }
    }

    private function stepLoop(bool $isGuard = false, bool &$guardRes = true): void {
        while (count($this->callStack) > 0 && !$this->quit && $this->waitState === null) {
            $topIdx = count($this->callStack) - 1;
            $frame = &$this->callStack[$topIdx];
            if ($frame['k'] === 'cont') {
                $copy = $frame;
                array_pop($this->callStack);
                $this->execCont($copy);
                continue;
            }
            $code = $this->data['funcs'][$frame['fn']] ?? [];
            if ($frame['pc'] >= count($code)) {
                $isCust = !empty($frame['cust']);
                array_pop($this->callStack);
                if ($isCust) { $this->flowSig = 0; }
                continue;
            }
            $ins = $code[$frame['pc']++];
            $op = $ins[0];
            switch ($op) {
                case OP_LINE_START: $this->inLine = true; $this->lineBuf = ''; break;
                case OP_TEXT: $this->emitRaw((string)$ins[1]); break;
                case OP_NEWLINE: $this->emitRaw(str_repeat("\n", (int)$ins[1])); break;
                case OP_PRINT_POP: $this->emitRaw($this->valToDisplay($this->popResolved())); break;
                case OP_LINE_END:
                    $this->inLine = false;
                    if (IF_STRIP_PROTOCOL && strpos($this->lineBuf, '<#') !== false) {
                        $noTags = preg_replace('/<#.*?#>/', '', $this->lineBuf);
                        if (trim($noTags) !== '') {
                            $this->emitRaw(!empty($ins[1]) ? ltrim($noTags) : (trim($noTags) . "\n"));
                        }
                    } else {
                        $this->emitRaw($this->lineBuf);
                        if (empty($ins[1])) { $this->emitRaw("\n"); }
                    }
                    $this->lineBuf = '';
                    break;
                case OP_CLEAR_STACK:
                    $base = $this->stackBase();
                    $this->stack = $base > 0 ? array_slice($this->stack, 0, $base) : [];
                    break;
                case OP_BLOCK_OPEN: $this->blockOpen(); break;
                case OP_BLOCK_CLOSE: $this->blockClose(); break;
                case OP_BLOCK_UNWIND: $this->blockUnwind((int)$ins[1]); break;
                case OP_PUSH_LIT: $this->pushVal($this->makeVal((int)$ins[1], (float)$ins[2], (int)$ins[3], (string)$ins[4])); break;
                case OP_PUSH_REF: $this->pushVal($this->makeVal((int)$ins[1], 0.0, (int)$ins[2], '')); break;
                case OP_RESOLVE_TOP: $this->pushVal($this->popResolved()); break;
                case OP_WORD: $this->execWord((string)$ins[1]); break;
                case OP_JMP: $frame['pc'] = (int)$ins[1]; break;
                case OP_JZ: if (!$this->popBool()) { $frame['pc'] = (int)$ins[1]; } break;
                case OP_CALL: $this->callStack[] = $this->fnFrame((int)$ins[1], !empty($ins[2])); break;
                case OP_CALL_DISPATCH: $this->pushDispatchCall((int)$ins[1]); break;
                case OP_CALL_BUBBLE: {
                    $bdid = $this->findBubbleDispatch((int)$ins[1]);
                    if ($bdid > 0) { $this->pushDispatchCall($bdid); }
                    else { $this->emitRaw("ERROR: Word not found.\n"); }
                    break;
                }
                case OP_PUSH_BUBBLE_REF: {
                    $rdid = $this->findBubbleDispatch((int)$ins[1]);
                    $this->pushVal($this->makeVal(TY_WORDREF, 0.0, $rdid > 0 ? $rdid : -(int)$ins[1]));
                    break;
                }
                case OP_ITER_ENTER:
                    if (count($this->stack) <= $this->stackBase()) {
                        $frame['pc'] = (int)$ins[2];
                    } else {
                        $vals = [];
                        while (count($this->stack) > $this->stackBase()) { $vals[] = $this->popRaw(); }
                        $this->loopStack[] = ['varId' => (int)$ins[1], 'vals' => $vals, 'idx' => 0];
                    }
                    break;
                case OP_ITER_NEXT: {
                    $li = count($this->loopStack) - 1;
                    $this->loopStack[$li]['idx']++;
                    if ($this->loopStack[$li]['idx'] < count($this->loopStack[$li]['vals'])) {
                        $frame['pc'] = (int)$ins[1];
                    } else {
                        array_pop($this->loopStack);
                    }
                    break;
                }
                case OP_ITER_POP: if (count($this->loopStack) > 0) { array_pop($this->loopStack); } break;
                case OP_CHOICE: $this->startChoice((int)$ins[1]); break;
                case OP_FLOW:
                    $this->flowSig = (int)$ins[1];
                    $this->unwindLoops((int)$frame['ld']);
                    $isCust = !empty($frame['cust']);
                    array_pop($this->callStack);
                    if ($isCust) { $this->flowSig = 0; }
                    break;
                case OP_FLOW_CHECK:
                    if ($this->flowSig !== 0) {
                        if ($this->flowSig === 1 && $ins[1] >= 0) {
                            $this->flowSig = 0;
                            if (!empty($ins[3]) && count($this->loopStack) > 0) { array_pop($this->loopStack); }
                            $frame['pc'] = (int)$ins[1];
                        } elseif ($this->flowSig === 2 && $ins[2] >= 0) {
                            $this->flowSig = 0;
                            $frame['pc'] = (int)$ins[2];
                        } else {
                            $this->unwindLoops((int)$frame['ld']);
                            $isCust = !empty($frame['cust']);
                            array_pop($this->callStack);
                            if ($isCust) { $this->flowSig = 0; }
                        }
                    }
                    break;
                case OP_ERR: $this->emitRaw((string)$ins[1] . "\n"); break;
                case OP_GUARD_NOT:
                    if ($this->popBool()) {
                        if ($isGuard) { $guardRes = false; $this->callStack = []; }
                    }
                    break;
                case OP_GUARD_REQ:
                    if (!$this->popBool()) {
                        if ($isGuard) { $guardRes = false; $this->callStack = []; }
                    }
                    break;
            }
        }
    }

    /* ---------- Public Turn Entry Points ---------- */
    public function startNew(): array {
        $this->initState();
        $this->loadSharedWorld();
        $this->callStack = [];
        $this->waitState = null;
        $this->outBuf = '';
        $this->choicesOut = [];

        $seq = [];
        if ($this->curRoom >= 1 && $this->curRoom < count($this->data['rooms'])) {
            $seq[] = $this->contFrame('goto_enter', [$this->curRoom]);
        }
        $seq[] = $this->contFrame('set_ctx', [0, 0]);
        $seq[] = $this->cbFrame('_load');
        $seq[] = $this->contFrame('clear_flow');
        $seq[] = $this->contFrame('set_ctx', [$this->curRoom, 0]);
        $seq[] = $this->contFrame('begin_turn');
        $this->pushSeq($seq);
        $this->stepLoop();
        return $this->buildResponse($this->latestEventCursor());
    }

    public function resumeExisting(int $cursor): array {
        $this->outBuf = '';
        $this->choicesOut = [];
        if ($this->waitState && ($this->waitState['kind'] ?? '') === 'choice') {
            $this->showChoicePrompt($this->waitState['prompt'] ?? '', $this->waitState['vis'] ?? []);
        } else {
            $this->pushLookForRoom($this->curRoom);
            $this->pushSeq([$this->contFrame('begin_turn')]);
            $this->waitState = null;
            $this->stepLoop();
        }
        [$evOut, $newCur] = $this->drainEvents($cursor);
        if ($evOut !== '') { $this->outBuf = $evOut . $this->outBuf; }
        return $this->buildResponse($newCur);
    }

    public function handleInput(string $raw, int $cursor): array {
        $this->outBuf = '';
        $this->choicesOut = [];
        $raw = preg_replace('/\r?\n$/', '', $raw);
        if ($this->quit || $this->waitState === null) {
            return $this->buildResponse($cursor);
        }
        $ws = $this->waitState;
        $kind = $ws['kind'] ?? 'cmd';

        if ($kind === 'cmd') {
            $this->waitState = null;
            $this->lastInput = trim($raw);
            $this->tokenizeLine($raw);
            $this->pushSeq([
                $this->cbFrame('_after_input'),
                $this->contFrame('clear_flow'),
                $this->cbFrame('_before_output'),
                $this->contFrame('clear_flow'),
                $this->contFrame('dispatch_input'),
                $this->cbFrame('_after_output'),
                $this->contFrame('clear_flow'),
                $this->contFrame('end_turn'),
            ]);
            $this->stepLoop();
        } elseif ($kind === 'input' || $kind === 'input_password') {
            $this->waitState = null;
            $this->pushVal($this->makeVal(TY_STR, 0.0, 0, trim($raw)));
            $this->stepLoop();
        } elseif ($kind === 'input_word') {
            $tw = trim($raw);
            $words = $tw !== '' ? preg_split('/\s+/', $tw) : [];
            if (count($words) === 1) {
                $this->waitState = null;
                $this->pushVal($this->makeVal(TY_STR, 0.0, 0, $tw));
                $this->stepLoop();
            } else {
                $this->printPrompt();
            }
        } elseif ($kind === 'input_number' || $kind === 'input_float') {
            $tn = trim($raw);
            $isFloat = !empty($ws['isFloat']);
            [$ok, $val] = $isFloat ? if_parse_double_strict($tn) : if_parse_int_strict($tn);
            if ($ok && $val >= $ws['minv'] && $val <= $ws['maxv']) {
                $this->waitState = null;
                $this->pushNum((float)$val);
                $this->stepLoop();
            } else {
                $this->printPrompt();
            }
        } elseif ($kind === 'choice') {
            $low = if_lower(trim($raw));
            $matched = false;
            foreach ($ws['vis'] as $opt) {
                if ($low === $opt['key'] || ($opt['valueLow'] !== '' && $low === $opt['valueLow']) || $low === $opt['full'] || ($opt['desc'] !== '' && $low === $opt['desc'])) {
                    $this->waitState = null;
                    if ($opt['bodyFn'] >= 0) {
                        $this->callStack[] = $this->fnFrame((int)$opt['bodyFn'], false);
                    }
                    $this->stepLoop();
                    $matched = true;
                    break;
                }
            }
            if (!$matched) {
                $this->showChoicePrompt($ws['prompt'] ?? '', $ws['vis'] ?? []);
            }
        }

        [$evOut, $newCur] = $this->drainEvents($cursor);
        if ($evOut !== '') { $this->outBuf .= $evOut; }
        return $this->buildResponse($newCur);
    }

    private function buildResponse(int $cursor): array {
        $resp = [
            'output' => $this->outBuf,
            'choices' => $this->choicesOut,
            'waiting' => $this->waitState ? ($this->waitState['kind'] ?? null) : null,
            'running' => !$this->quit,
            'cursor' => $cursor,
        ];
        if (!$this->mudMode) {
            $resp['sid'] = $this->sid;
        }
        if ($this->lastStatus !== null) {
            $resp['status'] = $this->lastStatus;
        }
        return $resp;
    }
}

/* ---------- Request Dispatcher (HTTP + CLI Test Hook) ---------- */
function if_handle_request(string $action, array $body, string $sid, string $saveRoot, int $cursor): array {
    $data = if_load_data();
    if ($action === 'meta') {
        return [
            'id' => $data['id'],
            'language' => $data['language'],
            'mud' => IF_MUD_MODE,
        ];
    }
    if_protect_save_root($saveRoot);

    $lockPath = IF_MUD_MODE
        ? ($saveRoot . '/_world.lock')
        : ($saveRoot . '/' . $sid . '/_lock');
    if_ensure_dir(dirname($lockPath));
    $lockFp = @fopen($lockPath, 'c+');
    if ($lockFp !== false) {
        flock($lockFp, LOCK_EX);
    }

    try {
        $vm = new IFVM($data, $saveRoot, $sid, IF_MUD_MODE);
        if ($action === 'poll') {
            $vm->loadSession();
            $vm->saveSession();
            [$evOut, $newCur] = $vm->drainEvents($cursor);
            return ['output' => $evOut, 'cursor' => $newCur];
        }
        $exists = $vm->loadSession();
        if ($action === 'start') {
            $resp = $exists ? $vm->resumeExisting($cursor) : $vm->startNew();
        } elseif ($action === 'input') {
            if (!$exists) {
                $vm->startNew();
            }
            $resp = $vm->handleInput((string)($body['input'] ?? ''), $cursor);
        } else {
            $resp = ['error' => 'unknown action'];
        }
        $vm->saveSession();
        return $resp;
    } finally {
        if ($lockFp !== false) {
            flock($lockFp, LOCK_UN);
            fclose($lockFp);
        }
    }
}

if (PHP_SAPI === 'cli') {
    $defaultSave = dirname(__FILE__) . '/' . IF_DEFAULT_SAVE_DIR;
    while (($line = fgets(STDIN)) !== false) {
        $line = trim($line);
        if ($line === '') { continue; }
        $req = json_decode($line, true);
        if (!is_array($req)) { continue; }
        $action = (string)($req['action'] ?? 'input');
        $sid = (string)($req['sid'] ?? '');
        if (!if_is_valid_sid($sid)) { $sid = bin2hex(random_bytes(16)); }
        $saveRoot = (string)($req['save_dir'] ?? $defaultSave);
        $cursor = (int)($req['cursor'] ?? 0);
        $resp = if_handle_request($action, $req, $sid, $saveRoot, $cursor);
        echo json_encode($resp, JSON_UNESCAPED_UNICODE) . "\n";
        flush();
    }
    exit(0);
}

header('Content-Type: application/json; charset=utf-8');
header('Cache-Control: no-store');

$action = (string)($_GET['action'] ?? 'meta');
$rawBody = file_get_contents('php://input');
$body = ($rawBody !== false && $rawBody !== '') ? json_decode($rawBody, true) : [];
if (!is_array($body)) { $body = []; }
$cursor = isset($_GET['cursor']) ? (int)$_GET['cursor'] : (int)($body['cursor'] ?? 0);

$sid = '';
if (IF_MUD_MODE) {
    $cookieSid = (string)($_COOKIE['if_sid'] ?? '');
    if (if_is_valid_sid($cookieSid)) {
        $sid = $cookieSid;
    } else {
        $sid = bin2hex(random_bytes(16));
        $secure = (!empty($_SERVER['HTTPS']) && $_SERVER['HTTPS'] !== 'off');
        setcookie('if_sid', $sid, [
            'expires' => time() + 86400 * 30,
            'path' => '/',
            'secure' => $secure,
            'httponly' => true,
            'samesite' => 'Lax',
        ]);
    }
} else {
    $hdrSid = (string)($_SERVER['HTTP_X_IF_SESSION'] ?? '');
    $bodySid = (string)($body['sid'] ?? '');
    if (if_is_valid_sid($bodySid)) {
        $sid = $bodySid;
    } elseif (if_is_valid_sid($hdrSid)) {
        $sid = $hdrSid;
    } else {
        $sid = bin2hex(random_bytes(16));
    }
}

$saveRoot = dirname(__FILE__) . '/' . IF_DEFAULT_SAVE_DIR;
$resp = if_handle_request($action, $body, $sid, $saveRoot, $cursor);
echo json_encode($resp, JSON_UNESCAPED_UNICODE);
`
