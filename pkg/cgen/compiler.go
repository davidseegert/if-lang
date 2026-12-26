package cgen

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidseegert/if-lang/pkg/bytecode"
	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/tagreg"
)

// CompileOptions configures compiling a .if game directory to ANSI C89 source.
type CompileOptions struct {
	GameDir    string
	OutputPath string
	WarnWriter io.Writer
	Tags       *bool // override $ _tags (default true)
}

// CompileResult describes the generated C source output.
type CompileResult struct {
	CSource    string
	Warnings   []string
	OutputPath string
	NumRooms   int
	NumObjects int
}

const (
	cOpStyle = 28
)

// Built-in word IDs encoded in IfInstr.a for OpWord.
const (
	wUnknown = iota
	wGoto
	wLook
	wReset
	wQuit
	wSave
	wLoad
	wStack
	wStackSize
	wDup
	wDrop
	wSwap
	wOver
	wPrint
	wNot
	wAnd
	wOr
	wAndAll
	wOrAll
	wAndN
	wOrN
	wAdd
	wSub
	wMul
	wDiv
	wMod
	wMin
	wMax
	wFloor
	wAbs
	wTimeMs
	wRandom
	wPick
	wStrConcat
	wStrContains
	wStrLen
	wStrLower
	wStrUpper
	wStrTrim
	wStrStartsWith
	wStrEndsWith
	wStrSplit
	wToNumber
	wEq
	wNeq
	wGt
	wLt
	wGte
	wLte
	wPlayerInventory
	wPlayerInventoryPrint
	wAmbiguousObjects
	wPlayerSet
	wPlayerTake
	wPlayerDrop
	wPlayerUse
	wPlayerHas
	wObjectMove
	wObjectHide
	wObjectShow
	wObjectParent
	wObjectInside
	wObjectCount
	wObjectChildren
	wObjectChildrenPrint
	wObjectMoved
	wObjectDescribe
	wObjectsHere
	wRoomName
	wObjectName
	wCurrentRoomName
	wCurrentObjectName
	wSet
	wGet
	wUnset
	wExists
	wCall
	wWordOf
	wInput
	wInputWord
	wInputNumber
	wInputFloat
	wInputPassword
	wMudUnsupported
)

var cWordIDs = map[string]int{
	"goto":                   wGoto,
	"look":                   wLook,
	"reset":                  wReset,
	"quit":                   wQuit,
	"save":                   wSave,
	"load":                   wLoad,
	"stack":                  wStack,
	"stack_size":             wStackSize,
	"dup":                    wDup,
	"drop":                   wDrop,
	"swap":                   wSwap,
	"over":                   wOver,
	"print":                  wPrint,
	"not":                    wNot,
	"and":                    wAnd,
	"or":                     wOr,
	"and_all":                wAndAll,
	"or_all":                 wOrAll,
	"and_n":                  wAndN,
	"or_n":                   wOrN,
	"+":                      wAdd,
	"-":                      wSub,
	"*":                      wMul,
	"/":                      wDiv,
	"mod":                    wMod,
	"min":                    wMin,
	"max":                    wMax,
	"floor":                  wFloor,
	"abs":                    wAbs,
	"time_ms":                wTimeMs,
	"random":                 wRandom,
	"pick":                   wPick,
	"str_concat":             wStrConcat,
	"str_contains":           wStrContains,
	"str_len":                wStrLen,
	"str_lower":              wStrLower,
	"str_upper":              wStrUpper,
	"str_trim":               wStrTrim,
	"str_starts_with":        wStrStartsWith,
	"str_ends_with":          wStrEndsWith,
	"str_split":              wStrSplit,
	"to_number":              wToNumber,
	"=":                      wEq,
	"!=":                     wNeq,
	">":                      wGt,
	"<":                      wLt,
	">=":                     wGte,
	"<=":                     wLte,
	"player_inventory":       wPlayerInventory,
	"player_inventory_print": wPlayerInventoryPrint,
	"ambiguous_objects":      wAmbiguousObjects,
	"player_set":             wPlayerSet,
	"player_take":            wPlayerTake,
	"player_drop":            wPlayerDrop,
	"player_use":             wPlayerUse,
	"player_has":             wPlayerHas,
	"object_move":            wObjectMove,
	"object_hide":            wObjectHide,
	"object_show":            wObjectShow,
	"object_parent":          wObjectParent,
	"object_inside":          wObjectInside,
	"object_count":           wObjectCount,
	"object_children":        wObjectChildren,
	"object_children_print":  wObjectChildrenPrint,
	"object_moved":           wObjectMoved,
	"object_describe":        wObjectDescribe,
	"objects_here":           wObjectsHere,
	"room_name":              wRoomName,
	"object_name":            wObjectName,
	"current_room_name":      wCurrentRoomName,
	"current_object_name":    wCurrentObjectName,
	"set":                    wSet,
	"get":                    wGet,
	"unset":                  wUnset,
	"exists":                 wExists,
	"call":                   wCall,
	"word_of":                wWordOf,
	"input":                  wInput,
	"input_word":             wInputWord,
	"input_number":           wInputNumber,
	"input_float":            wInputFloat,
	"input_password":         wInputPassword,
	"mud_unsupported":        wMudUnsupported,
}

type cInstr struct {
	op     int
	a      int
	b      int
	c      int
	num    float64
	str    string
	hasStr bool
}

type cBytecode struct {
	code    []cInstr
	fnStart []int
	fnLen   []int
}

