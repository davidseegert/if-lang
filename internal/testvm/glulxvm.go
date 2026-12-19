package testvm

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
)

const (
	ModeZero    byte = 0x0
	ModeConst1  byte = 0x1
	ModeConst2  byte = 0x2
	ModeConst4  byte = 0x3
	ModeAddr1   byte = 0x5
	ModeAddr2   byte = 0x6
	ModeAddr4   byte = 0x7
	ModeStack   byte = 0x8
	ModeLocal1  byte = 0x9
	ModeLocal2  byte = 0xA
	ModeLocal4  byte = 0xB
	ModeRamRel1 byte = 0xD
	ModeRamRel2 byte = 0xE
	ModeRamRel4 byte = 0xF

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
	opStkSwap       uint32 = 0x52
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
	opFloor         uint32 = 0x199
	opFAdd          uint32 = 0x1A0
	opFSub          uint32 = 0x1A1
	opFMul          uint32 = 0x1A2
	opFDiv          uint32 = 0x1A3
	opJFEq          uint32 = 0x1C0
	opJFNe          uint32 = 0x1C1
	opJFLt          uint32 = 0x1C2
	opJFLe          uint32 = 0x1C3
	opJFGt          uint32 = 0x1C4
	opJFGe          uint32 = 0x1C5
	opJIsNaN        uint32 = 0x1C8
	opJIsInf        uint32 = 0x1C9
)

type glulxSnapshot struct {
	ram          []byte // copy of mem[ramStart:]
	stack        []byte
	sp           uint32
	fp           uint32
	localsPos    uint32
	valStackBase uint32
	pc           uint32
	saveResType  uint32
	saveResAddr  uint32
}

type glkStream struct {
	id   uint32
	mode uint32
	name string
}

type testGlulxVM struct {
	origStory []byte
	ramStart  uint32
	extStart  uint32
	endMem    uint32
	stackSize uint32
	startFunc uint32

	mem          []byte
	stack        []byte
	sp           uint32
	fp           uint32
	localsPos    uint32
	valStackBase uint32
	pc           uint32

	ioSys   uint32
	rootWin uint32
	curWin  uint32

	// Minimal Glk window model (main TextBuffer + optional TextGrid status).
	windows map[uint32]uint32
	nextWin uint32
	mainWin uint32
	gridWin uint32
	gridW   int
	gridH   int
	gridRow int
	gridCol int
	grid    [][]rune

	lineBufAddr uint32
	lineBufMax  uint32
	linePending bool

	inputs      []string
	inputIdx    int
	out         bytes.Buffer
	style       uint32
	styleHints  map[uint32]uint32
	styleEvents []string
	rng         *rand.Rand

	frefs       map[uint32]string
	nextFref    uint32
	streams     map[uint32]*glkStream
	nextStream  uint32
	savedStates map[string]*glulxSnapshot

	halted bool
}

// RunGlulx executes a Glulx 3.1.2 binary in a strict Go Glulx + Glk 0.7.5 test VM.
func RunGlulx(story []byte, inputs []string) (string, error) {
	out, _, err := RunGlulxWithStyleEvents(story, inputs)
	return out, err
}

// RunGlulxWithStyleEvents also returns the ordered Glk stylehint/set_style
// events observed while running the story.
func RunGlulxWithStyleEvents(story []byte, inputs []string) (string, []string, error) {
	vm, err := newTestGlulxVM(story, inputs)
	if err != nil {
		return "", nil, fmt.Errorf("glulx VM init: %w", err)
	}
	if err := vm.run(2_000_000); err != nil {
		return vm.out.String(), vm.styleEvents, fmt.Errorf("glulx VM runtime error at pc=0x%X: %w", vm.pc, err)
	}
	return vm.out.String(), vm.styleEvents, nil
}

// RunGlulxWithStatus runs the story and also returns the current TextGrid
// status line (row 1, trailing spaces trimmed).
func RunGlulxWithStatus(story []byte, inputs []string) (string, string, error) {
	vm, err := newTestGlulxVM(story, inputs)
	if err != nil {
		return "", "", fmt.Errorf("glulx VM init: %w", err)
	}
	if err := vm.run(2_000_000); err != nil {
		return vm.out.String(), vm.statusLine(), fmt.Errorf("glulx VM runtime error at pc=0x%X: %w", vm.pc, err)
	}
	return vm.out.String(), vm.statusLine(), nil
}

