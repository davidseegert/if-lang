package glulx

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

const (
	glulxVersion   uint32 = 0x00030102 // Glulx 3.1.2
	glulxStackSize uint32 = 0x00010000 // 64 KiB VM stack
)

// Glulx addressing modes.
const (
	ModeZero    byte = 0x0 // constant zero / discard store
	ModeConst1  byte = 0x1 // 1-byte signed constant
	ModeConst2  byte = 0x2 // 2-byte signed constant
	ModeConst4  byte = 0x3 // 4-byte constant
	ModeAddr1   byte = 0x5 // 1-byte unsigned absolute address
	ModeAddr2   byte = 0x6 // 2-byte unsigned absolute address
	ModeAddr4   byte = 0x7 // 4-byte unsigned absolute address
	ModeStack   byte = 0x8 // push / pop VM stack
	ModeLocal1  byte = 0x9 // 1-byte byte offset into locals
	ModeLocal2  byte = 0xA // 2-byte byte offset into locals
	ModeLocal4  byte = 0xB // 4-byte byte offset into locals
	ModeRamRel1 byte = 0xD // 1-byte signed relative to RAMSTART
	ModeRamRel2 byte = 0xE // 2-byte signed relative to RAMSTART
	ModeRamRel4 byte = 0xF // 4-byte signed relative to RAMSTART
)

// Glulx opcodes used by compiler and runtime.
const (
	opNop           uint32 = 0x00
	opAdd           uint32 = 0x10
	opSub           uint32 = 0x11
	opMul           uint32 = 0x12
	opDiv           uint32 = 0x13
	opMod           uint32 = 0x14
	opNeg           uint32 = 0x15
	opBitAnd        uint32 = 0x18
	opBitOr         uint32 = 0x19
	opBitXor        uint32 = 0x1A
	opBitNot        uint32 = 0x1B
	opShiftL        uint32 = 0x1C
	opSShiftR       uint32 = 0x1D
	opUShiftR       uint32 = 0x1E
	opJump          uint32 = 0x20
	opJZ            uint32 = 0x22
	opJNZ           uint32 = 0x23
	opJEQ           uint32 = 0x24
	opJNE           uint32 = 0x25
	opJLT           uint32 = 0x26
	opJGE           uint32 = 0x27
	opJGT           uint32 = 0x28
	opJLE           uint32 = 0x29
	opJLTU          uint32 = 0x2A
	opJGEU          uint32 = 0x2B
	opJGTU          uint32 = 0x2C
	opJLEU          uint32 = 0x2D
	opCall          uint32 = 0x30
	opReturn        uint32 = 0x31
	opTailCall      uint32 = 0x34
	opCopy          uint32 = 0x40
	opCopyS         uint32 = 0x41
	opCopyB         uint32 = 0x42
	opSexS          uint32 = 0x44
	opSexB          uint32 = 0x45
	opALoad         uint32 = 0x48
	opALoadS        uint32 = 0x49
	opALoadB        uint32 = 0x4A
	opAStore        uint32 = 0x4C
	opAStoreS       uint32 = 0x4D
	opAStoreB       uint32 = 0x4E
	opStkCount      uint32 = 0x50
	opStkPeek       uint32 = 0x51
	opStkSwap       uint32 = 0x52
	opStkCopy       uint32 = 0x54
	opStreamChar    uint32 = 0x70
	opStreamNum     uint32 = 0x71
	opStreamStr     uint32 = 0x72
	opStreamUnichar uint32 = 0x73
	opGestalt       uint32 = 0x100
	opGetMemSize    uint32 = 0x102
	opSetMemSize    uint32 = 0x103
	opJumpAbs       uint32 = 0x104
	opRandom        uint32 = 0x110
	opSetRandom     uint32 = 0x111
	opQuit          uint32 = 0x120
	opVerify        uint32 = 0x121
	opRestart       uint32 = 0x122
	opSave          uint32 = 0x123
	opRestore       uint32 = 0x124
	opGlk           uint32 = 0x130
	opSetIOSys      uint32 = 0x148
	opCallF         uint32 = 0x160
	opCallFI        uint32 = 0x161
	opCallFII       uint32 = 0x162
	opCallFIII      uint32 = 0x163
	opMZero         uint32 = 0x170
	opMCopy         uint32 = 0x171
	opNumToF        uint32 = 0x190
	opFToNumZ       uint32 = 0x191
	opFToNumN       uint32 = 0x192
	opCeil          uint32 = 0x198
	opFloor         uint32 = 0x199
	opFAdd          uint32 = 0x1A0
	opFSub          uint32 = 0x1A1
	opFMul          uint32 = 0x1A2
	opFDiv          uint32 = 0x1A3
	opFMod          uint32 = 0x1A4
	opFSqrt         uint32 = 0x1A8
	opFPow          uint32 = 0x1B0
	opJFEq          uint32 = 0x1C0
	opJFNe          uint32 = 0x1C1
	opJFLt          uint32 = 0x1C2
	opJFLe          uint32 = 0x1C3
	opJFGt          uint32 = 0x1C4
	opJFGe          uint32 = 0x1C5
	opJIsNaN        uint32 = 0x1C8
	opJIsInf        uint32 = 0x1C9
)

