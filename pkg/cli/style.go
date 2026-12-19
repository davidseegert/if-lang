package cli

import (
	"os"
	"strings"

	"github.com/davidseegert/if-lang/pkg/engine"
	"github.com/davidseegert/if-lang/pkg/tagreg"
)

// styleRenderer converts <#...#> presentation tags into ANSI SGR codes (when
// enabled) and drops all non-style protocol tags. It keeps per-channel stacks
// so closing tags restore the previous value of that channel.
type styleRenderer struct {
	ansi bool

	fg     int
	bg     int
	bold   bool
	italic bool
	rev    bool
	fixed  bool

	fgStack     []int
	bgStack     []int
	boldStack   []bool
	italicStack []bool
	revStack    []bool
	fixedStack  []bool
}

func newStyleRenderer() *styleRenderer {
	r := &styleRenderer{ansi: ansiSupported()}
	return r
}

func ansiSupported() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("IF_COLOR") == "1" {
		return true
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

var ansiFg = map[string]int{
	"default":    39,
	"black":      30,
	"red":        31,
	"green":      32,
	"yellow":     33,
	"blue":       34,
	"magenta":    35,
	"cyan":       36,
	"white":      97,
	"lightgray":  37,
	"mediumgray": 90,
	"darkgray":   90,
}

var ansiBg = map[string]int{
	"default":    49,
	"black":      40,
	"red":        41,
	"green":      42,
	"yellow":     43,
	"blue":       44,
	"magenta":    45,
	"cyan":       46,
	"white":      107,
	"lightgray":  47,
	"mediumgray": 100,
	"darkgray":   100,
}

func (r *styleRenderer) sgr() string {
	if !r.ansi {
		return ""
	}
	parts := []string{"0"}
	if r.bold {
		parts = append(parts, "1")
	}
	if r.italic {
		parts = append(parts, "3")
	}
	if r.rev {
		parts = append(parts, "7")
	}
	fg := "default"
	for _, c := range tagreg.Palette {
		if tagreg.PaletteIndex(c) == r.fg {
			fg = c
			break
		}
	}
	bg := "default"
	for _, c := range tagreg.Palette {
		if tagreg.PaletteIndex(c) == r.bg {
			bg = c
			break
		}
	}
	parts = append(parts, itoa(ansiFg[fg]), itoa(ansiBg[bg]))
	return "\x1b[" + strings.Join(parts, ";") + "m"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func (r *styleRenderer) applyTag(st tagreg.StyleTag) {
	if !r.ansi {
		return
	}
	switch st.Kind {
	case tagreg.StyleFg:
		if st.Close {
			if len(r.fgStack) > 0 {
				r.fg = r.fgStack[len(r.fgStack)-1]
				r.fgStack = r.fgStack[:len(r.fgStack)-1]
			}
		} else {
			r.fgStack = append(r.fgStack, r.fg)
			r.fg = tagreg.PaletteIndex(st.Color)
		}
	case tagreg.StyleBg:
		if st.Close {
			if len(r.bgStack) > 0 {
				r.bg = r.bgStack[len(r.bgStack)-1]
				r.bgStack = r.bgStack[:len(r.bgStack)-1]
			}
		} else {
			r.bgStack = append(r.bgStack, r.bg)
			r.bg = tagreg.PaletteIndex(st.Color)
		}
	case tagreg.StyleBold:
		r.toggleBool(st.Close, &r.bold, &r.boldStack)
	case tagreg.StyleItalic:
		r.toggleBool(st.Close, &r.italic, &r.italicStack)
	case tagreg.StyleReverse:
		r.toggleBool(st.Close, &r.rev, &r.revStack)
	case tagreg.StyleFixed:
		r.toggleBool(st.Close, &r.fixed, &r.fixedStack)
	case tagreg.StyleReset:
		r.fg, r.bg = 0, 0
		r.bold, r.italic, r.rev, r.fixed = false, false, false, false
		r.fgStack = nil
		r.bgStack = nil
		r.boldStack = nil
		r.italicStack = nil
		r.revStack = nil
		r.fixedStack = nil
	}
}

func (r *styleRenderer) toggleBool(close bool, cur *bool, stack *[]bool) {
	if close {
		if len(*stack) > 0 {
			*cur = (*stack)[len(*stack)-1]
			*stack = (*stack)[:len(*stack)-1]
		}
		return
	}
	*stack = append(*stack, *cur)
	*cur = true
}

// render returns the output text and whether anything should be written.
// A non-empty protocol-only chunk returns ("", false) so style-only lines do
// not introduce blank lines.
// render returns the rendered chunk and whether it contains visible text.
// Style-only chunks can still return ANSI sequences in out, but visible=false
// tells Println not to add a line break for them.
func (r *styleRenderer) render(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, engine.ProtocolStart) {
		return raw, true
	}
	var b strings.Builder
	visible := false
	for len(raw) > 0 {
		start := strings.Index(raw, engine.ProtocolStart)
		if start == -1 {
			if raw != "" {
				b.WriteString(raw)
				visible = true
			}
			break
		}
		if start > 0 {
			b.WriteString(raw[:start])
			visible = true
		}
		rest := raw[start:]
		end := strings.Index(rest, engine.ProtocolEnd)
		if end == -1 {
			b.WriteString(rest)
			visible = true
			break
		}
		tag := rest[:end+len(engine.ProtocolEnd)]
		raw = rest[end+len(engine.ProtocolEnd):]
		if st, ok := tagreg.ParseStyleTag(tag); ok {
			r.applyTag(st)
			if r.ansi {
				b.WriteString(r.sgr())
			}
		}
	}
	return b.String(), visible
}