func newTestGlulxVM(story []byte, inputs []string) (*testGlulxVM, error) {
	if len(story) < 36 {
		return nil, fmt.Errorf("story too short: %d", len(story))
	}
	if string(story[0:4]) != "Glul" {
		return nil, fmt.Errorf("bad magic %q", story[0:4])
	}
	ver := binary.BigEndian.Uint32(story[0x04:0x08])
	if ver != 0x00030102 {
		return nil, fmt.Errorf("unexpected version 0x%08X", ver)
	}
	ramStart := binary.BigEndian.Uint32(story[0x08:0x0C])
	extStart := binary.BigEndian.Uint32(story[0x0C:0x10])
	endMem := binary.BigEndian.Uint32(story[0x10:0x14])
	stackSize := binary.BigEndian.Uint32(story[0x14:0x18])
	startFunc := binary.BigEndian.Uint32(story[0x18:0x1C])
	decTbl := binary.BigEndian.Uint32(story[0x1C:0x20])
	chk := binary.BigEndian.Uint32(story[0x20:0x24])

	if ramStart%256 != 0 || extStart%256 != 0 || endMem%256 != 0 || stackSize%256 != 0 {
		return nil, fmt.Errorf("unaligned header fields: ram=0x%X ext=0x%X end=0x%X stk=0x%X", ramStart, extStart, endMem, stackSize)
	}
	if decTbl != 0 {
		return nil, fmt.Errorf("expected DECODINGTBL=0, got 0x%X", decTbl)
	}
	if uint32(len(story)) < extStart {
		return nil, fmt.Errorf("file size %d < EXTSTART %d", len(story), extStart)
	}
	var sum uint32
	for i := 0; i < int(extStart); i += 4 {
		if i == 0x20 {
			continue
		}
		sum += binary.BigEndian.Uint32(story[i : i+4])
	}
	if sum != chk {
		return nil, fmt.Errorf("checksum mismatch: computed 0x%08X != header 0x%08X", sum, chk)
	}

	vm := &testGlulxVM{
		origStory:   story,
		ramStart:    ramStart,
		extStart:    extStart,
		endMem:      endMem,
		stackSize:   stackSize,
		startFunc:   startFunc,
		inputs:      inputs,
		rng:         rand.New(rand.NewSource(42)),
		frefs:       make(map[uint32]string),
		nextFref:    1,
		streams:     make(map[uint32]*glkStream),
		nextStream:  1,
		savedStates: make(map[string]*glulxSnapshot),
		styleHints:  make(map[uint32]uint32),
		windows:     make(map[uint32]uint32),
		nextWin:     1,
		gridW:       80,
	}
	if err := vm.resetMemory(); err != nil {
		return nil, err
	}
	return vm, nil
}

func (vm *testGlulxVM) resetMemory() error {
	vm.mem = make([]byte, vm.endMem)
	copy(vm.mem[:vm.extStart], vm.origStory[:vm.extStart])
	vm.stack = make([]byte, vm.stackSize)
	vm.sp = 0
	vm.fp = 0
	vm.localsPos = 0
	vm.valStackBase = 0
	return vm.enterFunction(vm.startFunc, nil, 0, 0)
}

func (vm *testGlulxVM) read32(addr uint32) (uint32, error) {
	if uint64(addr)+4 > uint64(len(vm.mem)) {
		return 0, fmt.Errorf("read32 OOB at 0x%X", addr)
	}
	return binary.BigEndian.Uint32(vm.mem[addr : addr+4]), nil
}

func (vm *testGlulxVM) read16(addr uint32) (uint16, error) {
	if uint64(addr)+2 > uint64(len(vm.mem)) {
		return 0, fmt.Errorf("read16 OOB at 0x%X", addr)
	}
	return binary.BigEndian.Uint16(vm.mem[addr : addr+2]), nil
}

func (vm *testGlulxVM) read8(addr uint32) (byte, error) {
	if uint64(addr) >= uint64(len(vm.mem)) {
		return 0, fmt.Errorf("read8 OOB at 0x%X", addr)
	}
	return vm.mem[addr], nil
}

func (vm *testGlulxVM) write32(addr, val uint32) error {
	if addr < vm.ramStart || uint64(addr)+4 > uint64(len(vm.mem)) {
		return fmt.Errorf("write32 invalid addr 0x%X (RAMSTART=0x%X ENDMEM=0x%X)", addr, vm.ramStart, len(vm.mem))
	}
	binary.BigEndian.PutUint32(vm.mem[addr:addr+4], val)
	return nil
}

func (vm *testGlulxVM) write8(addr uint32, val byte) error {
	if addr < vm.ramStart || uint64(addr) >= uint64(len(vm.mem)) {
		return fmt.Errorf("write8 invalid addr 0x%X", addr)
	}
	vm.mem[addr] = val
	return nil
}

func (vm *testGlulxVM) pushStack(v uint32) error {
	if vm.sp+4 > vm.stackSize {
		return fmt.Errorf("VM stack overflow")
	}
	binary.BigEndian.PutUint32(vm.stack[vm.sp:vm.sp+4], v)
	vm.sp += 4
	return nil
}

func (vm *testGlulxVM) popStack() (uint32, error) {
	if vm.sp < vm.valStackBase+4 {
		return 0, fmt.Errorf("VM stack underflow (sp=%d base=%d)", vm.sp, vm.valStackBase)
	}
	vm.sp -= 4
	return binary.BigEndian.Uint32(vm.stack[vm.sp : vm.sp+4]), nil
}

