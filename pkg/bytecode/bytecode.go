// Package bytecode compiles a parsed ir.GameProject into a portable, flat
// 28-opcode stack-VM program and interned data tables shared by VM-backed
// backends (JS, C, PHP).
package bytecode

import (
	"github.com/davidseegert/if-lang/pkg/ir"
)

// Runtime value types stored on the VM stack and in variable slots.
const (
	TyUnset      = 0
	TyNum        = 1
	TyBool       = 2
	TyStr        = 3
	TyRoom       = 4
	TyObj        = 5
	TyVarRef     = 6
	TyTempVarRef = 7
	TyDynVarRef  = 8
	TySysVar     = 9
	TyError      = 10
	TyObjVarRef  = 11
	TyWordRef    = 12
)

// System variable identifiers packed into TySysVar references (kind<<16 | stateID).
const (
	SysMud        = 0
	SysRoom       = 1
	SysAmount     = 2
	SysLocation   = 3
	SysInput      = 4
	SysObject     = 5
	SysFocus      = 6
	SysName       = 7
	SysRoomName   = 8
	SysObjectName = 9
	SysGo         = 10
	SysJS         = 11
	SysC          = 12
	SysZ          = 13
	SysGlulx      = 14
	SysPlayer     = 15
	SysPlayerName = 16
	SysPHP        = 17
	SysMudUser    = 18
)

// Bytecode opcodes for the shared if-lang stack VM.
const (
	OpLineStart     = 0
	OpText          = 1
	OpNewline       = 2
	OpPrintPop      = 3
	OpLineEnd       = 4
	OpClearStack    = 5
	OpPushLit       = 6
	OpPushRef       = 7
	OpResolveTop    = 8
	OpWord          = 9
	OpJmp           = 10
	OpJz            = 11
	OpCall          = 12
	OpIterEnter     = 13
	OpIterNext      = 14
	OpIterPop       = 15
	OpChoice        = 16
	OpFlow          = 17
	OpFlowCheck     = 18
	OpErr           = 19
	OpGuardNot      = 20
	OpGuardReq      = 21
	OpCallDispatch  = 22
	OpCallBubble    = 23
	OpPushBubbleRef = 24
	OpBlockOpen     = 25
	OpBlockClose    = 26
	OpBlockUnwind   = 27
)

// Instr is a single strongly-typed VM instruction.
type Instr struct {
	Op   int
	A    int
	B    int
	C    int
	Num  float64
	Str  string
	Flag bool
}

// ToJSArray formats the instruction into the compact JSON tuple expected by
// the ES5 JS runtime.
func (in Instr) ToJSArray() []any {
	switch in.Op {
	case OpLineStart, OpPrintPop, OpClearStack, OpResolveTop, OpIterPop,
		OpGuardNot, OpGuardReq, OpBlockOpen, OpBlockClose:
		return []any{in.Op}
	case OpText, OpWord, OpErr:
		return []any{in.Op, in.Str}
	case OpNewline, OpJmp, OpJz, OpIterNext, OpChoice, OpFlow,
		OpCallDispatch, OpCallBubble, OpPushBubbleRef, OpBlockUnwind:
		return []any{in.Op, in.A}
	case OpLineEnd:
		return []any{in.Op, in.Flag}
	case OpPushLit:
		return []any{in.Op, in.A, in.Num, in.B, in.Str}
	case OpPushRef, OpIterEnter:
		return []any{in.Op, in.A, in.B}
	case OpCall:
		return []any{in.Op, in.A, in.Flag}
	case OpFlowCheck:
		return []any{in.Op, in.A, in.B, in.Flag}
	default:
		return []any{in.Op}
	}
}

type LiteralVal struct {
	Ty  int
	Num float64
	ID  int
	Str string
}

type VarScopeSpec struct {
	RoomID    int
	ObjNameID int
	VarNameID int
	Shared    bool
}

type ObjVarRefSpec struct {
	ObjNameID int
	VarNameID int
}

