package testvm

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"strings"
	"unicode/utf8"

	"github.com/davidseegert/if-lang/pkg/ir"
)

const a2Alphabet = "0123456789.,!?_#'\"/\\-:()"

type zFrame struct {
	returnPC  int
	storeVar  byte
	hasStore  bool
	locals    [15]uint16
	numLocals int
	stackBase int
}

type zSnapshot struct {
	dynMem   []byte
	frames   []zFrame
	stack    []uint16
	pc       int
	storeVar byte
}

type testZVM struct {
	origStory  []byte
	version    int
	divisor    int
	highBase   int
	initPC     int
	dictAddr   int
	objAddr    int
	globalAddr int
	staticBase int
	hdrExtAddr int

	mem        []byte
	stack      []uint16
	frames     []zFrame
	pc         int
	unicodeTbl map[byte]rune
	unicodeRev map[rune]byte

	inputs   []string
	inputIdx int
	out      bytes.Buffer

	// Minimal screen model for the v4+ upper/lower windows.
	curWin      int
	screenW     int
	screenH     int
	upperRows   int
	grid        [][]rune
	gridRow     int
	gridCol     int
	styleFlags  uint16
	styleFg     uint16
	styleBg     uint16
	styleEvents []string
	rng         *rand.Rand
	saved       *zSnapshot
	halted      bool
}

// RunZMachine executes a compiled v5/v8 Z-machine story in a pure-Go test VM.
func RunZMachine(story []byte, inputs []string) (string, error) {
	out, _, err := RunZMachineWithStyleEvents(story, inputs)
	return out, err
}

// RunZMachineWithStyleEvents also returns the ordered set_text_style /
// set_colour events observed while running the story.
func RunZMachineWithStyleEvents(story []byte, inputs []string) (string, []string, error) {
	vm, err := newTestZVM(story, inputs)
	if err != nil {
		return "", nil, fmt.Errorf("zvm init: %w", err)
	}
	if err := vm.run(2_000_000); err != nil {
		return vm.out.String(), vm.styleEvents, fmt.Errorf("zvm runtime error at pc=0x%X: %w", vm.pc, err)
	}
	return vm.out.String(), vm.styleEvents, nil
}

// RunZMachineWithStatus runs the story and also returns the current upper-window
// status line (row 1, trailing spaces trimmed).
func RunZMachineWithStatus(story []byte, inputs []string) (string, string, error) {
	vm, err := newTestZVM(story, inputs)
	if err != nil {
		return "", "", fmt.Errorf("zvm init: %w", err)
	}
	if err := vm.run(2_000_000); err != nil {
		return vm.out.String(), vm.statusLine(), fmt.Errorf("zvm runtime error at pc=0x%X: %w", vm.pc, err)
	}
	return vm.out.String(), vm.statusLine(), nil
}