func (vm *testGlulxVM) enterFunction(fnAddr uint32, args []uint32, destType, destAddr uint32) error {
	ftype, err := vm.read8(fnAddr)
	if err != nil {
		return err
	}
	if ftype != 0xC0 && ftype != 0xC1 {
		return fmt.Errorf("invalid function type 0x%02X at 0x%X", ftype, fnAddr)
	}

	// Push 16-byte Glulx call stub
	if vm.sp+16 > vm.stackSize {
		return fmt.Errorf("stack overflow on call stub")
	}
	binary.BigEndian.PutUint32(vm.stack[vm.sp:vm.sp+4], destType)
	binary.BigEndian.PutUint32(vm.stack[vm.sp+4:vm.sp+8], destAddr)
	binary.BigEndian.PutUint32(vm.stack[vm.sp+8:vm.sp+12], vm.pc)
	binary.BigEndian.PutUint32(vm.stack[vm.sp+12:vm.sp+16], vm.fp)
	vm.sp += 16

	// Parse local descriptors
	p := fnAddr + 1
	var desc []byte
	totalLocalsBytes := uint32(0)
	for {
		lt, err := vm.read8(p)
		if err != nil {
			return err
		}
		lc, err := vm.read8(p + 1)
		if err != nil {
			return err
		}
		desc = append(desc, lt, lc)
		p += 2
		if lt == 0 && lc == 0 {
			break
		}
		if lt != 4 {
			return fmt.Errorf("unsupported local type %d", lt)
		}
		totalLocalsBytes += 4 * uint32(lc)
	}
	for len(desc)%4 != 0 {
		desc = append(desc, 0)
	}

	newFP := vm.sp
	localsPos := uint32(8 + len(desc))
	frameLen := localsPos + totalLocalsBytes
	for frameLen%4 != 0 {
		frameLen++
	}
	if newFP+frameLen > vm.stackSize {
		return fmt.Errorf("stack overflow on frame")
	}
	binary.BigEndian.PutUint32(vm.stack[newFP:newFP+4], frameLen)
	binary.BigEndian.PutUint32(vm.stack[newFP+4:newFP+8], localsPos)
	copy(vm.stack[newFP+8:newFP+8+uint32(len(desc))], desc)
	// Zero locals
	for i := newFP + localsPos; i < newFP+frameLen; i++ {
		vm.stack[i] = 0
	}

	vm.fp = newFP
	vm.localsPos = localsPos
	vm.valStackBase = newFP + frameLen
	vm.sp = newFP + frameLen
	vm.pc = p

	if ftype == 0xC1 {
		for i, a := range args {
			off := uint32(i * 4)
			if off+4 <= totalLocalsBytes {
				binary.BigEndian.PutUint32(vm.stack[vm.fp+vm.localsPos+off:], a)
			}
		}
	} else {
		for i := len(args) - 1; i >= 0; i-- {
			if err := vm.pushStack(args[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (vm *testGlulxVM) leaveFunction(retVal uint32) error {
	if vm.fp == 16 {
		// Returning from initial startFunc
		vm.halted = true
		return nil
	}
	stubPos := vm.fp - 16
	destType := binary.BigEndian.Uint32(vm.stack[stubPos : stubPos+4])
	destAddr := binary.BigEndian.Uint32(vm.stack[stubPos+4 : stubPos+8])
	prevPC := binary.BigEndian.Uint32(vm.stack[stubPos+8 : stubPos+12])
	prevFP := binary.BigEndian.Uint32(vm.stack[stubPos+12 : stubPos+16])

	vm.sp = stubPos
	vm.fp = prevFP
	vm.pc = prevPC
	if vm.fp >= 16 {
		frameLen := binary.BigEndian.Uint32(vm.stack[vm.fp : vm.fp+4])
		vm.localsPos = binary.BigEndian.Uint32(vm.stack[vm.fp+4 : vm.fp+8])
		vm.valStackBase = vm.fp + frameLen
	} else {
		vm.localsPos = 0
		vm.valStackBase = 0
	}
	return vm.storeResult(destType, destAddr, retVal)
}

func (vm *testGlulxVM) storeResult(destType, destAddr, val uint32) error {
	switch destType {
	case 0:
		return nil
	case 1:
		return vm.write32(destAddr, val)
	case 2:
		binary.BigEndian.PutUint32(vm.stack[vm.fp+vm.localsPos+destAddr:], val)
		return nil
	case 3:
		return vm.pushStack(val)
	default:
		return fmt.Errorf("invalid store destType %d", destType)
	}
}

func (vm *testGlulxVM) readOperand(mode byte, raw uint32) (uint32, error) {
	switch mode {
	case ModeZero:
		return 0, nil
	case ModeConst1:
		return uint32(int32(int8(byte(raw)))), nil
	case ModeConst2:
		return uint32(int32(int16(uint16(raw)))), nil
	case ModeConst4:
		return raw, nil
	case ModeAddr1, ModeAddr2, ModeAddr4:
		return vm.read32(raw)
	case ModeStack:
		return vm.popStack()
	case ModeLocal1, ModeLocal2, ModeLocal4:
		return binary.BigEndian.Uint32(vm.stack[vm.fp+vm.localsPos+raw:]), nil
	case ModeRamRel1:
		return vm.read32(uint32(int32(vm.ramStart) + int32(int8(byte(raw)))))
	case ModeRamRel2:
		return vm.read32(uint32(int32(vm.ramStart) + int32(int16(uint16(raw)))))
	case ModeRamRel4:
		return vm.read32(uint32(int32(vm.ramStart) + int32(raw)))
	default:
		return 0, fmt.Errorf("unsupported read mode 0x%X", mode)
	}
}

func (vm *testGlulxVM) storeDest(mode byte, raw uint32) (uint32, uint32, error) {
	switch mode {
	case ModeZero:
		return 0, 0, nil
	case ModeAddr1, ModeAddr2, ModeAddr4:
		return 1, raw, nil
	case ModeLocal1, ModeLocal2, ModeLocal4:
		return 2, raw, nil
	case ModeStack:
		return 3, 0, nil
	case ModeRamRel1:
		return 1, uint32(int32(vm.ramStart) + int32(int8(byte(raw)))), nil
	case ModeRamRel2:
		return 1, uint32(int32(vm.ramStart) + int32(int16(uint16(raw)))), nil
	case ModeRamRel4:
		return 1, uint32(int32(vm.ramStart) + int32(raw)), nil
	default:
		return 0, 0, fmt.Errorf("unsupported store mode 0x%X", mode)
	}
}

func (vm *testGlulxVM) branch(off uint32) error {
	soff := int32(off)
	if soff == 0 {
		return vm.leaveFunction(0)
	}
	if soff == 1 {
		return vm.leaveFunction(1)
	}
	vm.pc = uint32(int32(vm.pc) + soff - 2)
	return nil
}

func (vm *testGlulxVM) allocateGrid(rows int) {
	if rows < 1 {
		rows = 1
	}
	if vm.gridW < 1 {
		vm.gridW = 80
	}
	vm.gridH = rows
	vm.grid = make([][]rune, rows)
	for r := range vm.grid {
		vm.grid[r] = make([]rune, vm.gridW)
		for c := range vm.grid[r] {
			vm.grid[r][c] = ' '
		}
	}
	vm.gridRow = 0
	vm.gridCol = 0
}

func (vm *testGlulxVM) glkWriteRune(r rune) {
	if vm.gridWin != 0 && vm.curWin == vm.gridWin {
		if len(vm.grid) == 0 || vm.gridRow < 0 || vm.gridRow >= vm.gridH {
			return
		}
		if r == '\n' {
			vm.gridRow++
			vm.gridCol = 0
			return
		}
		if r == '\r' {
			return
		}
		if vm.gridCol >= 0 && vm.gridCol < vm.gridW {
			vm.grid[vm.gridRow][vm.gridCol] = r
		}
		vm.gridCol++
		return
	}
	vm.out.WriteRune(r)
}

func (vm *testGlulxVM) glkWriteString(s string) {
	for _, r := range s {
		vm.glkWriteRune(r)
	}
}

func (vm *testGlulxVM) statusLine() string {
	if vm.gridWin == 0 || len(vm.grid) == 0 {
		return ""
	}
	row := vm.grid[0]
	end := len(row)
	for end > 0 && (row[end-1] == ' ' || row[end-1] == 0) {
		end--
	}
	return string(row[:end])
}

func (vm *testGlulxVM) streamGlulxStr(addr uint32) error {
	t, err := vm.read8(addr)
	if err != nil {
		return err
	}
	switch t {
	case 0xE0:
		p := addr + 1
		for {
			b, err := vm.read8(p)
			if err != nil {
				return err
			}
			if b == 0 {
				break
			}
			vm.glkWriteRune(rune(b))
			p++
		}
	case 0xE2:
		p := addr + 4
		for {
			r, err := vm.read32(p)
			if err != nil {
				return err
			}
			if r == 0 {
				break
			}
			vm.glkWriteRune(rune(r))
			p += 4
		}
	default:
		return fmt.Errorf("unsupported string object type 0x%02X at 0x%X", t, addr)
	}
	return nil
}

func (vm *testGlulxVM) fetchOpCount(opcode uint32) (int, error) {
	switch opcode {
	case opNop, opQuit, opRestart, opStkSwap:
		return 0, nil
	case opJump, opReturn, opStreamChar, opStreamNum, opStreamStr, opStreamUnichar,
		opJumpAbs, opSetRandom, opVerify:
		return 1, nil
	case opNeg, opBitNot, opJZ, opJNZ, opCopy, opCopyS, opCopyB, opSexS, opSexB,
		opGetMemSize, opSetMemSize, opRandom, opSave, opRestore, opSetIOSys,
		opCallF, opMZero, opNumToF, opFToNumZ, opFToNumN, opFloor, opJIsNaN, opJIsInf:
		return 2, nil
	case opAdd, opSub, opMul, opDiv, opMod, opBitAnd, opBitOr, opBitXor,
		opShiftL, opSShiftR, opUShiftR, opJEQ, opJNE, opJLT, opJGE, opJGT, opJLE,
		opJLTU, opJGEU, opJGTU, opJLEU, opCall, opALoad, opALoadS, opALoadB,
		opAStore, opAStoreS, opAStoreB, opGestalt, opGlk, opCallFI, opMCopy,
		opFAdd, opFSub, opFMul, opFDiv, opJFLt, opJFLe, opJFGt, opJFGe:
		return 3, nil
	case opCallFII, opJFEq, opJFNe:
		return 4, nil
	case opCallFIII:
		return 5, nil
	default:
		return 0, fmt.Errorf("unknown opcode 0x%X", opcode)
	}
}

func (vm *testGlulxVM) run(maxSteps int) error {
	for step := 0; step < maxSteps && !vm.halted; step++ {
		b0, err := vm.read8(vm.pc)
		if err != nil {
			return err
		}
		var opcode uint32
		if b0 < 0x80 {
			opcode = uint32(b0)
			vm.pc++
		} else if b0 < 0xC0 {
			w, err := vm.read16(vm.pc)
			if err != nil {
				return err
			}
			opcode = uint32(w) & 0x3FFF
			vm.pc += 2
		} else {
			w, err := vm.read32(vm.pc)
			if err != nil {
				return err
			}
			opcode = w & 0x0FFFFFFF
			vm.pc += 4
		}

		nop, err := vm.fetchOpCount(opcode)
		if err != nil {
			return err
		}
		modes := make([]byte, nop)
		modeBytes := (nop + 1) / 2
		for i := 0; i < modeBytes; i++ {
			mb, err := vm.read8(vm.pc)
			if err != nil {
				return err
			}
			vm.pc++
			modes[i*2] = mb & 0x0F
			if i*2+1 < nop {
				modes[i*2+1] = (mb >> 4) & 0x0F
			}
		}

		raws := make([]uint32, nop)
		for i := 0; i < nop; i++ {
			switch modes[i] {
			case ModeZero, ModeStack:
			case ModeConst1, ModeAddr1, ModeLocal1, ModeRamRel1:
				v, err := vm.read8(vm.pc)
				if err != nil {
					return err
				}
				raws[i] = uint32(v)
				vm.pc++
			case ModeConst2, ModeAddr2, ModeLocal2, ModeRamRel2:
				v, err := vm.read16(vm.pc)
				if err != nil {
					return err
				}
				raws[i] = uint32(v)
				vm.pc += 2
			case ModeConst4, ModeAddr4, ModeLocal4, ModeRamRel4:
				v, err := vm.read32(vm.pc)
				if err != nil {
					return err
				}
				raws[i] = v
				vm.pc += 4
			default:
				return fmt.Errorf("invalid mode 0x%X", modes[i])
			}
		}

		loadOp := func(i int) (uint32, error) {
			return vm.readOperand(modes[i], raws[i])
		}
		storeOp := func(i int, val uint32) error {
			dt, da, err := vm.storeDest(modes[i], raws[i])
			if err != nil {
				return err
			}
			return vm.storeResult(dt, da, val)
		}

		switch opcode {
		case opNop:
		case opQuit:
			vm.halted = true
		case opRestart:
			if err := vm.resetMemory(); err != nil {
				return err
			}
		case opSetIOSys:
			v0, err := loadOp(0)
			if err != nil {
				return err
			}
			_, err = loadOp(1)
			if err != nil {
				return err
			}
			vm.ioSys = v0
		case opAdd:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if err := storeOp(2, a+b); err != nil {
				return err
			}
		case opSub:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if err := storeOp(2, a-b); err != nil {
				return err
			}
		case opMul:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if err := storeOp(2, uint32(int32(a)*int32(b))); err != nil {
				return err
			}
		case opDiv:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if int32(b) == 0 {
				return fmt.Errorf("vm integer division by zero")
			}
			if err := storeOp(2, uint32(int32(a)/int32(b))); err != nil {
				return err
			}
		case opMod:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if int32(b) == 0 {
				return fmt.Errorf("vm integer mod by zero")
			}
			if err := storeOp(2, uint32(int32(a)%int32(b))); err != nil {
				return err
			}
		case opNeg:
			a, _ := loadOp(0)
			if err := storeOp(1, uint32(-int32(a))); err != nil {
				return err
			}
		case opBitAnd:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if err := storeOp(2, a&b); err != nil {
				return err
			}
		case opBitOr:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if err := storeOp(2, a|b); err != nil {
				return err
			}
		case opBitXor:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			if err := storeOp(2, a^b); err != nil {
				return err
			}
		case opUShiftR:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			var res uint32
			if b < 32 {
				res = a >> b
			}
			if err := storeOp(2, res); err != nil {
				return err
			}
		case opCopy:
			a, err := loadOp(0)
			if err != nil {
				return err
			}
			if err := storeOp(1, a); err != nil {
				return err
			}
		case opALoad:
			arr, _ := loadOp(0)
			idx, _ := loadOp(1)
			v, err := vm.read32(uint32(int32(arr) + 4*int32(idx)))
			if err != nil {
				return err
			}
			if err := storeOp(2, v); err != nil {
				return err
			}
		case opAStore:
			arr, _ := loadOp(0)
			idx, _ := loadOp(1)
			v, _ := loadOp(2)
			if err := vm.write32(uint32(int32(arr)+4*int32(idx)), v); err != nil {
				return err
			}
		case opJump:
			off, _ := loadOp(0)
			if err := vm.branch(off); err != nil {
				return err
			}
		case opJZ:
			a, _ := loadOp(0)
			off, _ := loadOp(1)
			if a == 0 {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJNZ:
			a, _ := loadOp(0)
			off, _ := loadOp(1)
			if a != 0 {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJEQ:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if a == b {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJNE:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if a != b {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJLT:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if int32(a) < int32(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJGE:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if int32(a) >= int32(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJGT:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if int32(a) > int32(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJLE:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if int32(a) <= int32(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opReturn:
			v, _ := loadOp(0)
			if err := vm.leaveFunction(v); err != nil {
				return err
			}
		case opCall:
			fn, _ := loadOp(0)
			cnt, _ := loadOp(1)
			dt, da, err := vm.storeDest(modes[2], raws[2])
			if err != nil {
				return err
			}
			args := make([]uint32, cnt)
			for i := 0; i < int(cnt); i++ {
				a, err := vm.popStack()
				if err != nil {
					return err
				}
				args[i] = a
			}
			if err := vm.enterFunction(fn, args, dt, da); err != nil {
				return err
			}
		case opCallF:
			fn, _ := loadOp(0)
			dt, da, err := vm.storeDest(modes[1], raws[1])
			if err != nil {
				return err
			}
			if err := vm.enterFunction(fn, nil, dt, da); err != nil {
				return err
			}
		case opCallFI:
			fn, _ := loadOp(0)
			a0, _ := loadOp(1)
			dt, da, err := vm.storeDest(modes[2], raws[2])
			if err != nil {
				return err
			}
			if err := vm.enterFunction(fn, []uint32{a0}, dt, da); err != nil {
				return err
			}
		case opCallFII:
			fn, _ := loadOp(0)
			a0, _ := loadOp(1)
			a1, _ := loadOp(2)
			dt, da, err := vm.storeDest(modes[3], raws[3])
			if err != nil {
				return err
			}
			if err := vm.enterFunction(fn, []uint32{a0, a1}, dt, da); err != nil {
				return err
			}
		case opCallFIII:
			fn, _ := loadOp(0)
			a0, _ := loadOp(1)
			a1, _ := loadOp(2)
			a2, _ := loadOp(3)
			dt, da, err := vm.storeDest(modes[4], raws[4])
			if err != nil {
				return err
			}
			if err := vm.enterFunction(fn, []uint32{a0, a1, a2}, dt, da); err != nil {
				return err
			}
		case opStreamChar:
			c, _ := loadOp(0)
			vm.glkWriteRune(rune(byte(c)))
		case opStreamNum:
			n, _ := loadOp(0)
			vm.glkWriteString(fmt.Sprintf("%d", int32(n)))
		case opStreamStr:
			s, _ := loadOp(0)
			if err := vm.streamGlulxStr(s); err != nil {
				return err
			}
		case opStreamUnichar:
			u, _ := loadOp(0)
			vm.glkWriteRune(rune(u))
		case opRandom:
			n, _ := loadOp(0)
			sn := int32(n)
			var res uint32
			if sn == 0 {
				res = uint32(vm.rng.Int31())
			} else if sn > 0 {
				res = uint32(vm.rng.Int31n(sn))
			} else {
				res = uint32(-vm.rng.Int31n(-sn))
			}
			if err := storeOp(1, res); err != nil {
				return err
			}
		case opNumToF:
			a, _ := loadOp(0)
			if err := storeOp(1, math.Float32bits(float32(int32(a)))); err != nil {
				return err
			}
		case opFToNumZ:
			a, _ := loadOp(0)
			if err := storeOp(1, uint32(int32(math.Float32frombits(a)))); err != nil {
				return err
			}
		case opFToNumN:
			a, _ := loadOp(0)
			if err := storeOp(1, uint32(int32(math.RoundToEven(float64(math.Float32frombits(a)))))); err != nil {
				return err
			}
		case opFloor:
			a, _ := loadOp(0)
			f := float32(math.Floor(float64(math.Float32frombits(a))))
			if err := storeOp(1, math.Float32bits(f)); err != nil {
				return err
			}
		case opFAdd:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			f := math.Float32frombits(a) + math.Float32frombits(b)
			if err := storeOp(2, math.Float32bits(f)); err != nil {
				return err
			}
		case opFSub:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			f := math.Float32frombits(a) - math.Float32frombits(b)
			if err := storeOp(2, math.Float32bits(f)); err != nil {
				return err
			}
		case opFMul:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			f := math.Float32frombits(a) * math.Float32frombits(b)
			if err := storeOp(2, math.Float32bits(f)); err != nil {
				return err
			}
		case opFDiv:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			f := math.Float32frombits(a) / math.Float32frombits(b)
			if err := storeOp(2, math.Float32bits(f)); err != nil {
				return err
			}
		case opJFEq:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			tol, _ := loadOp(2)
			off, _ := loadOp(3)
			diff := math.Abs(float64(math.Float32frombits(a) - math.Float32frombits(b)))
			if diff <= math.Abs(float64(math.Float32frombits(tol))) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJFNe:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			tol, _ := loadOp(2)
			off, _ := loadOp(3)
			diff := math.Abs(float64(math.Float32frombits(a) - math.Float32frombits(b)))
			if !(diff <= math.Abs(float64(math.Float32frombits(tol)))) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJFLt:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if math.Float32frombits(a) < math.Float32frombits(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJFLe:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if math.Float32frombits(a) <= math.Float32frombits(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJFGt:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if math.Float32frombits(a) > math.Float32frombits(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opJFGe:
			a, _ := loadOp(0)
			b, _ := loadOp(1)
			off, _ := loadOp(2)
			if math.Float32frombits(a) >= math.Float32frombits(b) {
				if err := vm.branch(off); err != nil {
					return err
				}
			}
		case opSave:
			strID, _ := loadOp(0)
			dt, da, err := vm.storeDest(modes[1], raws[1])
			if err != nil {
				return err
			}
			st, ok := vm.streams[strID]
			if !ok {
				if err := vm.storeResult(dt, da, 0xFFFFFFFF); err != nil {
					return err
				}
				continue
			}
			ramCopy := make([]byte, len(vm.mem)-int(vm.ramStart))
			copy(ramCopy, vm.mem[vm.ramStart:])
			stkCopy := make([]byte, vm.sp)
			copy(stkCopy, vm.stack[:vm.sp])
			vm.savedStates[st.name] = &glulxSnapshot{
				ram:          ramCopy,
				stack:        stkCopy,
				sp:           vm.sp,
				fp:           vm.fp,
				localsPos:    vm.localsPos,
				valStackBase: vm.valStackBase,
				pc:           vm.pc,
				saveResType:  dt,
				saveResAddr:  da,
			}
			if err := vm.storeResult(dt, da, 0); err != nil {
				return err
			}
		case opRestore:
			strID, _ := loadOp(0)
			dt, da, err := vm.storeDest(modes[1], raws[1])
			if err != nil {
				return err
			}
			st, ok := vm.streams[strID]
			if !ok || vm.savedStates[st.name] == nil {
				if err := vm.storeResult(dt, da, 0xFFFFFFFF); err != nil {
					return err
				}
				continue
			}
			snap := vm.savedStates[st.name]
			copy(vm.mem[vm.ramStart:], snap.ram)
			copy(vm.stack[:snap.sp], snap.stack)
			vm.sp = snap.sp
			vm.fp = snap.fp
			vm.localsPos = snap.localsPos
			vm.valStackBase = snap.valStackBase
			vm.pc = snap.pc
			delete(vm.streams, strID)
			if err := vm.storeResult(snap.saveResType, snap.saveResAddr, 1); err != nil {
				return err
			}
		case opGlk:
			sel, _ := loadOp(0)
			cnt, _ := loadOp(1)
			dt, da, err := vm.storeDest(modes[2], raws[2])
			if err != nil {
				return err
			}
			args := make([]uint32, cnt)
			for i := 0; i < int(cnt); i++ {
				a, err := vm.popStack()
				if err != nil {
					return err
				}
				args[i] = a
			}
			res, err := vm.handleGlk(sel, args)
			if err != nil {
				return err
			}
			if err := vm.storeResult(dt, da, res); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unhandled opcode 0x%X at step %d", opcode, step)
		}
	}
	if !vm.halted {
		return fmt.Errorf("VM exceeded step limit %d", maxSteps)
	}
	return nil
}

func (vm *testGlulxVM) handleGlk(sel uint32, args []uint32) (uint32, error) {
	switch sel {
	case 0x0022: // glk_window_get_root
		return vm.rootWin, nil
	case 0x0023: // glk_window_open(split, method, size, wintype, rock)
		if len(args) < 5 {
			return 0, fmt.Errorf("glk_window_open: expected 5 args, got %d", len(args))
		}
		split := args[0]
		size := args[2]
		wintype := args[3]
		id := vm.nextWin
		vm.nextWin++
		vm.windows[id] = wintype
		if split == 0 {
			vm.rootWin = id
			vm.mainWin = id
		} else if wintype == 4 { // wintype_TextGrid
			vm.gridWin = id
			vm.allocateGrid(int(size))
		}
		return id, nil
	case 0x0024: // glk_window_close(win, resultPtr)
		if len(args) >= 1 {
			win := args[0]
			delete(vm.windows, win)
			if win == vm.gridWin {
				vm.gridWin = 0
				vm.grid = nil
				vm.gridH = 0
				if vm.curWin == win {
					vm.curWin = vm.mainWin
				}
			}
			if win == vm.mainWin {
				vm.mainWin = 0
				if vm.rootWin == win {
					vm.rootWin = 0
				}
				if vm.curWin == win {
					vm.curWin = 0
				}
			}
		}
		return 0, nil
	case 0x0025: // glk_window_get_size(win, widthPtr, heightPtr)
		if len(args) >= 3 {
			win := args[0]
			w, h := uint32(80), uint32(25)
			if win == vm.gridWin {
				w, h = uint32(vm.gridW), uint32(vm.gridH)
			}
			if args[1] != 0 {
				if err := vm.write32(args[1], w); err != nil {
					return 0, err
				}
			}
			if args[2] != 0 {
				if err := vm.write32(args[2], h); err != nil {
					return 0, err
				}
			}
		}
		return 0, nil
	case 0x002A: // glk_window_clear(win)
		if len(args) >= 1 && args[0] == vm.gridWin {
			vm.allocateGrid(vm.gridH)
		}
		return 0, nil
	case 0x002B: // glk_window_move_cursor(win, xpos, ypos)
		if len(args) >= 3 {
			vm.gridCol = int(args[1])
			vm.gridRow = int(args[2])
		}
		return 0, nil
	case 0x002F: // glk_set_window
		if len(args) >= 1 {
			vm.curWin = args[0]
		}
		return 0, nil
	case 0x0086: // glk_set_style
		if len(args) >= 1 {
			vm.style = args[0]
			vm.styleEvents = append(vm.styleEvents, fmt.Sprintf("set_style:%d", args[0]))
		}
		return 0, nil
	case 0x00B0: // glk_stylehint_set
		if len(args) >= 4 {
			vm.styleHints[args[2]] = args[3]
			vm.styleEvents = append(vm.styleEvents, fmt.Sprintf("hint_set:%d=%d", args[2], args[3]))
		}
		return 0, nil
	case 0x00B1: // glk_stylehint_clear
		if len(args) >= 3 {
			delete(vm.styleHints, args[2])
			vm.styleEvents = append(vm.styleEvents, fmt.Sprintf("hint_clear:%d", args[2]))
		}
		return 0, nil
	case 0x0141: // glk_request_line_event_uni(win, bufAddr, maxLen, initLen)
		vm.lineBufAddr = args[1]
		vm.lineBufMax = args[2]
		vm.linePending = true
		return 0, nil
	case 0x00C0: // glk_select(eventAddr)
		if !vm.linePending {
			return 0, fmt.Errorf("glk_select called without pending event")
		}
		if vm.inputIdx >= len(vm.inputs) {
			vm.halted = true
			return 0, nil
		}
		line := vm.inputs[vm.inputIdx]
		vm.inputIdx++

		runes := []rune(line)
		if uint32(len(runes)) > vm.lineBufMax {
			runes = runes[:vm.lineBufMax]
		}
		for i, r := range runes {
			if err := vm.write32(vm.lineBufAddr+uint32(i*4), uint32(r)); err != nil {
				return 0, err
			}
		}
		evAddr := args[0]
		if err := vm.write32(evAddr, 3); err != nil { // evtype_LineInput
			return 0, err
		}
		_ = vm.write32(evAddr+4, vm.curWin)
		_ = vm.write32(evAddr+8, uint32(len(runes)))
		_ = vm.write32(evAddr+12, 0)
		vm.linePending = false
		return 0, nil
	case 0x0060: // glk_fileref_create_by_prompt
		id := vm.nextFref
		vm.nextFref++
		vm.frefs[id] = "default"
		return id, nil
	case 0x0063: // glk_fileref_destroy
		if len(args) >= 1 {
			delete(vm.frefs, args[0])
		}
		return 0, nil
	case 0x0042: // glk_stream_open_file(fref, mode, rock)
		name, ok := vm.frefs[args[0]]
		if !ok {
			return 0, nil
		}
		id := vm.nextStream
		vm.nextStream++
		vm.streams[id] = &glkStream{id: id, mode: args[1], name: name}
		return id, nil
	case 0x0044: // glk_stream_close(stream, resultPtr)
		delete(vm.streams, args[0])
		return 0, nil
	default:
		return 0, fmt.Errorf("unsupported Glk selector 0x%04X", sel)
	}
}