type ObjStateSpec struct {
	RoomID    int
	ObjNameID int
	Display   string
	Label     string
	InitLoc   int
	Shared    bool
}

type PatItem struct {
	Kind int // 0=wordID, 1=<word$var>, 2=<number$var>, 3=<object$var>, 4=<text$var>
	Val  int
}

type Cmd struct {
	PatStart  int
	PatLen    int
	GuardFn   int
	BodyFn    int
	RoomID    int
	ObjNameID int
}

type Obj struct {
	NameID      int
	NameWordID  int
	StateID     int
	RoomID      int
	DescFn      int
	GuardFn     int
	ParentObjID int
	MandStart   int
	MandCount   int
	OptStart    int
	OptCount    int
	CmdStart    int
	CmdCount    int
}

type TempSeed struct {
	Slot int
	Val  LiteralVal
}

type Room struct {
	ID        int
	Name      string
	Label     string
	EnterFn   int
	ExitFn    int
	DescFn    int
	SeedTemps []TempSeed
	ObjStart  int
	ObjCount  int
	CmdStart  int
	CmdCount  int
}

type ChoiceOpt struct {
	Header  string
	Key     string
	Value   string
	AutoNum bool
	Full    string
	Desc    string
	CondFn  int
	BodyFn  int
}

type Choice struct {
	Prompt  string
	Options []ChoiceOpt
}

type PhraseAlias struct {
	Pattern   []int
	Canonical []int
}

type SplitAlias struct {
	First     int
	Last      int
	Canonical []int
}

type WordParam struct {
	TempSlot int
	Type     int
}

type WordDispatch struct {
	FnIdx      int
	ScopeKind  int
	RoomID     int
	ObjNameID  int
	NameID     int
	SwitchCtx  bool
	ParamStart int
	ParamCount int
	Variadic   bool
}

// CompileOptions configures lowering an ir.GameProject into a bytecode.Program.
type CompileOptions struct {
	TargetName    string        // e.g. "JS", "C CLI", "PHP"
	TargetCaps    ir.TargetCaps // capability warnings check
	Tags          bool          // emit <#...#> style/protocol tags
	AllowMudWords bool          // true for MUD-capable VM targets (e.g. PHP MUD)
	MudMode       bool          // true when default start room is #_login if unset
}

// Program is the fully-lowered, target-neutral bytecode representation of a
// compiled .if game.
type Program struct {
	Proj     *ir.GameProject
	Warnings []string

	ID                     string
	Language               string
	StartRoomID            int
	PlayerStateID          int
	PlayerObjID            int
	RoomCanonID            int
	ImplicitParentID       int
	HasEmptyCfg            bool
	HasIgnore              bool
	DescribeRoomObjects    bool
	DescribeDroppedObjects bool
	DescribeRoomPlayers    bool
	SharedDropOnLogout     bool
	Prompt                 string
	StatusEnabled          bool

	TempSlotCmd  int
	TempSlotObj  int
	TempSlotObjs int
	VarOpenID    int
	VarSysOpenID int

	VarNames     []string
	ObjNames     []string
	PersistSpecs []VarScopeSpec
	PersistInit  []LiteralVal
	ObjVarRefs   []ObjVarRefSpec
	TempList     []string

	Words         []string
	WordCanon     []int
	WordIgnore    []int
	WordIsObjCmd  []int
	PhraseAliases []PhraseAlias
	SplitAliases  []SplitAlias
	WordIDList    []int

	ObjStates    []ObjStateSpec
	ObjStateSort []int
	Objs         []Obj
	RoomObjList  []int
	Rooms        []Room

	Patterns       []PatItem
	Cmds           []Cmd
	GlobalCmdStart int
	GlobalCmdCount int

	Choices        []Choice
	Callbacks      map[string]int
	MsgFns         map[string]int
	WordParams     []WordParam
	WordDispatches []WordDispatch

	Funcs [][]Instr
}