func newTestZVM(story []byte, inputs []string) (*testZVM, error) {
	if len(story) < 64 {
		return nil, fmt.Errorf("story too short: %d", len(story))
	}
	ver := int(story[0x00])
	var divisor int
	switch ver {
	case 5:
		divisor = 4
	case 8:
		divisor = 8
	default:
		return nil, fmt.Errorf("unsupported Z-machine version %d", ver)
	}

	highBase := int(binary.BigEndian.Uint16(story[0x04:0x06]))
	initPC := int(binary.BigEndian.Uint16(story[0x06:0x08]))
	dictAddr := int(binary.BigEndian.Uint16(story[0x08:0x0A]))
	objAddr := int(binary.BigEndian.Uint16(story[0x0A:0x0C]))
	globalAddr := int(binary.BigEndian.Uint16(story[0x0C:0x0E]))
	staticBase := int(binary.BigEndian.Uint16(story[0x0E:0x10]))
	fileLen := int(binary.BigEndian.Uint16(story[0x1A:0x1C])) * divisor
	hdrChk := binary.BigEndian.Uint16(story[0x1C:0x1E])
	hdrExtAddr := int(binary.BigEndian.Uint16(story[0x36:0x38]))

	if fileLen != len(story) {
		return nil, fmt.Errorf("header file length %d != actual %d", fileLen, len(story))
	}
	var sum uint32
	for _, b := range story[0x40:] {
		sum += uint32(b)
	}
	if uint16(sum&0xFFFF) != hdrChk {
		return nil, fmt.Errorf("checksum mismatch: computed 0x%04X != header 0x%04X", uint16(sum&0xFFFF), hdrChk)
	}

	uniTbl := make(map[byte]rune)
	uniRev := make(map[rune]byte)
	if hdrExtAddr > 0 && hdrExtAddr+8 <= len(story) {
		extWords := int(binary.BigEndian.Uint16(story[hdrExtAddr : hdrExtAddr+2]))
		if extWords >= 3 {
			uAddr := int(binary.BigEndian.Uint16(story[hdrExtAddr+6 : hdrExtAddr+8]))
			if uAddr > 0 && uAddr < len(story) {
				n := int(story[uAddr])
				for i := 0; i < n && uAddr+1+2*i+2 <= len(story); i++ {
					r := rune(binary.BigEndian.Uint16(story[uAddr+1+2*i : uAddr+1+2*i+2]))
					code := byte(155 + i)
					uniTbl[code] = r
					if _, dup := uniRev[r]; !dup {
						uniRev[r] = code
					}
				}
			}
		}
	}

	vm := &testZVM{
		origStory:  story,
		version:    ver,
		divisor:    divisor,
		highBase:   highBase,
		initPC:     initPC,
		dictAddr:   dictAddr,
		objAddr:    objAddr,
		globalAddr: globalAddr,
		staticBase: staticBase,
		hdrExtAddr: hdrExtAddr,
		unicodeTbl: uniTbl,
		unicodeRev: uniRev,
		inputs:     inputs,
		screenW:    int(story[0x21]),
		screenH:    int(story[0x20]),
		rng:        rand.New(rand.NewSource(42)),
	}
	if vm.screenW <= 0 {
		vm.screenW = 80
	}
	if vm.screenH <= 0 {
		vm.screenH = 25
	}
	vm.resetMemory()
	return vm, nil
}

func (vm *testZVM) resetMemory() {
	vm.mem = make([]byte, len(vm.origStory))
	copy(vm.mem, vm.origStory)
	vm.stack = nil
	vm.frames = []zFrame{{stackBase: 0}}
	vm.pc = vm.initPC
	vm.curWin = 0
	vm.upperRows = 0
	vm.grid = nil
	vm.gridRow = 0
	vm.gridCol = 0
}

func (vm *testZVM) allocateUpper(rows int) {
	if rows < 0 {
		rows = 0
	}
	vm.upperRows = rows
	vm.grid = make([][]rune, rows)
	for r := range vm.grid {
		vm.grid[r] = make([]rune, vm.screenW)
		for c := range vm.grid[r] {
			vm.grid[r][c] = ' '
		}
	}
	vm.gridRow = 0
	vm.gridCol = 0
}

