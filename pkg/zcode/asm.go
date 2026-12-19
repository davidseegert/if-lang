package zcode

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"
)

// Variable numbers in Z-machine instructions:
// 0 = top of hardware stack (sp)
// 1..15 = local variables L0..L14
// 16..255 = global variables G0..G239
const (
	VarSP byte = 0
)

// LocalVar returns the Z-machine variable number (1..15) for local index 0..14.
func LocalVar(idx int) byte {
	if idx < 0 || idx > 14 {
		panic(fmt.Sprintf("local variable index %d out of range 0..14", idx))
	}
	return byte(1 + idx)
}

// GlobalVar returns the Z-machine variable number (16..255) for global index 0..239.
func GlobalVar(idx int) byte {
	if idx < 0 || idx > 239 {
		panic(fmt.Sprintf("global variable index %d out of range 0..239", idx))
	}
	return byte(16 + idx)
}

// OpKind represents the Z-machine operand type encoding.
type OpKind uint8

const (
	OpLarge OpKind = 0 // 2-byte constant
	OpSmall OpKind = 1 // 1-byte constant
	OpVar   OpKind = 2 // 1-byte variable number
)

// Operand represents an instruction operand, optionally referencing a linker symbol.
type Operand struct {
	Kind     OpKind
	Value    uint16
	Symbol   string
	IsPacked bool // if true and Symbol != "", patch with packed address (byteAddr / divisor)
}

func Imm(v int) Operand {
	uv := uint16(int16(v))
	if uv <= 255 {
		return Operand{Kind: OpSmall, Value: uv}
	}
	return Operand{Kind: OpLarge, Value: uv}
}

func ImmU16(v uint16) Operand {
	if v <= 255 {
		return Operand{Kind: OpSmall, Value: v}
	}
	return Operand{Kind: OpLarge, Value: v}
}

func ImmLarge(v uint16) Operand {
	return Operand{Kind: OpLarge, Value: v}
}

func ImmSmall(v byte) Operand {
	return Operand{Kind: OpSmall, Value: uint16(v)}
}

func Var(v byte) Operand {
	return Operand{Kind: OpVar, Value: uint16(v)}
}

func SymAddr(name string) Operand {
	return Operand{Kind: OpLarge, Symbol: name, IsPacked: false}
}

func SymPacked(name string) Operand {
	return Operand{Kind: OpLarge, Symbol: name, IsPacked: true}
}

type DictEntry struct {
	Key  [6]byte
	Data uint16
}

type symbolPatch struct {
	offset   int
	symbol   string
	isPacked bool
}

type branchPatch struct {
	patchOffset int // byte offset of the 2-byte branch field inside routine body
	afterOffset int // byte offset immediately after the 2-byte branch field
	label       string
	branchTrue  bool
}

type jumpPatch struct {
	patchOffset int // byte offset of the 2-byte jump offset inside routine body
	afterOffset int
	label       string
}

// RoutineBuilder accumulates Z-machine instructions for a single routine.
type RoutineBuilder struct {
	Name      string
	NumLocals int
	ZSCII     *ZSCIITable
	code      []byte
	labels    map[string]int
	branches  []branchPatch
	jumps     []jumpPatch
	symFixups []symbolPatch
	nextLabel int
}

func NewRoutineBuilder(name string, numLocals int, zscii *ZSCIITable) *RoutineBuilder {
	if numLocals < 0 || numLocals > 15 {
		panic(fmt.Sprintf("routine %q: numLocals=%d exceeds 15", name, numLocals))
	}
	return &RoutineBuilder{
		Name:      name,
		NumLocals: numLocals,
		ZSCII:     zscii,
		labels:    make(map[string]int),
	}
}

func (rb *RoutineBuilder) NewLabel(prefix string) string {
	rb.nextLabel++
	return fmt.Sprintf("%s_%d", prefix, rb.nextLabel)
}

func (rb *RoutineBuilder) Label(name string) {
	if _, exists := rb.labels[name]; exists {
		panic(fmt.Sprintf("duplicate label %q in routine %q", name, rb.Name))
	}
	rb.labels[name] = len(rb.code)
}

