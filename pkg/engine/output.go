package engine

import (
	"fmt"
	"sync/atomic"
)

// tagsEnabled reports whether <#...#> output commands should be emitted.
// Defaults to true; set `$ _tags false` (or pass --tags=false) for clean output.
func (e *Engine) tagsEnabled() bool {
	return e.GetConfigBool("_tags", true)
}

// filterOut applies the global tag switch to a raw output chunk. It returns
// ("", false) when the chunk consists only of suppressed protocol tags.
func (e *Engine) filterOut(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	if e.tagsEnabled() {
		return raw, true
	}
	filtered := FilterProtocol(raw)
	if filtered == "" {
		return "", false
	}
	return filtered, true
}

func (e *Engine) noteOutput() {
	atomic.AddUint64(&e.outputCalls, 1)
}

func (e *Engine) outputCount() uint64 {
	return atomic.LoadUint64(&e.outputCalls)
}

func (e *Engine) printOut(args ...interface{}) {
	if e.IO == nil {
		return
	}
	if e.tagsEnabled() {
		e.noteOutput()
		e.IO.Print(args...)
		return
	}
	raw := fmt.Sprint(args...)
	if out, emit := e.filterOut(raw); emit {
		e.noteOutput()
		e.IO.Print(out)
	}
}

func (e *Engine) printfOut(format string, args ...interface{}) {
	if e.IO == nil {
		return
	}
	raw := fmt.Sprintf(format, args...)
	if e.tagsEnabled() {
		e.noteOutput()
		e.IO.Print(raw)
		return
	}
	if out, emit := e.filterOut(raw); emit {
		e.noteOutput()
		e.IO.Print(out)
	}
}

func (e *Engine) printlnOut(args ...interface{}) {
	if e.IO == nil {
		return
	}
	if e.tagsEnabled() {
		e.noteOutput()
		e.IO.Println(args...)
		return
	}
	if len(args) == 0 {
		e.noteOutput()
		e.IO.Println()
		return
	}
	raw := fmt.Sprint(args...)
	if out, emit := e.filterOut(raw); emit {
		e.noteOutput()
		e.IO.Println(out)
	} else if raw == "" {
		e.noteOutput()
		e.IO.Println()
	}
}

// rawLineOut prints one preformatted (|) line verbatim.
func (e *Engine) rawLineOut(line string) {
	if e.IO != nil {
		e.noteOutput()
		e.IO.Println(line)
	}
}

// flushPreBlock is retained as a no-op hook for callers that used to flush
// preformatted protocol blocks.
func (e *Engine) flushPreBlock() {}
