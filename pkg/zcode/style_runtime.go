package zcode

// emitRtStyle emits Z-machine runtime helpers for the presentation command
// state: per-channel stacks of previous values, plus native set_text_style /
// set_colour application. Channel layout matches tagreg/style usage:
// 0=fg, 1=bg, 2=bold, 3=italic, 4=reverse, 5=fixed.
func (c *compiler) emitRtStyle() {
	// rt_style_apply()
	c.addRt("rt_style_apply", 4, func(rb *RoutineBuilder) {
		// L0=flags, L1=fg colour (1..12), L2=bg colour, L3=temp byte
		rb.Store(LocalVar(0), Imm(0))

		addFlag := func(channel, bit int) {
			skip := rb.NewLabel("sf")
			rb.LoadB(SymAddr("STYLE_STATE"), Imm(channel), LocalVar(3))
			rb.Jz(Var(LocalVar(3)), true, skip)
			rb.Or(Var(LocalVar(0)), Imm(bit), LocalVar(0))
			rb.Label(skip)
		}
		addFlag(2, 2) // bold
		addFlag(3, 4) // italic
		addFlag(4, 1) // reverse
		addFlag(5, 8) // fixed

		rb.LoadB(SymAddr("STYLE_STATE"), Imm(0), LocalVar(1))
		rb.Add(Var(LocalVar(1)), Imm(1), LocalVar(1))
		rb.LoadB(SymAddr("STYLE_STATE"), Imm(1), LocalVar(2))
		rb.Add(Var(LocalVar(2)), Imm(1), LocalVar(2))
		rb.SetTextStyle(Var(LocalVar(0)))
		rb.SetColour(Var(LocalVar(1)), Var(LocalVar(2)))
		rb.RTrue()
	})

	// rt_style_open(channel, value)
	c.addRt("rt_style_open", 5, func(rb *RoutineBuilder) {
		skipPush := rb.NewLabel("sop")
		afterPush := rb.NewLabel("sap")

		// old value from STYLE_STATE[channel]
		rb.Add(SymAddr("STYLE_STATE"), Var(LocalVar(0)), LocalVar(4))
		rb.LoadB(Var(LocalVar(4)), Imm(0), LocalVar(3))

		// depth = STYLE_DEPTH[channel]
		rb.Add(SymAddr("STYLE_DEPTH"), Var(LocalVar(0)), LocalVar(4))
		rb.LoadB(Var(LocalVar(4)), Imm(0), LocalVar(2))
		rb.Jl(Var(LocalVar(2)), Imm(16), false, skipPush)
		rb.Mul(Var(LocalVar(0)), Imm(16), GlobalVar(gScratch1))
		rb.Add(Var(GlobalVar(gScratch1)), Var(LocalVar(2)), GlobalVar(gScratch1))
		rb.StoreB(SymAddr("STYLE_STACKS"), Var(GlobalVar(gScratch1)), Var(LocalVar(3)))
		rb.Add(Var(LocalVar(2)), Imm(1), LocalVar(2))
		rb.StoreB(Var(LocalVar(4)), Imm(0), Var(LocalVar(2)))
		rb.Label(skipPush)

		// state[channel] = value
		rb.Add(SymAddr("STYLE_STATE"), Var(LocalVar(0)), LocalVar(4))
		rb.StoreB(Var(LocalVar(4)), Imm(0), Var(LocalVar(1)))
		rb.CallN(SymPacked("rt_style_apply"))
		rb.Label(afterPush)
		rb.RTrue()
	})

	// rt_style_close(channel)
	c.addRt("rt_style_close", 4, func(rb *RoutineBuilder) {
		hasDepth := rb.NewLabel("shd")
		done := rb.NewLabel("sdn")

		rb.Add(SymAddr("STYLE_DEPTH"), Var(LocalVar(0)), LocalVar(3))
		rb.LoadB(Var(LocalVar(3)), Imm(0), LocalVar(2))
		rb.Jg(Var(LocalVar(2)), Imm(0), true, hasDepth)

		// Underflow: reset channel to default (0).
		rb.Add(SymAddr("STYLE_STATE"), Var(LocalVar(0)), LocalVar(3))
		rb.StoreB(Var(LocalVar(3)), Imm(0), Imm(0))
		rb.Jump(done)

		rb.Label(hasDepth)
		rb.Sub(Var(LocalVar(2)), Imm(1), LocalVar(2))
		rb.Add(SymAddr("STYLE_DEPTH"), Var(LocalVar(0)), LocalVar(3))
		rb.StoreB(Var(LocalVar(3)), Imm(0), Var(LocalVar(2)))
		rb.Mul(Var(LocalVar(0)), Imm(16), GlobalVar(gScratch1))
		rb.Add(Var(GlobalVar(gScratch1)), Var(LocalVar(2)), GlobalVar(gScratch1))
		rb.LoadB(SymAddr("STYLE_STACKS"), Var(GlobalVar(gScratch1)), LocalVar(1))
		rb.Add(SymAddr("STYLE_STATE"), Var(LocalVar(0)), LocalVar(3))
		rb.StoreB(Var(LocalVar(3)), Imm(0), Var(LocalVar(1)))

		rb.Label(done)
		rb.CallN(SymPacked("rt_style_apply"))
		rb.RTrue()
	})

	// rt_style_reset()
	c.addRt("rt_style_reset", 2, func(rb *RoutineBuilder) {
		top := rb.NewLabel("srt")
		done := rb.NewLabel("srd")
		rb.Store(LocalVar(0), Imm(0))
		rb.Label(top)
		rb.Jl(Var(LocalVar(0)), Imm(6), false, done)
		rb.StoreB(SymAddr("STYLE_STATE"), Var(LocalVar(0)), Imm(0))
		rb.StoreB(SymAddr("STYLE_DEPTH"), Var(LocalVar(0)), Imm(0))
		rb.Add(Var(LocalVar(0)), Imm(1), LocalVar(0))
		rb.Jump(top)
		rb.Label(done)
		rb.CallN(SymPacked("rt_style_apply"))
		rb.RTrue()
	})
}