func (rb *RoutineBuilder) emitByte(b byte) {
	rb.code = append(rb.code, b)
}

func (rb *RoutineBuilder) emitU16(v uint16) {
	rb.code = append(rb.code, byte(v>>8), byte(v))
}

func (rb *RoutineBuilder) emitOperand(op Operand) {
	switch op.Kind {
	case OpSmall, OpVar:
		rb.emitByte(byte(op.Value))
	case OpLarge:
		if op.Symbol != "" {
			rb.symFixups = append(rb.symFixups, symbolPatch{
				offset:   len(rb.code),
				symbol:   op.Symbol,
				isPacked: op.IsPacked,
			})
		}
		rb.emitU16(op.Value)
	default:
		panic(fmt.Sprintf("unknown operand kind %d", op.Kind))
	}
}

func (rb *RoutineBuilder) emitBranch(branchTrue bool, label string) {
	rb.branches = append(rb.branches, branchPatch{
		patchOffset: len(rb.code),
		afterOffset: len(rb.code) + 2,
		label:       label,
		branchTrue:  branchTrue,
	})
	rb.emitU16(0)
}

// 0OP instructions

func (rb *RoutineBuilder) RTrue()     { rb.emitByte(0xB0) }
func (rb *RoutineBuilder) RFalse()    { rb.emitByte(0xB1) }
func (rb *RoutineBuilder) Restart()   { rb.emitByte(0xB7) }
func (rb *RoutineBuilder) RetPopped() { rb.emitByte(0xB8) }
func (rb *RoutineBuilder) Quit()      { rb.emitByte(0xBA) }
func (rb *RoutineBuilder) NewLine()   { rb.emitByte(0xBB) }

func (rb *RoutineBuilder) PrintLiteral(s string) {
	rb.emitByte(0xB2)
	rb.code = append(rb.code, rb.ZSCII.EncodeZString(s)...)
}

// 1OP instructions

func (rb *RoutineBuilder) emit1OP(opcode byte, op Operand) {
	opByte := byte(0x80) | (byte(op.Kind) << 4) | (opcode & 0x0F)
	rb.emitByte(opByte)
	rb.emitOperand(op)
}

func (rb *RoutineBuilder) Jz(op Operand, branchTrue bool, label string) {
	rb.emit1OP(0x00, op)
	rb.emitBranch(branchTrue, label)
}

func (rb *RoutineBuilder) Ret(op Operand) {
	rb.emit1OP(0x0B, op)
}

func (rb *RoutineBuilder) Jump(label string) {
	rb.emitByte(0x8C) // 1OP opcode 0x0C with large (2-byte signed) constant
	rb.jumps = append(rb.jumps, jumpPatch{
		patchOffset: len(rb.code),
		afterOffset: len(rb.code) + 2,
		label:       label,
	})
	rb.emitU16(0)
}

func (rb *RoutineBuilder) PrintPAddr(packed Operand) {
	rb.emit1OP(0x0D, packed)
}