// Operand describes one encoded Glulx instruction operand.
type Operand struct {
	Mode   byte
	Value  uint32
	Symbol string
	Branch string // local branch label within same function
}

func Zero() Operand {
	return Operand{Mode: ModeZero}
}

func Discard() Operand {
	return Operand{Mode: ModeZero}
}

func Stack() Operand {
	return Operand{Mode: ModeStack}
}

func Local(idx int) Operand {
	if idx < 0 || idx > 255 {
		panic(fmt.Sprintf("glulx local index %d out of range 0..255", idx))
	}
	off := uint32(idx * 4)
	if off <= 0xFF {
		return Operand{Mode: ModeLocal1, Value: off}
	}
	return Operand{Mode: ModeLocal2, Value: off}
}

func Imm(v int32) Operand {
	if v == 0 {
		return Operand{Mode: ModeZero, Value: 0}
	}
	if v >= -128 && v <= 127 {
		return Operand{Mode: ModeConst1, Value: uint32(byte(int8(v)))}
	}
	if v >= -32768 && v <= 32767 {
		return Operand{Mode: ModeConst2, Value: uint32(uint16(int16(v)))}
	}
	return Operand{Mode: ModeConst4, Value: uint32(v)}
}

func ImmU32(v uint32) Operand {
	return Imm(int32(v))
}

func ImmConst4(v uint32) Operand {
	return Operand{Mode: ModeConst4, Value: v}
}

// Sym loads the 32-bit absolute address of a linker symbol as a constant operand.
func Sym(name string) Operand {
	return Operand{Mode: ModeConst4, Symbol: name}
}

// Addr reads or writes the 32-bit RAM/ROM word stored at the symbol's address.
func Addr(name string) Operand {
	return Operand{Mode: ModeAddr4, Symbol: name}
}

// BranchOp encodes a local branch target as a 4-byte relative offset.
func BranchOp(label string) Operand {
	return Operand{Mode: ModeConst4, Branch: label}
}

func BranchRet0() Operand {
	return Zero()
}

func BranchRet1() Operand {
	return Operand{Mode: ModeConst1, Value: 1}
}

type funcSymPatch struct {
	offset int
	symbol string
}

type funcBranchPatch struct {
	patchOffset int
	afterOffset int
	label       string
}

// FuncBuilder assembles instructions for one 0xC1 Glulx function.
type FuncBuilder struct {
	Name        string
	NumLocals   int
	code        []byte
	labels      map[string]int
	symPatches  []funcSymPatch
	branchPatch []funcBranchPatch
	labelSeq    int
}