func (vm *testZVM) writeChar(r rune) {
	if vm.curWin == 1 {
		if vm.upperRows <= 0 || vm.gridRow < 0 || vm.gridRow >= vm.upperRows {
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
		if vm.gridCol >= 0 && vm.gridCol < vm.screenW {
			vm.grid[vm.gridRow][vm.gridCol] = r
		}
		vm.gridCol++
		return
	}
	vm.out.WriteRune(r)
}

func (vm *testZVM) writeString(s string) {
	for _, r := range s {
		vm.writeChar(r)
	}
}

func (vm *testZVM) statusLine() string {
	if vm.upperRows <= 0 || len(vm.grid) == 0 {
		return ""
	}
	row := vm.grid[0]
	end := len(row)
	for end > 0 && (row[end-1] == ' ' || row[end-1] == 0) {
		end--
	}
	return string(row[:end])
}

func (vm *testZVM) read8(addr int) (byte, error) {
	if addr < 0 || addr >= len(vm.mem) {
		return 0, fmt.Errorf("read8 OOB 0x%X", addr)
	}
	return vm.mem[addr], nil
}

func (vm *testZVM) read16(addr int) (uint16, error) {
	if addr < 0 || addr+2 > len(vm.mem) {
		return 0, fmt.Errorf("read16 OOB 0x%X", addr)
	}
	return binary.BigEndian.Uint16(vm.mem[addr : addr+2]), nil
}

func (vm *testZVM) write8(addr int, v byte) error {
	if addr < 0 || addr >= vm.staticBase {
		return fmt.Errorf("write8 outside dynamic memory: 0x%X >= staticBase 0x%X", addr, vm.staticBase)
	}
	vm.mem[addr] = v
	return nil
}

func (vm *testZVM) write16(addr int, v uint16) error {
	if addr < 0 || addr+2 > vm.staticBase {
		return fmt.Errorf("write16 outside dynamic memory: 0x%X >= staticBase 0x%X", addr, vm.staticBase)
	}
	binary.BigEndian.PutUint16(vm.mem[addr:addr+2], v)
	return nil
}

func (vm *testZVM) fetch8() (byte, error) {
	b, err := vm.read8(vm.pc)
	vm.pc++
	return b, err
}

func (vm *testZVM) fetch16() (uint16, error) {
	v, err := vm.read16(vm.pc)
	vm.pc += 2
	return v, err
}

func (vm *testZVM) topFrame() *zFrame {
	return &vm.frames[len(vm.frames)-1]
}

func (vm *testZVM) push(v uint16) {
	vm.stack = append(vm.stack, v)
}

func (vm *testZVM) pop() (uint16, error) {
	base := vm.topFrame().stackBase
	if len(vm.stack) <= base {
		return 0, fmt.Errorf("routine stack underflow")
	}
	v := vm.stack[len(vm.stack)-1]
	vm.stack = vm.stack[:len(vm.stack)-1]
	return v, nil
}

func (vm *testZVM) readVar(varNum byte, inPlace bool) (uint16, error) {
	if varNum == 0 {
		base := vm.topFrame().stackBase
		if len(vm.stack) <= base {
			return 0, fmt.Errorf("stack underflow reading var 0")
		}
		if inPlace {
			return vm.stack[len(vm.stack)-1], nil
		}
		return vm.pop()
	}
	if varNum <= 15 {
		f := vm.topFrame()
		if int(varNum) > f.numLocals {
			return 0, fmt.Errorf("local L%d out of range (%d locals)", varNum-1, f.numLocals)
		}
		return f.locals[varNum-1], nil
	}
	return vm.read16(vm.globalAddr + 2*int(varNum-16))
}

func (vm *testZVM) writeVar(varNum byte, val uint16, inPlace bool) error {
	if varNum == 0 {
		if inPlace {
			base := vm.topFrame().stackBase
			if len(vm.stack) <= base {
				vm.push(val)
				return nil
			}
			vm.stack[len(vm.stack)-1] = val
			return nil
		}
		vm.push(val)
		return nil
	}
	if varNum <= 15 {
		f := vm.topFrame()
		if int(varNum) > f.numLocals {
			return fmt.Errorf("local L%d out of range (%d locals)", varNum-1, f.numLocals)
		}
		f.locals[varNum-1] = val
		return nil
	}
	return vm.write16(vm.globalAddr+2*int(varNum-16), val)
}

func (vm *testZVM) callRoutine(packed uint16, args []uint16, hasStore bool, storeVar byte) error {
	if packed == 0 {
		if hasStore {
			return vm.writeVar(storeVar, 0, false)
		}
		return nil
	}
	addr := int(packed) * vm.divisor
	numLocalsB, err := vm.read8(addr)
	if err != nil {
		return err
	}
	if numLocalsB > 15 {
		return fmt.Errorf("invalid routine local count %d at 0x%X", numLocalsB, addr)
	}
	f := zFrame{
		returnPC:  vm.pc,
		storeVar:  storeVar,
		hasStore:  hasStore,
		numLocals: int(numLocalsB),
		stackBase: len(vm.stack),
	}
	for i := 0; i < int(numLocalsB) && i < len(args); i++ {
		f.locals[i] = args[i]
	}
	vm.frames = append(vm.frames, f)
	vm.pc = addr + 1
	return nil
}

func (vm *testZVM) retRoutine(val uint16) error {
	if len(vm.frames) <= 1 {
		vm.halted = true
		return nil
	}
	f := vm.frames[len(vm.frames)-1]
	vm.frames = vm.frames[:len(vm.frames)-1]
	vm.stack = vm.stack[:f.stackBase]
	vm.pc = f.returnPC
	if f.hasStore {
		return vm.writeVar(f.storeVar, val, false)
	}
	return nil
}

func (vm *testZVM) doBranch(cond bool) error {
	b0, err := vm.fetch8()
	if err != nil {
		return err
	}
	wantTrue := (b0 & 0x80) != 0
	var off int
	if (b0 & 0x40) != 0 {
		off = int(b0 & 0x3F)
	} else {
		b1, err := vm.fetch8()
		if err != nil {
			return err
		}
		v := (uint16(b0&0x3F) << 8) | uint16(b1)
		if (v & 0x2000) != 0 {
			off = int(v) - 16384
		} else {
			off = int(v)
		}
	}
	if cond == wantTrue {
		if off == 0 {
			return vm.retRoutine(0)
		}
		if off == 1 {
			return vm.retRoutine(1)
		}
		vm.pc += off - 2
	}
	return nil
}

func (vm *testZVM) emitZSCII(c uint16) {
	switch {
	case c == 0:
	case c == 13:
		vm.writeChar('\n')
	case c >= 32 && c <= 126:
		vm.writeChar(rune(c))
	case c >= 155 && c <= 251:
		if r, ok := vm.unicodeTbl[byte(c)]; ok {
			vm.writeChar(r)
		} else {
			vm.writeChar('?')
		}
	default:
		vm.writeChar('?')
	}
}

func (vm *testZVM) decodeZString(addr int) (int, error) {
	shift := 0
	escState := 0 // 0=none, 1=hi5, 2=lo5, 3=abbrev
	var hi5 byte
	var abbrevSet int

	pos := addr
	for {
		w, err := vm.read16(pos)
		if err != nil {
			return pos, err
		}
		pos += 2
		zcs := []byte{byte((w >> 10) & 0x1F), byte((w >> 5) & 0x1F), byte(w & 0x1F)}
		for _, zc := range zcs {
			if escState == 1 {
				hi5 = zc
				escState = 2
				continue
			}
			if escState == 2 {
				code := (uint16(hi5) << 5) | uint16(zc)
				vm.emitZSCII(code)
				escState = 0
				shift = 0
				continue
			}
			if escState == 3 {
				abbrTbl, _ := vm.read16(0x18)
				if abbrTbl > 0 {
					entryAddr, _ := vm.read16(int(abbrTbl) + 2*(32*(abbrevSet-1)+int(zc)))
					if _, err := vm.decodeZString(int(entryAddr) * 2); err != nil {
						return pos, err
					}
				}
				escState = 0
				shift = 0
				continue
			}

			switch zc {
			case 0:
				vm.writeChar(' ')
				shift = 0
			case 1, 2, 3:
				abbrevSet = int(zc)
				escState = 3
			case 4:
				shift = 1
			case 5:
				shift = 2
			default:
				switch shift {
				case 0:
					if zc >= 6 && zc <= 31 {
						vm.writeChar(rune('a' + (zc - 6)))
					}
				case 1:
					if zc >= 6 && zc <= 31 {
						vm.writeChar(rune('A' + (zc - 6)))
					}
				case 2:
					if zc == 6 {
						escState = 1
					} else if zc == 7 {
						vm.writeChar('\n')
					} else if zc >= 8 && int(zc-8) < len(a2Alphabet) {
						vm.writeChar(rune(a2Alphabet[zc-8]))
					}
				}
				shift = 0
			}
		}
		if (w & 0x8000) != 0 {
			break
		}
	}
	return pos, nil
}

func (vm *testZVM) runeToZSCII(r rune) byte {
	switch r {
	case '\n':
		return 13
	case '\t':
		return 32
	}
	if r >= 32 && r <= 126 {
		return byte(r)
	}
	if code, ok := vm.unicodeRev[r]; ok {
		return code
	}
	return '?'
}

func (vm *testZVM) encodeDictKey(tok []byte) [6]byte {
	var zcs []byte
	for _, c := range tok {
		if len(zcs) >= 9 {
			break
		}
		if c == 32 {
			zcs = append(zcs, 0)
		} else if c >= 'a' && c <= 'z' {
			zcs = append(zcs, 6+(c-'a'))
		} else if c >= 'A' && c <= 'Z' {
			zcs = append(zcs, 4, 6+(c-'A'))
		} else if idx := strings.IndexByte(a2Alphabet, c); idx >= 0 {
			zcs = append(zcs, 5, byte(8+idx))
		} else {
			zcs = append(zcs, 5, 6, (c>>5)&0x1F, c&0x1F)
		}
	}
	for len(zcs) < 9 {
		zcs = append(zcs, 5)
	}
	zcs = zcs[:9]

	var key [6]byte
	for w := 0; w < 3; w++ {
		val := (uint16(zcs[w*3]) << 10) | (uint16(zcs[w*3+1]) << 5) | uint16(zcs[w*3+2])
		if w == 2 {
			val |= 0x8000
		}
		binary.BigEndian.PutUint16(key[w*2:w*2+2], val)
	}
	return key
}

func (vm *testZVM) tokenise(textBuf, parseBuf int) error {
	if textBuf <= 0 || parseBuf <= 0 {
		return nil
	}
	textLenB, err := vm.read8(textBuf + 1)
	if err != nil {
		return err
	}
	textLen := int(textLenB)
	raw := make([]byte, textLen)
	for i := 0; i < textLen; i++ {
		raw[i], err = vm.read8(textBuf + 2 + i)
		if err != nil {
			return err
		}
	}

	numSepB, err := vm.read8(vm.dictAddr)
	if err != nil {
		return err
	}
	numSep := int(numSepB)
	seps := make([]byte, numSep)
	for i := 0; i < numSep; i++ {
		seps[i], _ = vm.read8(vm.dictAddr + 1 + i)
	}
	entryLenB, _ := vm.read8(vm.dictAddr + 1 + numSep)
	entryLen := int(entryLenB)
	numEntriesU, _ := vm.read16(vm.dictAddr + 2 + numSep)
	numEntries := int(int16(numEntriesU))
	if numEntries < 0 {
		numEntries = -numEntries
	}
	entriesBase := vm.dictAddr + 4 + numSep

	isSep := func(b byte) bool {
		for _, s := range seps {
			if b == s {
				return true
			}
		}
		return false
	}

	type tokSpan struct {
		pos int
		len int
	}
	var spans []tokSpan
	i := 0
	for i < len(raw) {
		if raw[i] == ' ' || raw[i] == '\t' {
			i++
			continue
		}
		if isSep(raw[i]) {
			spans = append(spans, tokSpan{pos: i, len: 1})
			i++
			continue
		}
		start := i
		for i < len(raw) && raw[i] != ' ' && raw[i] != '\t' && !isSep(raw[i]) {
			i++
		}
		spans = append(spans, tokSpan{pos: start, len: i - start})
	}

	maxTokB, err := vm.read8(parseBuf)
	if err != nil {
		return err
	}
	maxToks := int(maxTokB)
	if len(spans) > maxToks {
		spans = spans[:maxToks]
	}

	lookup := func(tok []byte) uint16 {
		key := vm.encodeDictKey(tok)
		lo, hi := 0, numEntries-1
		for lo <= hi {
			mid := (lo + hi) / 2
			addr := entriesBase + mid*entryLen
			cmp := bytes.Compare(key[:], vm.mem[addr:addr+6])
			if cmp == 0 {
				return uint16(addr)
			}
			if cmp < 0 {
				hi = mid - 1
			} else {
				lo = mid + 1
			}
		}
		return 0
	}

	if err := vm.write8(parseBuf+1, byte(len(spans))); err != nil {
		return err
	}
	for idx, sp := range spans {
		dictMatch := lookup(raw[sp.pos : sp.pos+sp.len])
		rec := parseBuf + 2 + idx*4
		if err := vm.write16(rec, dictMatch); err != nil {
			return err
		}
		if err := vm.write8(rec+2, byte(sp.len)); err != nil {
			return err
		}
		if err := vm.write8(rec+3, byte(2+sp.pos)); err != nil {
			return err
		}
	}
	return nil
}

func (vm *testZVM) readOperandsVAR(numTypeBytes int) ([]uint16, error) {
	var types []byte
	for t := 0; t < numTypeBytes; t++ {
		tb, err := vm.fetch8()
		if err != nil {
			return nil, err
		}
		for shift := 6; shift >= 0; shift -= 2 {
			types = append(types, (tb>>uint(shift))&3)
		}
	}
	var ops []uint16
	for _, ty := range types {
		if ty == 3 {
			break
		}
		v, err := vm.readOpByType(ty)
		if err != nil {
			return nil, err
		}
		ops = append(ops, v)
	}
	return ops, nil
}

func (vm *testZVM) readOpByType(ty byte) (uint16, error) {
	switch ty {
	case 0: // Large 2B const
		return vm.fetch16()
	case 1: // Small 1B const
		b, err := vm.fetch8()
		return uint16(b), err
	case 2: // Variable
		v, err := vm.fetch8()
		if err != nil {
			return 0, err
		}
		return vm.readVar(v, false)
	default:
		return 0, fmt.Errorf("omitted operand read")
	}
}

func (vm *testZVM) run(maxSteps int) error {
	for step := 0; step < maxSteps && !vm.halted; step++ {
		op, err := vm.fetch8()
		if err != nil {
			return err
		}

		// Extended opcode ($BE)
		if op == 0xBE {
			extOp, err := vm.fetch8()
			if err != nil {
				return err
			}
			_, err = vm.readOperandsVAR(1)
			if err != nil {
				return err
			}
			storeVar, err := vm.fetch8()
			if err != nil {
				return err
			}
			switch extOp {
			case 0x00: // save -> store 1
				dyn := make([]byte, vm.staticBase)
				copy(dyn, vm.mem[:vm.staticBase])
				frames := make([]zFrame, len(vm.frames))
				copy(frames, vm.frames)
				stk := make([]uint16, len(vm.stack))
				copy(stk, vm.stack)
				vm.saved = &zSnapshot{
					dynMem:   dyn,
					frames:   frames,
					stack:    stk,
					pc:       vm.pc,
					storeVar: storeVar,
				}
				if err := vm.writeVar(storeVar, 1, false); err != nil {
					return err
				}
			case 0x01: // restore -> resumes at save with value 2, or stores 0 if none
				if vm.saved == nil {
					if err := vm.writeVar(storeVar, 0, false); err != nil {
						return err
					}
					continue
				}
				copy(vm.mem[:vm.staticBase], vm.saved.dynMem)
				vm.frames = make([]zFrame, len(vm.saved.frames))
				copy(vm.frames, vm.saved.frames)
				vm.stack = make([]uint16, len(vm.saved.stack))
				copy(vm.stack, vm.saved.stack)
				vm.pc = vm.saved.pc
				if err := vm.writeVar(vm.saved.storeVar, 2, false); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unhandled EXT opcode 0x%02X", extOp)
			}
			continue
		}

		// Short form (0OP or 1OP)
		if op >= 0x80 && op <= 0xBF {
			opType := (op >> 4) & 3
			code := op & 0x0F
			if opType == 3 {
				// 0OP
				switch code {
				case 0x00: // rtrue
					if err := vm.retRoutine(1); err != nil {
						return err
					}
				case 0x01: // rfalse
					if err := vm.retRoutine(0); err != nil {
						return err
					}
				case 0x02: // print
					nextPC, err := vm.decodeZString(vm.pc)
					if err != nil {
						return err
					}
					vm.pc = nextPC
				case 0x03: // print_ret
					nextPC, err := vm.decodeZString(vm.pc)
					if err != nil {
						return err
					}
					vm.pc = nextPC
					vm.writeChar('\n')
					if err := vm.retRoutine(1); err != nil {
						return err
					}
				case 0x04: // nop
				case 0x07: // restart
					vm.resetMemory()
				case 0x08: // ret_popped
					v, err := vm.pop()
					if err != nil {
						return err
					}
					if err := vm.retRoutine(v); err != nil {
						return err
					}
				case 0x0A: // quit
					vm.halted = true
				case 0x0B: // new_line
					vm.writeChar('\n')
				default:
					return fmt.Errorf("unhandled 0OP 0x%02X", op)
				}
			} else {
				// 1OP
				a, err := vm.readOpByType(opType)
				if err != nil {
					return err
				}
				switch code {
				case 0x00: // jz
					if err := vm.doBranch(a == 0); err != nil {
						return err
					}
				case 0x08: // call_1s
					sv, err := vm.fetch8()
					if err != nil {
						return err
					}
					if err := vm.callRoutine(a, nil, true, sv); err != nil {
						return err
					}
				case 0x0B: // ret
					if err := vm.retRoutine(a); err != nil {
						return err
					}
				case 0x0C: // jump
					vm.pc += int(int16(a)) - 2
				case 0x0D: // print_paddr
					if _, err := vm.decodeZString(int(a) * vm.divisor); err != nil {
						return err
					}
				case 0x0E: // load (in-place read of variable ref!)
					sv, err := vm.fetch8()
					if err != nil {
						return err
					}
					v, err := vm.readVar(byte(a), true)
					if err != nil {
						return err
					}
					if err := vm.writeVar(sv, v, false); err != nil {
						return err
					}
				case 0x0F: // call_1n
					if err := vm.callRoutine(a, nil, false, 0); err != nil {
						return err
					}
				default:
					return fmt.Errorf("unhandled 1OP 0x%02X", op)
				}
			}
			continue
		}

		// Variable form (0xC0..0xFF): either 2OP VAR (bit 5 == 0) or VAR (bit 5 == 1)
		if op >= 0xC0 {
			numTypeBytes := 1
			if op == 0xEC || op == 0xFA {
				numTypeBytes = 2
			}
			ops, err := vm.readOperandsVAR(numTypeBytes)
			if err != nil {
				return err
			}
			if (op & 0x20) == 0 {
				if err := vm.exec2OP(op&0x1F, ops); err != nil {
					return err
				}
				continue
			}
			code := op & 0x1F
			switch code {
			case 0x00, 0x0C: // call_vs, call_vs2
				sv, err := vm.fetch8()
				if err != nil {
					return err
				}
				if err := vm.callRoutine(ops[0], ops[1:], true, sv); err != nil {
					return err
				}
			case 0x01: // storew
				if err := vm.write16(int(ops[0])+2*int(int16(ops[1])), ops[2]); err != nil {
					return err
				}
			case 0x02: // storeb
				if err := vm.write8(int(ops[0])+int(int16(ops[1])), byte(ops[2])); err != nil {
					return err
				}
			case 0x04: // aread
				sv, err := vm.fetch8()
				if err != nil {
					return err
				}
				if vm.inputIdx >= len(vm.inputs) {
					vm.halted = true
					return nil
				}
				line := ir.NormalizeNFC(vm.inputs[vm.inputIdx])
				vm.inputIdx++
				textBuf := int(ops[0])
				var parseBuf int
				if len(ops) >= 2 {
					parseBuf = int(ops[1])
				}
				maxLenB, err := vm.read8(textBuf)
				if err != nil {
					return err
				}
				maxLen := int(maxLenB)
				var zbytes []byte
				for i := 0; i < len(line) && len(zbytes) < maxLen; {
					r, w := utf8.DecodeRuneInString(line[i:])
					i += w
					if r == '\r' || r == '\n' {
						continue
					}
					zb := vm.runeToZSCII(r)
					if zb >= 'A' && zb <= 'Z' {
						zb += 32
					}
					zbytes = append(zbytes, zb)
				}
				if err := vm.write8(textBuf+1, byte(len(zbytes))); err != nil {
					return err
				}
				for idx, zb := range zbytes {
					if err := vm.write8(textBuf+2+idx, zb); err != nil {
						return err
					}
				}
				if parseBuf != 0 {
					if err := vm.tokenise(textBuf, parseBuf); err != nil {
						return err
					}
				}
				if err := vm.writeVar(sv, 13, false); err != nil {
					return err
				}
			case 0x05: // print_char
				vm.emitZSCII(ops[0])
			case 0x06: // print_num
				vm.writeString(fmt.Sprintf("%d", int16(ops[0])))
			case 0x0A: // split_window
				vm.allocateUpper(int(ops[0]))
			case 0x0B: // set_window
				vm.curWin = int(ops[0])
			case 0x0D: // erase_window
				w := int(int16(ops[0]))
				if w == 1 || w == -1 {
					vm.allocateUpper(vm.upperRows)
				}
				if w == 0 || w == -1 {
					vm.out.Reset()
				}
			case 0x0E: // erase_line
				if vm.curWin == 1 && vm.gridRow >= 0 && vm.gridRow < vm.upperRows {
					start := 0
					if int16(ops[0]) == 0 {
						start = vm.gridCol
					}
					for c := start; c < vm.screenW; c++ {
						vm.grid[vm.gridRow][c] = ' '
					}
				}
			case 0x0F: // set_cursor(row, col)
				if len(ops) >= 2 {
					vm.gridRow = int(int16(ops[0])) - 1
					vm.gridCol = int(int16(ops[1])) - 1
				}
			case 0x07: // random
				sv, err := vm.fetch8()
				if err != nil {
					return err
				}
				n := int(int16(ops[0]))
				var res uint16
				if n <= 0 {
					vm.rng = rand.New(rand.NewSource(int64(-n)))
					res = 0
				} else {
					res = uint16(1 + vm.rng.Intn(n))
				}
				if err := vm.writeVar(sv, res, false); err != nil {
					return err
				}
			case 0x08: // push
				vm.push(ops[0])
			case 0x09: // pull
				v, err := vm.pop()
				if err != nil {
					return err
				}
				if err := vm.writeVar(byte(ops[0]), v, true); err != nil {
					return err
				}
			case 0x11: // set_text_style
				vm.styleFlags = ops[0]
				vm.styleEvents = append(vm.styleEvents, fmt.Sprintf("text_style:%d", ops[0]))
			case 0x19, 0x1A: // call_vn, call_vn2
				if err := vm.callRoutine(ops[0], ops[1:], false, 0); err != nil {
					return err
				}
			case 0x1B: // tokenise
				var pBuf int
				if len(ops) >= 2 {
					pBuf = int(ops[1])
				}
				if err := vm.tokenise(int(ops[0]), pBuf); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unhandled VAR opcode 0x%02X", op)
			}
			continue
		}

		// Long form 2OP (0x00..0x7F)
		ty0 := byte(1)
		if (op & 0x40) != 0 {
			ty0 = 2
		}
		ty1 := byte(1)
		if (op & 0x20) != 0 {
			ty1 = 2
		}
		a, err := vm.readOpByType(ty0)
		if err != nil {
			return err
		}
		b, err := vm.readOpByType(ty1)
		if err != nil {
			return err
		}
		if err := vm.exec2OP(op&0x1F, []uint16{a, b}); err != nil {
			return err
		}
	}
	if !vm.halted {
		return fmt.Errorf("ZVM exceeded step limit %d", maxSteps)
	}
	return nil
}

func (vm *testZVM) exec2OP(code byte, ops []uint16) error {
	switch code {
	case 0x01: // je
		hit := false
		for _, v := range ops[1:] {
			if ops[0] == v {
				hit = true
				break
			}
		}
		return vm.doBranch(hit)
	case 0x02: // jl
		return vm.doBranch(int16(ops[0]) < int16(ops[1]))
	case 0x03: // jg
		return vm.doBranch(int16(ops[0]) > int16(ops[1]))
	case 0x08: // or
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		return vm.writeVar(sv, ops[0]|ops[1], false)
	case 0x09: // and
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		return vm.writeVar(sv, ops[0]&ops[1], false)
	case 0x0D: // store (in-place!)
		return vm.writeVar(byte(ops[0]), ops[1], true)
	case 0x0F: // loadw
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		v, err := vm.read16(int(ops[0]) + 2*int(int16(ops[1])))
		if err != nil {
			return err
		}
		return vm.writeVar(sv, v, false)
	case 0x10: // loadb
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		v, err := vm.read8(int(ops[0]) + int(int16(ops[1])))
		if err != nil {
			return err
		}
		return vm.writeVar(sv, uint16(v), false)
	case 0x14: // add
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		return vm.writeVar(sv, uint16(int16(ops[0])+int16(ops[1])), false)
	case 0x15: // sub
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		return vm.writeVar(sv, uint16(int16(ops[0])-int16(ops[1])), false)
	case 0x16: // mul
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		return vm.writeVar(sv, uint16(int16(ops[0])*int16(ops[1])), false)
	case 0x17: // div
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		if int16(ops[1]) == 0 {
			return fmt.Errorf("zvm division by zero")
		}
		return vm.writeVar(sv, uint16(int16(ops[0])/int16(ops[1])), false)
	case 0x18: // mod
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		if int16(ops[1]) == 0 {
			return fmt.Errorf("zvm mod by zero")
		}
		return vm.writeVar(sv, uint16(int16(ops[0])%int16(ops[1])), false)
	case 0x19: // call_2s
		sv, err := vm.fetch8()
		if err != nil {
			return err
		}
		return vm.callRoutine(ops[0], ops[1:2], true, sv)
	case 0x1A: // call_2n
		return vm.callRoutine(ops[0], ops[1:2], false, 0)
	case 0x1B: // set_colour
		vm.styleFg = ops[0]
		vm.styleBg = ops[1]
		vm.styleEvents = append(vm.styleEvents, fmt.Sprintf("set_colour:%d,%d", ops[0], ops[1]))
		return nil
	default:
		return fmt.Errorf("unhandled 2OP 0x%02X", code)
	}
}