// Compile compiles a .if project directory into a self-contained ANSI C89
// bytecode VM source file.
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

	prog := bytecode.Compile(proj, bytecode.CompileOptions{
		TargetName: "C CLI",
		TargetCaps: ir.CapsCGen,
		Tags:       tags,
	})

	cSrc := renderC(prog, tags)

	if opts.WarnWriter != nil {
		for _, w := range prog.Warnings {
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
		if err := os.WriteFile(opts.OutputPath, []byte(cSrc), 0644); err != nil {
			return nil, err
		}
	}

	return &CompileResult{
		CSource:    cSrc,
		Warnings:   prog.Warnings,
		OutputPath: opts.OutputPath,
		NumRooms:   len(prog.Rooms),
		NumObjects: len(prog.Objs),
	}, nil
}

func lowerCBytecode(funcs [][]bytecode.Instr, tags bool) cBytecode {
	var res cBytecode
	res.fnStart = make([]int, len(funcs))
	res.fnLen = make([]int, len(funcs))

	for fi, fn := range funcs {
		start := len(res.code)
		pcMap := make([]int, len(fn)+1)
		var out []cInstr

		for oldPC, in := range fn {
			pcMap[oldPC] = len(out)
			switch in.Op {
			case bytecode.OpText:
				if tags {
					if st, ok := tagreg.ParseStyleTag(in.Str); ok {
						sub, idx := encodeStyleOp(st)
						if sub >= 0 {
							out = append(out, cInstr{op: cOpStyle, a: sub, b: idx})
							continue
						}
					}
				}
				chunks := splitUTF8Chunks(in.Str, 350)
				for _, ch := range chunks {
					out = append(out, cInstr{op: bytecode.OpText, str: ch, hasStr: true})
				}
			case bytecode.OpLineEnd:
				out = append(out, cInstr{op: bytecode.OpLineEnd, a: boolToInt(in.Flag)})
			case bytecode.OpPushLit:
				hasStr := in.A == bytecode.TyStr || in.A == bytecode.TyRoom || in.A == bytecode.TyObj
				out = append(out, cInstr{op: bytecode.OpPushLit, a: in.A, b: in.B, num: in.Num, str: in.Str, hasStr: hasStr})
			case bytecode.OpPushRef:
				out = append(out, cInstr{op: bytecode.OpPushRef, a: in.A, b: in.B})
			case bytecode.OpWord:
				wid := cWordIDs[in.Str]
				out = append(out, cInstr{op: bytecode.OpWord, a: wid})
			case bytecode.OpCall:
				out = append(out, cInstr{op: bytecode.OpCall, a: in.A, b: boolToInt(in.Flag)})
			case bytecode.OpFlowCheck:
				out = append(out, cInstr{op: bytecode.OpFlowCheck, a: in.A, b: in.B, c: boolToInt(in.Flag)})
			case bytecode.OpErr:
				out = append(out, cInstr{op: bytecode.OpErr, str: in.Str, hasStr: true})
			default:
				out = append(out, cInstr{op: in.Op, a: in.A, b: in.B, c: in.C})
			}
		}
		pcMap[len(fn)] = len(out)

		// Remap function-local jump targets after OpText chunking.
		remap := func(target int) int {
			if target < 0 {
				return target
			}
			if target >= len(pcMap) {
				return pcMap[len(pcMap)-1]
			}
			return pcMap[target]
		}
		for i := range out {
			switch out[i].op {
			case bytecode.OpJmp, bytecode.OpJz, bytecode.OpIterNext:
				out[i].a = remap(out[i].a)
			case bytecode.OpIterEnter:
				out[i].b = remap(out[i].b)
			case bytecode.OpFlowCheck:
				out[i].a = remap(out[i].a)
				out[i].b = remap(out[i].b)
			}
		}

		res.fnStart[fi] = start
		res.fnLen[fi] = len(out)
		res.code = append(res.code, out...)
	}
	return res
}

func encodeStyleOp(st tagreg.StyleTag) (int, int) {
	switch st.Kind {
	case tagreg.StyleFg:
		if st.Close {
			return 1, 0
		}
		return 0, tagreg.PaletteIndex(st.Color)
	case tagreg.StyleBg:
		if st.Close {
			return 3, 0
		}
		return 2, tagreg.PaletteIndex(st.Color)
	case tagreg.StyleBold:
		if st.Close {
			return 5, 0
		}
		return 4, 0
	case tagreg.StyleItalic:
		if st.Close {
			return 5, 1
		}
		return 4, 1
	case tagreg.StyleReverse:
		if st.Close {
			return 5, 2
		}
		return 4, 2
	case tagreg.StyleFixed:
		if st.Close {
			return 5, 3
		}
		return 4, 3
	case tagreg.StyleReset:
		return 6, 0
	}
	return -1, 0
}

func splitUTF8Chunks(s string, maxBytes int) []string {
	if len(s) <= maxBytes {
		return []string{s}
	}
	var chunks []string
	for len(s) > 0 {
		n := len(s)
		if n > maxBytes {
			n = maxBytes
			for n > 0 && (s[n]&0xC0) == 0x80 {
				n--
			}
			if n == 0 {
				n = maxBytes
			}
		}
		chunks = append(chunks, s[:n])
		s = s[n:]
	}
	return chunks
}

func cQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if ch >= 32 && ch <= 126 {
				b.WriteByte(ch)
			} else {
				fmt.Fprintf(&b, `\%03o`, ch)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func cLitExpr(lv bytecode.LiteralVal) string {
	strLit := "NULL"
	if lv.Ty == bytecode.TyStr || lv.Ty == bytecode.TyRoom || lv.Ty == bytecode.TyObj {
		strLit = cQuote(lv.Str)
	}
	return fmt.Sprintf("make_val(%d, %.17g, %d, %s)", lv.Ty, lv.Num, lv.ID, strLit)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
