package engine

// Output helpers manage the optional [[PRE_START]] / [[PRE_END]] protocol
// wrappers around contiguous preformatted (|) output blocks.

const (
	preStartProtocolLine = "[[PRE_START]]"
	preEndProtocolLine   = "[[PRE_END]]"
)

func (e *Engine) preControlCodesEnabled() bool {
	return e.GetConfigBool("_pre_control_codes", false)
}

func (e *Engine) endPreBlock() {
	if !e.preBlockOpen {
		return
	}
	e.preBlockOpen = false
	if e.IO != nil {
		e.IO.Println(preEndProtocolLine)
	}
}

func (e *Engine) flushPreBlock() {
	e.endPreBlock()
}

func (e *Engine) printOut(args ...interface{}) {
	e.endPreBlock()
	if e.IO != nil {
		e.IO.Print(args...)
	}
}

func (e *Engine) printfOut(format string, args ...interface{}) {
	e.endPreBlock()
	if e.IO != nil {
		e.IO.Printf(format, args...)
	}
}

func (e *Engine) printlnOut(args ...interface{}) {
	e.endPreBlock()
	if e.IO != nil {
		e.IO.Println(args...)
	}
}

// rawLineOut prints one preformatted (|) line and wraps contiguous preformatted
// output in [[PRE_START]] / [[PRE_END]] when _pre_control_codes is enabled.
func (e *Engine) rawLineOut(line string) {
	if e.IO == nil {
		return
	}
	if !e.preControlCodesEnabled() {
		e.endPreBlock()
		e.IO.Println(line)
		return
	}
	if !e.preBlockOpen {
		e.preBlockOpen = true
		e.IO.Println(preStartProtocolLine)
	}
	e.IO.Println(line)
}