func NewFuncBuilder(name string, numLocals int) *FuncBuilder {
	fb := &FuncBuilder{
		Name:      name,
		NumLocals: numLocals,
		labels:    make(map[string]int),
	}
	// Glulx 0xC1 local-args function header
	fb.code = append(fb.code, 0xC1)
	rem := numLocals
	for rem > 0 {
		cnt := rem
		if cnt > 255 {
			cnt = 255
		}
		fb.code = append(fb.code, 0x04, byte(cnt))
		rem -= cnt
	}
	fb.code = append(fb.code, 0x00, 0x00) // terminator
	return fb
}

func (fb *FuncBuilder) NewLabel(prefix string) string {
	fb.labelSeq++
	return fmt.Sprintf(".%s_%d", prefix, fb.labelSeq)
}

func (fb *FuncBuilder) Mark(label string) {
	if _, dup := fb.labels[label]; dup {
		panic(fmt.Sprintf("duplicate label %q in func %s", label, fb.Name))
	}
	fb.labels[label] = len(fb.code)
}

func (fb *FuncBuilder) emit(opcode uint32, ops ...Operand) {
	if opcode <= 0x7F {
		fb.code = append(fb.code, byte(opcode))
	} else if opcode <= 0x3FFF {
		v := uint16(opcode) | 0x8000
		fb.code = append(fb.code, byte(v>>8), byte(v))
	} else {
		v := opcode | 0xC0000000
		fb.code = append(fb.code, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
	}

	for i := 0; i < len(ops); i += 2 {
		lo := ops[i].Mode & 0x0F
		var hi byte
		if i+1 < len(ops) {
			hi = ops[i+1].Mode & 0x0F
		}
		fb.code = append(fb.code, (hi<<4)|lo)
	}

	var insnBranches []int
	for _, op := range ops {
		switch op.Mode {
		case ModeZero, ModeStack:
			// 0 bytes
		case ModeConst1, ModeAddr1, ModeLocal1, ModeRamRel1:
			fb.code = append(fb.code, byte(op.Value))
		case ModeConst2, ModeAddr2, ModeLocal2, ModeRamRel2:
			fb.code = append(fb.code, byte(op.Value>>8), byte(op.Value))
		case ModeConst4, ModeAddr4, ModeLocal4, ModeRamRel4:
			off := len(fb.code)
			fb.code = append(fb.code, byte(op.Value>>24), byte(op.Value>>16), byte(op.Value>>8), byte(op.Value))
			if op.Branch != "" {
				fb.branchPatch = append(fb.branchPatch, funcBranchPatch{
					patchOffset: off,
					label:       op.Branch,
				})
				insnBranches = append(insnBranches, len(fb.branchPatch)-1)
			} else if op.Symbol != "" {
				fb.symPatches = append(fb.symPatches, funcSymPatch{
					offset: off,
					symbol: op.Symbol,
				})
			}
		default:
			panic(fmt.Sprintf("unsupported addressing mode 0x%X in func %s", op.Mode, fb.Name))
		}
	}

	afterOff := len(fb.code)
	for _, bIdx := range insnBranches {
		fb.branchPatch[bIdx].afterOffset = afterOff
	}
}

func (fb *FuncBuilder) finalize() ([]byte, error) {
	out := make([]byte, len(fb.code))
	copy(out, fb.code)
	for _, bp := range fb.branchPatch {
		target, ok := fb.labels[bp.label]
		if !ok {
			return nil, fmt.Errorf("unresolved label %q in func %s", bp.label, fb.Name)
		}
		rel := int32(target - bp.afterOffset + 2)
		if rel == 0 || rel == 1 {
			return nil, fmt.Errorf("invalid branch offset %d for label %q in func %s", rel, bp.label, fb.Name)
		}
		binary.BigEndian.PutUint32(out[bp.patchOffset:bp.patchOffset+4], uint32(rel))
	}
	return out, nil
}

// High-level instruction emitters
func (fb *FuncBuilder) Nop()                              { fb.emit(opNop) }
func (fb *FuncBuilder) Add(a, b, dst Operand)             { fb.emit(opAdd, a, b, dst) }
func (fb *FuncBuilder) Sub(a, b, dst Operand)             { fb.emit(opSub, a, b, dst) }
func (fb *FuncBuilder) Mul(a, b, dst Operand)             { fb.emit(opMul, a, b, dst) }
func (fb *FuncBuilder) Div(a, b, dst Operand)             { fb.emit(opDiv, a, b, dst) }
func (fb *FuncBuilder) Mod(a, b, dst Operand)             { fb.emit(opMod, a, b, dst) }
func (fb *FuncBuilder) Neg(a, dst Operand)                { fb.emit(opNeg, a, dst) }
func (fb *FuncBuilder) BitAnd(a, b, dst Operand)          { fb.emit(opBitAnd, a, b, dst) }
func (fb *FuncBuilder) BitOr(a, b, dst Operand)           { fb.emit(opBitOr, a, b, dst) }
func (fb *FuncBuilder) BitXor(a, b, dst Operand)          { fb.emit(opBitXor, a, b, dst) }
func (fb *FuncBuilder) BitNot(a, dst Operand)             { fb.emit(opBitNot, a, dst) }
func (fb *FuncBuilder) ShiftL(a, b, dst Operand)          { fb.emit(opShiftL, a, b, dst) }
func (fb *FuncBuilder) SShiftR(a, b, dst Operand)         { fb.emit(opSShiftR, a, b, dst) }
func (fb *FuncBuilder) UShiftR(a, b, dst Operand)         { fb.emit(opUShiftR, a, b, dst) }
func (fb *FuncBuilder) Jump(label string)                 { fb.emit(opJump, BranchOp(label)) }
func (fb *FuncBuilder) JZ(a Operand, label string)        { fb.emit(opJZ, a, BranchOp(label)) }
func (fb *FuncBuilder) JNZ(a Operand, label string)       { fb.emit(opJNZ, a, BranchOp(label)) }
func (fb *FuncBuilder) JEQ(a, b Operand, label string)    { fb.emit(opJEQ, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JNE(a, b Operand, label string)    { fb.emit(opJNE, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JLT(a, b Operand, label string)    { fb.emit(opJLT, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JGE(a, b Operand, label string)    { fb.emit(opJGE, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JGT(a, b Operand, label string)    { fb.emit(opJGT, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JLE(a, b Operand, label string)    { fb.emit(opJLE, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JLTU(a, b Operand, label string)   { fb.emit(opJLTU, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JGEU(a, b Operand, label string)   { fb.emit(opJGEU, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JGTU(a, b Operand, label string)   { fb.emit(opJGTU, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JLEU(a, b Operand, label string)   { fb.emit(opJLEU, a, b, BranchOp(label)) }
func (fb *FuncBuilder) Return(v Operand)                  { fb.emit(opReturn, v) }
func (fb *FuncBuilder) ReturnZero()                       { fb.emit(opReturn, Zero()) }
func (fb *FuncBuilder) ReturnOne()                        { fb.emit(opReturn, Imm(1)) }
func (fb *FuncBuilder) Copy(src, dst Operand)             { fb.emit(opCopy, src, dst) }
func (fb *FuncBuilder) CopyB(src, dst Operand)            { fb.emit(opCopyB, src, dst) }
func (fb *FuncBuilder) ALoad(arr, idx, dst Operand)       { fb.emit(opALoad, arr, idx, dst) }
func (fb *FuncBuilder) ALoadS(arr, idx, dst Operand)      { fb.emit(opALoadS, arr, idx, dst) }
func (fb *FuncBuilder) ALoadB(arr, idx, dst Operand)      { fb.emit(opALoadB, arr, idx, dst) }
func (fb *FuncBuilder) AStore(arr, idx, val Operand)      { fb.emit(opAStore, arr, idx, val) }
func (fb *FuncBuilder) AStoreS(arr, idx, val Operand)     { fb.emit(opAStoreS, arr, idx, val) }
func (fb *FuncBuilder) AStoreB(arr, idx, val Operand)     { fb.emit(opAStoreB, arr, idx, val) }
func (fb *FuncBuilder) StreamChar(c Operand)              { fb.emit(opStreamChar, c) }
func (fb *FuncBuilder) StreamNum(n Operand)               { fb.emit(opStreamNum, n) }
func (fb *FuncBuilder) StreamStr(s Operand)               { fb.emit(opStreamStr, s) }
func (fb *FuncBuilder) StreamUnichar(u Operand)           { fb.emit(opStreamUnichar, u) }
func (fb *FuncBuilder) Gestalt(id, arg, dst Operand)      { fb.emit(opGestalt, id, arg, dst) }
func (fb *FuncBuilder) JumpAbs(addr Operand)              { fb.emit(opJumpAbs, addr) }
func (fb *FuncBuilder) Random(n, dst Operand)             { fb.emit(opRandom, n, dst) }
func (fb *FuncBuilder) SetRandom(s Operand)               { fb.emit(opSetRandom, s) }
func (fb *FuncBuilder) Quit()                             { fb.emit(opQuit) }
func (fb *FuncBuilder) Verify(dst Operand)                { fb.emit(opVerify, dst) }
func (fb *FuncBuilder) Restart()                          { fb.emit(opRestart) }
func (fb *FuncBuilder) Save(str, dst Operand)             { fb.emit(opSave, str, dst) }
func (fb *FuncBuilder) Restore(str, dst Operand)          { fb.emit(opRestore, str, dst) }
func (fb *FuncBuilder) Glk(sel, argc, dst Operand)        { fb.emit(opGlk, sel, argc, dst) }
func (fb *FuncBuilder) SetIOSys(sys, rock Operand)        { fb.emit(opSetIOSys, sys, rock) }
func (fb *FuncBuilder) CallF(fn string, dst Operand)      { fb.emit(opCallF, Sym(fn), dst) }
func (fb *FuncBuilder) CallFI(fn string, a0, dst Operand) { fb.emit(opCallFI, Sym(fn), a0, dst) }
func (fb *FuncBuilder) CallFII(fn string, a0, a1, dst Operand) {
	fb.emit(opCallFII, Sym(fn), a0, a1, dst)
}
func (fb *FuncBuilder) CallFIII(fn string, a0, a1, a2, dst Operand) {
	fb.emit(opCallFIII, Sym(fn), a0, a1, a2, dst)
}
func (fb *FuncBuilder) CallDyn(fnOp Operand, dst Operand) { fb.emit(opCallF, fnOp, dst) }
func (fb *FuncBuilder) CallDynI(fnOp, a0, dst Operand)    { fb.emit(opCallFI, fnOp, a0, dst) }
func (fb *FuncBuilder) MZero(cnt, addr Operand)           { fb.emit(opMZero, cnt, addr) }
func (fb *FuncBuilder) MCopy(cnt, src, dst Operand)       { fb.emit(opMCopy, cnt, src, dst) }
func (fb *FuncBuilder) NumToF(a, dst Operand)             { fb.emit(opNumToF, a, dst) }
func (fb *FuncBuilder) FToNumZ(a, dst Operand)            { fb.emit(opFToNumZ, a, dst) }
func (fb *FuncBuilder) FToNumN(a, dst Operand)            { fb.emit(opFToNumN, a, dst) }
func (fb *FuncBuilder) Floor(a, dst Operand)              { fb.emit(opFloor, a, dst) }
func (fb *FuncBuilder) FAdd(a, b, dst Operand)            { fb.emit(opFAdd, a, b, dst) }
func (fb *FuncBuilder) FSub(a, b, dst Operand)            { fb.emit(opFSub, a, b, dst) }
func (fb *FuncBuilder) FMul(a, b, dst Operand)            { fb.emit(opFMul, a, b, dst) }
func (fb *FuncBuilder) FDiv(a, b, dst Operand)            { fb.emit(opFDiv, a, b, dst) }
func (fb *FuncBuilder) FSqrt(a, dst Operand)              { fb.emit(opFSqrt, a, dst) }
func (fb *FuncBuilder) FPow(a, b, dst Operand)            { fb.emit(opFPow, a, b, dst) }
func (fb *FuncBuilder) JFLt(a, b Operand, label string)   { fb.emit(opJFLt, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JFLe(a, b Operand, label string)   { fb.emit(opJFLe, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JFGt(a, b Operand, label string)   { fb.emit(opJFGt, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JFGe(a, b Operand, label string)   { fb.emit(opJFGe, a, b, BranchOp(label)) }
func (fb *FuncBuilder) JFEq(a, b, tol Operand, label string) {
	fb.emit(opJFEq, a, b, tol, BranchOp(label))
}
func (fb *FuncBuilder) JFNe(a, b, tol Operand, label string) {
	fb.emit(opJFNe, a, b, tol, BranchOp(label))
}

// CallArgs calls fn with 0..N arguments, storing result in dst.
// Arguments must not reference the VM stack (use locals/consts/addrs).
func (fb *FuncBuilder) CallArgs(fn string, args []Operand, dst Operand) {
	switch len(args) {
	case 0:
		fb.CallF(fn, dst)
	case 1:
		fb.CallFI(fn, args[0], dst)
	case 2:
		fb.CallFII(fn, args[0], args[1], dst)
	case 3:
		fb.CallFIII(fn, args[0], args[1], args[2], dst)
	default:
		for i := len(args) - 1; i >= 0; i-- {
			fb.Copy(args[i], Stack())
		}
		fb.emit(opCall, Sym(fn), Imm(int32(len(args))), dst)
	}
}

// CallGlk calls Glk selector sel with arguments pushed in Glulx convention (reverse order).
// Arguments must not reference the VM stack.
func (fb *FuncBuilder) CallGlk(sel uint32, args []Operand, dst Operand) {
	for i := len(args) - 1; i >= 0; i-- {
		fb.Copy(args[i], Stack())
	}
	fb.Glk(ImmU32(sel), Imm(int32(len(args))), dst)
}

type romBlob struct {
	symbol string
	data   []byte
	refs   []funcSymPatch // offsets inside data to patch with 32-bit symbol addresses
}

type bssItem struct {
	symbol string
	bytes  uint32
}

type ramWord struct {
	symbol string
	value  uint32
}

// StoryAssembler links functions, ROM strings/tables, initialized RAM, and BSS into a Glulx 3.1.2 image.
type StoryAssembler struct {
	funcs         []*FuncBuilder
	printStrs     map[string]string // text -> symbol
	printStrOrder []string
	romBlobs      []*romBlob
	ramWords      []ramWord
	bssItems      []bssItem
}

func NewStoryAssembler() *StoryAssembler {
	return &StoryAssembler{
		printStrs: make(map[string]string),
	}
}

func (sa *StoryAssembler) AddFunc(fb *FuncBuilder) {
	sa.funcs = append(sa.funcs, fb)
}

// InternPrintStr adds a ROM Glulx string object (0xE0 ASCII or 0xE2 UTF-32) and returns its symbol.
func (sa *StoryAssembler) InternPrintStr(text string) string {
	if sym, ok := sa.printStrs[text]; ok {
		return sym
	}
	sym := fmt.Sprintf("pstr_%d", len(sa.printStrOrder))
	sa.printStrs[text] = sym
	sa.printStrOrder = append(sa.printStrOrder, text)
	return sym
}

// EmitPrintLit emits @streamstr for non-empty text (optimized to StreamChar for 1 ASCII char).
func (sa *StoryAssembler) EmitPrintLit(fb *FuncBuilder, text string) {
	if text == "" {
		return
	}
	if len(text) == 1 && text[0] < 0x80 {
		fb.StreamChar(Imm(int32(text[0])))
		return
	}
	sym := sa.InternPrintStr(text)
	fb.StreamStr(Sym(sym))
}

func (sa *StoryAssembler) AddROMWords(sym string, words []uint32) {
	data := make([]byte, len(words)*4)
	for i, w := range words {
		binary.BigEndian.PutUint32(data[i*4:i*4+4], w)
	}
	sa.romBlobs = append(sa.romBlobs, &romBlob{symbol: sym, data: data})
}

func (sa *StoryAssembler) AddROMBytes(sym string, b []byte) {
	cp := make([]byte, len(b))
	copy(cp, b)
	sa.romBlobs = append(sa.romBlobs, &romBlob{symbol: sym, data: cp})
}

// AddROMSymTable creates a ROM array of 32-bit addresses resolved from symbol names ("" -> 0).
func (sa *StoryAssembler) AddROMSymTable(sym string, targets []string) {
	data := make([]byte, len(targets)*4)
	var refs []funcSymPatch
	for i, t := range targets {
		if t != "" {
			refs = append(refs, funcSymPatch{offset: i * 4, symbol: t})
		}
	}
	sa.romBlobs = append(sa.romBlobs, &romBlob{symbol: sym, data: data, refs: refs})
}

func (sa *StoryAssembler) AddRAMWord(sym string, initVal uint32) {
	sa.ramWords = append(sa.ramWords, ramWord{symbol: sym, value: initVal})
}

func (sa *StoryAssembler) AddBSSWords(sym string, count int) {
	if count < 1 {
		count = 1
	}
	sa.bssItems = append(sa.bssItems, bssItem{symbol: sym, bytes: uint32(count * 4)})
}

func (sa *StoryAssembler) AddBSSBytes(sym string, count int) {
	if count < 4 {
		count = 4
	}
	sa.bssItems = append(sa.bssItems, bssItem{symbol: sym, bytes: uint32(count)})
}

func alignUp(v, align uint32) uint32 {
	rem := v % align
	if rem == 0 {
		return v
	}
	return v + (align - rem)
}

func encodeGlulxString(s string) []byte {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] == 0 || s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		b := make([]byte, len(s)+2)
		b[0] = 0xE0
		copy(b[1:], s)
		b[len(s)+1] = 0x00
		return b
	}
	runes := []rune(s)
	var buf bytes.Buffer
	buf.Write([]byte{0xE2, 0x00, 0x00, 0x00})
	var tmp [4]byte
	for _, r := range runes {
		if r == 0 {
			continue
		}
		binary.BigEndian.PutUint32(tmp[:], uint32(r))
		buf.Write(tmp[:])
	}
	buf.Write([]byte{0, 0, 0, 0})
	return buf.Bytes()
}

func (sa *StoryAssembler) Build(startFunc string) ([]byte, error) {
	var rom bytes.Buffer
	// Reserve 36-byte Glulx header
	rom.Write(make([]byte, 36))

	symbols := make(map[string]uint32)
	addSym := func(name string, addr uint32) error {
		if name == "" {
			return nil
		}
		if _, exists := symbols[name]; exists {
			return fmt.Errorf("duplicate symbol %q", name)
		}
		symbols[name] = addr
		return nil
	}

	type emittedFunc struct {
		base    uint32
		patches []funcSymPatch
	}
	var emittedFuncs []emittedFunc

	// 1. ROM Functions
	for _, fb := range sa.funcs {
		for rom.Len()%4 != 0 {
			rom.WriteByte(0)
		}
		base := uint32(rom.Len())
		if err := addSym(fb.Name, base); err != nil {
			return nil, err
		}
		code, err := fb.finalize()
		if err != nil {
			return nil, err
		}
		rom.Write(code)
		emittedFuncs = append(emittedFuncs, emittedFunc{base: base, patches: fb.symPatches})
	}

	// 2. ROM Print Strings
	for _, text := range sa.printStrOrder {
		sym := sa.printStrs[text]
		addr := uint32(rom.Len())
		if err := addSym(sym, addr); err != nil {
			return nil, err
		}
		rom.Write(encodeGlulxString(text))
	}

	// 3. ROM Blobs & Pointer Tables
	type blobEmit struct {
		base uint32
		refs []funcSymPatch
	}
	var blobEmits []blobEmit
	for _, rb := range sa.romBlobs {
		for rom.Len()%4 != 0 {
			rom.WriteByte(0)
		}
		base := uint32(rom.Len())
		if err := addSym(rb.symbol, base); err != nil {
			return nil, err
		}
		rom.Write(rb.data)
		blobEmits = append(blobEmits, blobEmit{base: base, refs: rb.refs})
	}

	// Pad ROM to 256-byte boundary -> RAMSTART
	for rom.Len()%256 != 0 {
		rom.WriteByte(0)
	}
	ramStart := uint32(rom.Len())

	// 4. Initialized RAM words
	for _, rw := range sa.ramWords {
		for rom.Len()%4 != 0 {
			rom.WriteByte(0)
		}
		addr := uint32(rom.Len())
		if err := addSym(rw.symbol, addr); err != nil {
			return nil, err
		}
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], rw.value)
		rom.Write(b[:])
	}

	// Pad initialized RAM to 256-byte boundary -> EXTSTART (file length)
	for rom.Len()%256 != 0 {
		rom.WriteByte(0)
	}
	extStart := uint32(rom.Len())

	// 5. BSS (zero-initialized RAM allocated above EXTSTART)
	bssAddr := extStart
	for _, bi := range sa.bssItems {
		bssAddr = alignUp(bssAddr, 4)
		if err := addSym(bi.symbol, bssAddr); err != nil {
			return nil, err
		}
		bssAddr += bi.bytes
	}
	endMem := alignUp(bssAddr, 256)
	if endMem < extStart {
		endMem = extStart
	}

	startAddr, ok := symbols[startFunc]
	if !ok {
		return nil, fmt.Errorf("start function %q not found", startFunc)
	}

	story := rom.Bytes()
	if uint32(len(story)) != extStart {
		return nil, fmt.Errorf("internal size mismatch %d != %d", len(story), extStart)
	}

	// Patch function symbol references
	for _, ef := range emittedFuncs {
		for _, p := range ef.patches {
			target, ok := symbols[p.symbol]
			if !ok {
				return nil, fmt.Errorf("unresolved symbol %q referenced in function", p.symbol)
			}
			off := int(ef.base) + p.offset
			binary.BigEndian.PutUint32(story[off:off+4], target)
		}
	}

	// Patch ROM blob pointer references
	for _, be := range blobEmits {
		for _, p := range be.refs {
			target, ok := symbols[p.symbol]
			if !ok {
				return nil, fmt.Errorf("unresolved symbol %q in ROM table", p.symbol)
			}
			off := int(be.base) + p.offset
			binary.BigEndian.PutUint32(story[off:off+4], target)
		}
	}

	// Write Glulx 3.1.2 header
	copy(story[0:4], "Glul")
	binary.BigEndian.PutUint32(story[0x04:0x08], glulxVersion)
	binary.BigEndian.PutUint32(story[0x08:0x0C], ramStart)
	binary.BigEndian.PutUint32(story[0x0C:0x10], extStart)
	binary.BigEndian.PutUint32(story[0x10:0x14], endMem)
	binary.BigEndian.PutUint32(story[0x14:0x18], glulxStackSize)
	binary.BigEndian.PutUint32(story[0x18:0x1C], startAddr)
	binary.BigEndian.PutUint32(story[0x1C:0x20], 0) // DECODINGTBL
	binary.BigEndian.PutUint32(story[0x20:0x24], 0) // CHECKSUM placeholder

	// Compute Glulx checksum: uint32 sum over all 32-bit words of [0 .. EXTSTART)
	var sum uint32
	for i := 0; i < len(story); i += 4 {
		sum += binary.BigEndian.Uint32(story[i : i+4])
	}
	binary.BigEndian.PutUint32(story[0x20:0x24], sum)

	return story, nil
}

// PackUTF32String returns a ROM word slice `[runeCount, r0, r1, ..., 0]` for a string value.
func PackUTF32String(s string) []uint32 {
	runes := []rune(strings.ReplaceAll(s, "\r\n", "\n"))
	words := make([]uint32, 0, len(runes)+2)
	words = append(words, uint32(len(runes)))
	for _, r := range runes {
		words = append(words, uint32(r))
	}
	words = append(words, 0)
	return words
}