func (rb *RoutineBuilder) LoadVarRef(varNum byte, store byte) {
	rb.emit1OP(0x0E, ImmSmall(varNum))
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Call1N(routine Operand) {
	rb.emit1OP(0x0F, routine)
}

func (rb *RoutineBuilder) Call1S(routine Operand, store byte) {
	rb.emit1OP(0x08, routine)
	rb.emitByte(store)
}

// 2OP instructions

func (rb *RoutineBuilder) emit2OP(opcode byte, ops ...Operand) {
	if len(ops) == 2 && ops[0].Kind != OpLarge && ops[1].Kind != OpLarge {
		var b byte = opcode & 0x1F
		if ops[0].Kind == OpVar {
			b |= 0x40
		}
		if ops[1].Kind == OpVar {
			b |= 0x20
		}
		rb.emitByte(b)
		rb.emitOperand(ops[0])
		rb.emitOperand(ops[1])
		return
	}
	rb.emitVAR(0xC0|(opcode&0x1F), ops...)
}

func (rb *RoutineBuilder) emitVAR(fullOpcode byte, ops ...Operand) {
	if len(ops) > 4 {
		panic(fmt.Sprintf("emitVAR: too many operands (%d) for %02X", len(ops), fullOpcode))
	}
	rb.emitByte(fullOpcode)
	var types byte = 0xFF
	for i, op := range ops {
		shift := uint(6 - i*2)
		types &^= 0x03 << shift
		types |= byte(op.Kind&0x03) << shift
	}
	rb.emitByte(types)
	for _, op := range ops {
		rb.emitOperand(op)
	}
}

func (rb *RoutineBuilder) emitVAR2(fullOpcode byte, ops ...Operand) {
	if len(ops) > 8 {
		panic(fmt.Sprintf("emitVAR2: too many operands (%d) for %02X", len(ops), fullOpcode))
	}
	rb.emitByte(fullOpcode)
	var types [2]byte = [2]byte{0xFF, 0xFF}
	for i, op := range ops {
		byteIdx := i / 4
		shift := uint(6 - (i%4)*2)
		types[byteIdx] &^= 0x03 << shift
		types[byteIdx] |= byte(op.Kind&0x03) << shift
	}
	rb.emitByte(types[0])
	rb.emitByte(types[1])
	for _, op := range ops {
		rb.emitOperand(op)
	}
}

func (rb *RoutineBuilder) Je(a, b Operand, branchTrue bool, label string) {
	rb.emit2OP(0x01, a, b)
	rb.emitBranch(branchTrue, label)
}

func (rb *RoutineBuilder) JeMany(branchTrue bool, label string, ops ...Operand) {
	if len(ops) < 2 || len(ops) > 4 {
		panic("JeMany requires 2..4 operands")
	}
	rb.emit2OP(0x01, ops...)
	rb.emitBranch(branchTrue, label)
}

func (rb *RoutineBuilder) Jl(a, b Operand, branchTrue bool, label string) {
	rb.emit2OP(0x02, a, b)
	rb.emitBranch(branchTrue, label)
}

func (rb *RoutineBuilder) Jg(a, b Operand, branchTrue bool, label string) {
	rb.emit2OP(0x03, a, b)
	rb.emitBranch(branchTrue, label)
}

func (rb *RoutineBuilder) Or(a, b Operand, store byte) {
	rb.emit2OP(0x08, a, b)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) And(a, b Operand, store byte) {
	rb.emit2OP(0x09, a, b)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Store(varNum byte, val Operand) {
	// Z-machine `store` takes variable number by reference as operand 0 (small constant).
	rb.emit2OP(0x0D, ImmSmall(varNum), val)
}

func (rb *RoutineBuilder) LoadW(arr, idx Operand, store byte) {
	rb.emit2OP(0x0F, arr, idx)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) LoadB(arr, idx Operand, store byte) {
	rb.emit2OP(0x10, arr, idx)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Add(a, b Operand, store byte) {
	rb.emit2OP(0x14, a, b)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Sub(a, b Operand, store byte) {
	rb.emit2OP(0x15, a, b)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Mul(a, b Operand, store byte) {
	rb.emit2OP(0x16, a, b)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Div(a, b Operand, store byte) {
	rb.emit2OP(0x17, a, b)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Mod(a, b Operand, store byte) {
	rb.emit2OP(0x18, a, b)
	rb.emitByte(store)
}

// VAR / EXT instructions

func (rb *RoutineBuilder) CallS(routine Operand, store byte, args ...Operand) {
	ops := append([]Operand{routine}, args...)
	if len(ops) <= 4 {
		rb.emitVAR(0xE0, ops...)
	} else {
		rb.emitVAR2(0xEC, ops...)
	}
	rb.emitByte(store)
}

func (rb *RoutineBuilder) CallN(routine Operand, args ...Operand) {
	ops := append([]Operand{routine}, args...)
	if len(ops) <= 4 {
		rb.emitVAR(0xF9, ops...)
	} else {
		rb.emitVAR2(0xFA, ops...)
	}
}

func (rb *RoutineBuilder) StoreW(arr, idx, val Operand) {
	rb.emitVAR(0xE1, arr, idx, val)
}

func (rb *RoutineBuilder) StoreB(arr, idx, val Operand) {
	rb.emitVAR(0xE2, arr, idx, val)
}

func (rb *RoutineBuilder) ARead(textBuf, parseBuf Operand, store byte) {
	rb.emitVAR(0xE4, textBuf, parseBuf)
	rb.emitByte(store)
}

// Screen model opcodes (v4+ VAR opcodes).
func (rb *RoutineBuilder) SplitWindow(lines Operand) {
	rb.emitVAR(0xEA, lines) // VAR:0x0A split_window
}

func (rb *RoutineBuilder) SetWindow(win Operand) {
	rb.emitVAR(0xEB, win) // VAR:0x0B set_window
}

func (rb *RoutineBuilder) EraseWindow(win Operand) {
	rb.emitVAR(0xED, win) // VAR:0x0D erase_window
}

func (rb *RoutineBuilder) EraseLine(mode Operand) {
	rb.emitVAR(0xEE, mode) // VAR:0x0E erase_line
}

func (rb *RoutineBuilder) SetCursor(row, col Operand) {
	rb.emitVAR(0xEF, row, col) // VAR:0x0F set_cursor (row, col)
}

func (rb *RoutineBuilder) PrintChar(zscii Operand) {
	rb.emitVAR(0xE5, zscii)
}

func (rb *RoutineBuilder) PrintNum(num Operand) {
	rb.emitVAR(0xE6, num)
}

// SetTextStyle sets the current Z-machine text style flags (VAR:0x11):
// 0=roman, 1=reverse, 2=bold, 4=italic, 8=fixed pitch.
func (rb *RoutineBuilder) SetTextStyle(style Operand) {
	rb.emitVAR(0xF1, style)
}

// SetColour sets foreground/background Z-machine colours (2OP:0x1B, v5+),
// where 1 is the interpreter default and 2..12 are the standard palette.
func (rb *RoutineBuilder) SetColour(fg, bg Operand) {
	rb.emit2OP(0x1B, fg, bg)
}

func (rb *RoutineBuilder) Random(maxVal Operand, store byte) {
	rb.emitVAR(0xE7, maxVal)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Push(val Operand) {
	rb.emitVAR(0xE8, val)
}

func (rb *RoutineBuilder) Pull(varNum byte) {
	// In v5/v8, pull takes variable number by reference as a small constant.
	rb.emitVAR(0xE9, ImmSmall(varNum))
}

func (rb *RoutineBuilder) Tokenise(textBuf, parseBuf Operand) {
	rb.emitVAR(0xFB, textBuf, parseBuf)
}

func (rb *RoutineBuilder) Save(store byte) {
	rb.emitByte(0xBE)
	rb.emitByte(0x00)
	rb.emitByte(0xFF)
	rb.emitByte(store)
}

func (rb *RoutineBuilder) Restore(store byte) {
	rb.emitByte(0xBE)
	rb.emitByte(0x01)
	rb.emitByte(0xFF)
	rb.emitByte(store)
}

// resolveLocalBranches patches all internal branch and jump offsets inside the routine.
func (rb *RoutineBuilder) resolveLocalBranches() error {
	for _, br := range rb.branches {
		target, ok := rb.labels[br.label]
		if !ok {
			return fmt.Errorf("routine %q: undefined branch label %q", rb.Name, br.label)
		}
		offset := target - br.afterOffset + 2
		if offset < -8192 || offset > 8191 {
			return fmt.Errorf("routine %q: branch offset %d out of 14-bit signed range for label %q", rb.Name, offset, br.label)
		}
		if offset == 0 || offset == 1 {
			return fmt.Errorf("routine %q: branch offset %d collides with rfalse/rtrue encoding for label %q", rb.Name, offset, br.label)
		}
		u := uint16(offset) & 0x3FFF
		if br.branchTrue {
			u |= 0x8000
		}
		// bit 6 = 0 => 2-byte offset
		rb.code[br.patchOffset] = byte(u >> 8)
		rb.code[br.patchOffset+1] = byte(u)
	}
	for _, jp := range rb.jumps {
		target, ok := rb.labels[jp.label]
		if !ok {
			return fmt.Errorf("routine %q: undefined jump label %q", rb.Name, jp.label)
		}
		offset := target - jp.afterOffset + 2
		if offset < -32768 || offset > 32767 {
			return fmt.Errorf("routine %q: jump offset %d out of 16-bit signed range for label %q", rb.Name, offset, jp.label)
		}
		u := uint16(int16(offset))
		rb.code[jp.patchOffset] = byte(u >> 8)
		rb.code[jp.patchOffset+1] = byte(u)
	}
	return nil
}

// StoryAssembler lays out Dynamic, Static, and High memory for a v5 or v8 story file.
type StoryAssembler struct {
	Version int
	ZSCII   *ZSCIITable
	Serial  string

	dynamicBuf []byte
	staticBuf  []byte
	highBuf    []byte

	dictEntries []DictEntry

	symbols     map[string]int // symbol -> byte address in final story file
	dynPatches  []symbolPatch
	statPatches []symbolPatch
	routines    []*RoutineBuilder
	highStrings []highStringItem

	// Fixed header/dynamic addresses
	globalsAddr  int
	objTableAddr int
	dictAddr     int
	hdrExtAddr   int
	unicodeAddr  int
	staticBase   int
	highBase     int
}

type highStringItem struct {
	symbol string
	zbytes []byte
}

func NewStoryAssembler(version int, zscii *ZSCIITable) (*StoryAssembler, error) {
	if version != 5 && version != 8 {
		return nil, fmt.Errorf("unsupported Z-machine version %d (must be 5 or 8)", version)
	}
	sa := &StoryAssembler{
		Version: version,
		ZSCII:   zscii,
		Serial:  "261209",
		symbols: make(map[string]int),
	}

	// 1. 64-byte Header ($0000..$003F)
	sa.dynamicBuf = make([]byte, 64)

	// 2. Global variables table ($0040..$021F = 240 words = 480 bytes)
	sa.globalsAddr = len(sa.dynamicBuf)
	sa.dynamicBuf = append(sa.dynamicBuf, make([]byte, 480)...)

	// 3. Minimal valid object table (63 default prop words = 126 bytes + 1 dummy 14-byte object + 2-byte empty prop table)
	sa.objTableAddr = len(sa.dynamicBuf)
	objPropDefaults := make([]byte, 126)
	sa.dynamicBuf = append(sa.dynamicBuf, objPropDefaults...)
	dummyPropAddr := len(sa.dynamicBuf) + 14
	dummyObj := make([]byte, 14)
	binary.BigEndian.PutUint16(dummyObj[12:14], uint16(dummyPropAddr))
	sa.dynamicBuf = append(sa.dynamicBuf, dummyObj...)
	sa.dynamicBuf = append(sa.dynamicBuf, 0, 0) // empty property table

	return sa, nil
}

func (sa *StoryAssembler) Divisor() int {
	if sa.Version == 8 {
		return 8
	}
	return 4
}

func (sa *StoryAssembler) MaxFileSize() int {
	if sa.Version == 8 {
		return 524280
	}
	return 262140
}

func alignUp(n, align int) int {
	rem := n % align
	if rem == 0 {
		return n
	}
	return n + (align - rem)
}

// AllocDynamic allocates size bytes in dynamic RAM, returning its byte address and defining sym if non-empty.
func (sa *StoryAssembler) AllocDynamic(sym string, size, align int) int {
	if align > 1 {
		for len(sa.dynamicBuf)%align != 0 {
			sa.dynamicBuf = append(sa.dynamicBuf, 0)
		}
	}
	addr := len(sa.dynamicBuf)
	sa.dynamicBuf = append(sa.dynamicBuf, make([]byte, size)...)
	if sym != "" {
		sa.symbols[sym] = addr
	}
	return addr
}

// WriteDynamicU16 writes a big-endian uint16 at dynamic byte address.
func (sa *StoryAssembler) WriteDynamicU16(addr int, v uint16) {
	binary.BigEndian.PutUint16(sa.dynamicBuf[addr:addr+2], v)
}

// WriteDynamicBytes copies bytes into dynamic memory at addr.
func (sa *StoryAssembler) WriteDynamicBytes(addr int, data []byte) {
	copy(sa.dynamicBuf[addr:addr+len(data)], data)
}

// AllocStatic appends static bytes and returns the offset inside staticBuf (NOT yet offset by staticBase).
// Register symbols via StaticSymbol after or use StaticBuilder for cleaner table construction.
func (sa *StoryAssembler) AllocStatic(sym string, data []byte, align int) int {
	if align > 1 {
		for len(sa.staticBuf)%align != 0 {
			sa.staticBuf = append(sa.staticBuf, 0)
		}
	}
	off := len(sa.staticBuf)
	sa.staticBuf = append(sa.staticBuf, data...)
	if sym != "" {
		sa.symbols[sym] = -1 - off // negative sentinel resolved once staticBase is known
	}
	return off
}

// AllocStaticZero reserves size zero bytes in static memory and returns its static-relative offset.
func (sa *StoryAssembler) AllocStaticZero(sym string, size, align int) int {
	return sa.AllocStatic(sym, make([]byte, size), align)
}

// PatchStaticSymbol records a symbol fixup at static-relative offset.
func (sa *StoryAssembler) PatchStaticSymbol(staticOff int, symbol string, isPacked bool) {
	sa.statPatches = append(sa.statPatches, symbolPatch{
		offset:   staticOff,
		symbol:   symbol,
		isPacked: isPacked,
	})
}

// WriteStaticU16 writes a big-endian uint16 at a static-relative offset.
func (sa *StoryAssembler) WriteStaticU16(staticOff int, v uint16) {
	binary.BigEndian.PutUint16(sa.staticBuf[staticOff:staticOff+2], v)
}

// WriteStaticByte writes a byte at a static-relative offset.
func (sa *StoryAssembler) WriteStaticByte(staticOff int, v byte) {
	sa.staticBuf[staticOff] = v
}

// AddDictEntry registers a dictionary entry.
func (sa *StoryAssembler) AddDictEntry(key [6]byte, data uint16) {
	sa.dictEntries = append(sa.dictEntries, DictEntry{Key: key, Data: data})
}

// AddHighString registers a string to be placed in High Memory (accessible via packed address).
func (sa *StoryAssembler) AddHighString(sym, text string) {
	sa.highStrings = append(sa.highStrings, highStringItem{
		symbol: sym,
		zbytes: sa.ZSCII.EncodeZString(text),
	})
}

// AddRoutine registers a routine builder.
func (sa *StoryAssembler) AddRoutine(rb *RoutineBuilder) {
	sa.routines = append(sa.routines, rb)
}

// Build finalizes Dynamic, Static, and High memory, resolves all symbols and checksum, and returns the story bytes.
func (sa *StoryAssembler) Build(mainRoutineSym string) ([]byte, error) {
	// 1. Place Header Extension Table, Unicode Table, and Dictionary at the start of Static Memory
	// so static allocations retain their exact relative offset if we put metadata BEFORE or AFTER?
	// Note: symbols stored as negative sentinels (-1 - off) correspond to offsets in sa.staticBuf.
	// So we MUST append Header Extension, Unicode Table, and Dictionary AT THE END of sa.staticBuf
	// (or build them first before any user static allocations). Appending them at the end keeps all
	// earlier static-relative offsets intact!

	// Header Extension Table: 4 words (count=3, mouseX=0, mouseY=0, unicodeTableAddr)
	for len(sa.staticBuf)%2 != 0 {
		sa.staticBuf = append(sa.staticBuf, 0)
	}
	hdrExtRel := len(sa.staticBuf)
	sa.staticBuf = append(sa.staticBuf, 0, 3, 0, 0, 0, 0, 0, 0)

	uniRel := len(sa.staticBuf)
	uniBytes := sa.ZSCII.BuildUnicodeTableBytes()
	sa.staticBuf = append(sa.staticBuf, uniBytes...)

	// Dictionary
	dictRel := len(sa.staticBuf)
	sort.Slice(sa.dictEntries, func(i, j int) bool {
		return bytes.Compare(sa.dictEntries[i].Key[:], sa.dictEntries[j].Key[:]) < 0
	})
	// Check for duplicate keys
	for i := 1; i < len(sa.dictEntries); i++ {
		if sa.dictEntries[i].Key == sa.dictEntries[i-1].Key {
			return nil, fmt.Errorf("internal error: duplicate dictionary key %x", sa.dictEntries[i].Key)
		}
	}

	dictHeader := make([]byte, 4)
	dictHeader[0] = 0 // 0 word separators
	dictHeader[1] = 8 // 8 bytes per entry (6 Z-text + 2 data)
	binary.BigEndian.PutUint16(dictHeader[2:4], uint16(len(sa.dictEntries)))
	sa.staticBuf = append(sa.staticBuf, dictHeader...)
	for _, de := range sa.dictEntries {
		sa.staticBuf = append(sa.staticBuf, de.Key[:]...)
		var db [2]byte
		binary.BigEndian.PutUint16(db[:], de.Data)
		sa.staticBuf = append(sa.staticBuf, db[:]...)
	}

	// 2. Finalize staticBase and resolve static symbol addresses
	sa.staticBase = len(sa.dynamicBuf)
	sa.hdrExtAddr = sa.staticBase + hdrExtRel
	sa.unicodeAddr = sa.staticBase + uniRel
	sa.dictAddr = sa.staticBase + dictRel
	binary.BigEndian.PutUint16(sa.staticBuf[hdrExtRel+6:hdrExtRel+8], uint16(sa.unicodeAddr))

	for k, v := range sa.symbols {
		if v < 0 {
			rel := -1 - v
			sa.symbols[k] = sa.staticBase + rel
		}
	}

	staticEnd := sa.staticBase + len(sa.staticBuf)
	divisor := sa.Divisor()
	sa.highBase = alignUp(staticEnd, divisor)

	// Bootstrap stub at highBase (4 bytes: call_1n <main_packed>, quit) must stay < 0x10000
	if sa.highBase+4 > 0xFFFF {
		return nil, fmt.Errorf("dynamic + static memory (%d bytes, highBase=0x%X) exceeds Z-machine 64 KB addressable limit (0xFFFF)", staticEnd, sa.highBase)
	}

	// 3. Emit High Memory:
	// First, 4-byte bootstrap stub at highBase (initialPC = highBase).
	// Note: Initial PC in v5/v8 is NOT a routine header, it executes instructions directly!
	sa.highBuf = make([]byte, 4)
	bootstrapPatch := symbolPatch{offset: 1, symbol: mainRoutineSym, isPacked: true}
	sa.highBuf[0] = 0x8F // call_1n large constant
	sa.highBuf[3] = 0xBA // quit

	// Place routines (aligned to divisor)
	for _, rb := range sa.routines {
		if err := rb.resolveLocalBranches(); err != nil {
			return nil, err
		}
		for len(sa.highBuf)%divisor != 0 {
			sa.highBuf = append(sa.highBuf, 0)
		}
		routineByteAddr := sa.highBase + len(sa.highBuf)
		if _, exists := sa.symbols[rb.Name]; exists {
			return nil, fmt.Errorf("duplicate routine symbol %q", rb.Name)
		}
		sa.symbols[rb.Name] = routineByteAddr

		sa.highBuf = append(sa.highBuf, byte(rb.NumLocals))
		codeStartInHigh := len(sa.highBuf)
		sa.highBuf = append(sa.highBuf, rb.code...)
		for _, p := range rb.symFixups {
			sa.dynPatches = append(sa.dynPatches, symbolPatch{
				offset:   sa.highBase + codeStartInHigh + p.offset,
				symbol:   p.symbol,
				isPacked: p.isPacked,
			})
		}
	}

	// Place high-memory strings (aligned to divisor)
	for _, hs := range sa.highStrings {
		for len(sa.highBuf)%divisor != 0 {
			sa.highBuf = append(sa.highBuf, 0)
		}
		addr := sa.highBase + len(sa.highBuf)
		if _, exists := sa.symbols[hs.symbol]; exists {
			return nil, fmt.Errorf("duplicate string symbol %q", hs.symbol)
		}
		sa.symbols[hs.symbol] = addr
		sa.highBuf = append(sa.highBuf, hs.zbytes...)
	}

	// Pad total story length to a multiple of divisor
	totalUnpadded := sa.highBase + len(sa.highBuf)
	totalLen := alignUp(totalUnpadded, divisor)
	if totalLen > sa.MaxFileSize() {
		return nil, fmt.Errorf("story size %d bytes exceeds Z-machine v%d maximum of %d bytes", totalLen, sa.Version, sa.MaxFileSize())
	}

	story := make([]byte, totalLen)
	copy(story[0:sa.staticBase], sa.dynamicBuf)
	copy(story[sa.staticBase:staticEnd], sa.staticBuf)
	copy(story[sa.highBase:totalUnpadded], sa.highBuf)

	// 4. Patch all symbols across staticBuf, routines, and bootstrap
	patchAt := func(byteOffset int, p symbolPatch) error {
		target, ok := sa.symbols[p.symbol]
		if !ok {
			return fmt.Errorf("undefined symbol %q", p.symbol)
		}
		val := target
		if p.isPacked {
			if target%divisor != 0 {
				return fmt.Errorf("symbol %q address 0x%X not aligned to %d", p.symbol, target, divisor)
			}
			val = target / divisor
		}
		if val < 0 || val > 0xFFFF {
			return fmt.Errorf("symbol %q value 0x%X overflows 16-bit field", p.symbol, val)
		}
		binary.BigEndian.PutUint16(story[byteOffset:byteOffset+2], uint16(val))
		return nil
	}

	if err := patchAt(sa.highBase+bootstrapPatch.offset, bootstrapPatch); err != nil {
		return nil, err
	}
	for _, p := range sa.statPatches {
		if err := patchAt(sa.staticBase+p.offset, p); err != nil {
			return nil, err
		}
	}
	for _, p := range sa.dynPatches {
		if err := patchAt(p.offset, p); err != nil {
			return nil, err
		}
	}

	// 5. Populate Z-machine header ($00..$3F)
	story[0x00] = byte(sa.Version)
	story[0x01] = 0x00                                                // Flags 1
	binary.BigEndian.PutUint16(story[0x02:0x04], 1)                   // Release
	binary.BigEndian.PutUint16(story[0x04:0x06], uint16(sa.highBase)) // High memory base
	binary.BigEndian.PutUint16(story[0x06:0x08], uint16(sa.highBase)) // Initial PC (bootstrap)
	binary.BigEndian.PutUint16(story[0x08:0x0A], uint16(sa.dictAddr)) // Dictionary
	binary.BigEndian.PutUint16(story[0x0A:0x0C], uint16(sa.objTableAddr))
	binary.BigEndian.PutUint16(story[0x0C:0x0E], uint16(sa.globalsAddr))
	binary.BigEndian.PutUint16(story[0x0E:0x10], uint16(sa.staticBase))
	binary.BigEndian.PutUint16(story[0x10:0x12], 0) // Flags 2
	serial := sa.Serial
	if len(serial) < 6 {
		serial = (serial + "000000")[:6]
	}
	copy(story[0x12:0x18], serial[:6])
	binary.BigEndian.PutUint16(story[0x18:0x1A], 0) // Abbreviations table
	binary.BigEndian.PutUint16(story[0x1A:0x1C], uint16(totalLen/divisor))
	story[0x20] = 25                                     // Screen height hint
	story[0x21] = 80                                     // Screen width hint
	binary.BigEndian.PutUint16(story[0x32:0x34], 0x0101) // Standard 1.1
	binary.BigEndian.PutUint16(story[0x36:0x38], uint16(sa.hdrExtAddr))

	// Checksum: 16-bit unsigned sum of bytes from $0040 to EOF
	var checksum uint32
	for _, b := range story[0x40:] {
		checksum += uint32(b)
	}
	binary.BigEndian.PutUint16(story[0x1C:0x1E], uint16(checksum&0xFFFF))

	return story, nil
}
