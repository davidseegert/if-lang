package glulx

// emitRtStyle emits Glulx runtime helpers for the presentation command state.
//
// Glk has no per-run colour opcode; we map the combined state onto the custom
// style_User1 slot with style hints and call glk_set_style. Style hints are
// suggestions and many interpreters only consult them when a window is opened,
// so this is best-effort on real Glk libraries; the VM state/stack semantics are
// fully implemented.
func (c *compiler) emitRtStyle() {
	// rt_style_rgb(colorIndex) -> 0xRRGGBB
	fb := NewFuncBuilder("rt_style_rgb", 2)
	rgb := []int32{
		0x000000, // default (unused)
		0x000000, // black
		0xCC3333, // red
		0x2E9A4A, // green
		0xC99700, // yellow
		0x3366CC, // blue
		0xB33FC4, // magenta
		0x0E8A9C, // cyan
		0xFFFFFF, // white
		0xC0C0C0, // lightgray
		0x808080, // mediumgray
		0x404040, // darkgray
	}
	for i := 0; i < 12; i++ {
		next := fb.NewLabel("rgb_n")
		fb.JNE(Local(0), Imm(int32(i)), next)
		fb.Return(Imm(rgb[i]))
		fb.Mark(next)
	}
	fb.Return(Imm(0))
	c.asm.AddFunc(fb)

	// rt_style_apply()
	fb = NewFuncBuilder("rt_style_apply", 6)
	// L0=style index, L1=temp, L2=color index, L3=rgb, L4=any-state, L5=spare
	setBoolHint := func(stateIdx int, hint int, onVal, offVal int32) {
		on := fb.NewLabel("sb_on")
		done := fb.NewLabel("sb_dn")
		fb.ALoad(Sym("g_style_state"), Imm(int32(stateIdx)), Local(1))
		fb.JNZ(Local(1), on)
		fb.CallGlk(0x00B0, []Operand{Imm(3), Imm(7), Imm(int32(hint)), Imm(offVal)}, Discard())
		fb.Jump(done)
		fb.Mark(on)
		fb.CallGlk(0x00B0, []Operand{Imm(3), Imm(7), Imm(int32(hint)), Imm(onVal)}, Discard())
		fb.Mark(done)
	}
	// bold, italic, reverse, fixed (proportional is inverted)
	setBoolHint(2, 4, 1, 0) // Weight
	setBoolHint(3, 5, 1, 0) // Oblique
	setBoolHint(4, 9, 1, 0) // ReverseColor
	setBoolHint(5, 6, 0, 1) // Proportional: fixed => 0, else 1

	setColorHint := func(stateIdx, hint int) {
		def := fb.NewLabel("sc_def")
		done := fb.NewLabel("sc_dn")
		fb.ALoad(Sym("g_style_state"), Imm(int32(stateIdx)), Local(2))
		fb.JZ(Local(2), def)
		fb.CallFI("rt_style_rgb", Local(2), Local(3))
		fb.CallGlk(0x00B0, []Operand{Imm(3), Imm(7), Imm(int32(hint)), Local(3)}, Discard())
		fb.Jump(done)
		fb.Mark(def)
		fb.CallGlk(0x00B1, []Operand{Imm(3), Imm(7), Imm(int32(hint))}, Discard())
		fb.Mark(done)
	}
	setColorHint(0, 7) // TextColor
	setColorHint(1, 8) // BackColor

	// any non-zero state => User1 (7), otherwise Normal (0)
	fb.Copy(Zero(), Local(4))
	for i := 0; i < 6; i++ {
		fb.ALoad(Sym("g_style_state"), Imm(int32(i)), Local(1))
		fb.BitOr(Local(4), Local(1), Local(4))
	}
	normal := fb.NewLabel("sn_norm")
	doneStyle := fb.NewLabel("sn_done")
	fb.Copy(Imm(7), Local(0))
	fb.JNZ(Local(4), doneStyle)
	fb.Mark(normal)
	fb.Copy(Zero(), Local(0))
	fb.Mark(doneStyle)
	fb.CallGlk(0x0086, []Operand{Local(0)}, Discard())
	fb.ReturnZero()
	c.asm.AddFunc(fb)

	// rt_style_open(channel, value)
	fb = NewFuncBuilder("rt_style_open", 5)
	skipPush := fb.NewLabel("so_skip")
	fb.ALoad(Sym("g_style_depth"), Local(0), Local(2))
	fb.JGE(Local(2), Imm(16), skipPush)
	fb.ALoad(Sym("g_style_state"), Local(0), Local(3))
	fb.Mul(Local(0), Imm(16), Local(4))
	fb.Add(Local(4), Local(2), Local(4))
	fb.AStore(Sym("g_style_stack"), Local(4), Local(3))
	fb.Add(Local(2), Imm(1), Local(2))
	fb.AStore(Sym("g_style_depth"), Local(0), Local(2))
	fb.Mark(skipPush)
	fb.AStore(Sym("g_style_state"), Local(0), Local(1))
	fb.CallF("rt_style_apply", Discard())
	fb.ReturnZero()
	c.asm.AddFunc(fb)

	// rt_style_close(channel)
	fb = NewFuncBuilder("rt_style_close", 4)
	hasDepth := fb.NewLabel("sh_has")
	done := fb.NewLabel("sh_done")
	fb.ALoad(Sym("g_style_depth"), Local(0), Local(1))
	fb.JGT(Local(1), Zero(), hasDepth)
	fb.AStore(Sym("g_style_state"), Local(0), Zero())
	fb.Jump(done)
	fb.Mark(hasDepth)
	fb.Sub(Local(1), Imm(1), Local(1))
	fb.AStore(Sym("g_style_depth"), Local(0), Local(1))
	fb.Mul(Local(0), Imm(16), Local(2))
	fb.Add(Local(2), Local(1), Local(2))
	fb.ALoad(Sym("g_style_stack"), Local(2), Local(3))
	fb.AStore(Sym("g_style_state"), Local(0), Local(3))
	fb.Mark(done)
	fb.CallF("rt_style_apply", Discard())
	fb.ReturnZero()
	c.asm.AddFunc(fb)

	// rt_style_reset()
	fb = NewFuncBuilder("rt_style_reset", 1)
	for i := 0; i < 6; i++ {
		fb.AStore(Sym("g_style_state"), Imm(int32(i)), Zero())
		fb.AStore(Sym("g_style_depth"), Imm(int32(i)), Zero())
	}
	fb.CallF("rt_style_apply", Discard())
	fb.ReturnZero()
	c.asm.AddFunc(fb)
}
