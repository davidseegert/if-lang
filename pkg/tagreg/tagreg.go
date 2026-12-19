// Package tagreg defines the registry of recognized <#...#> output commands.
//
// Presentation/style commands are understood by every backend (some render them,
// some drop them). Host/media annotations stay optional client commands that
// individual targets may choose to render or ignore.
package tagreg

import "strings"

// StyleKind identifies a single style command category.
type StyleKind uint8

const (
	StyleFg StyleKind = iota + 1
	StyleBg
	StyleBold
	StyleItalic
	StyleReverse
	StyleFixed
	StyleReset
)

// StyleTag is a parsed presentation command.
//
// For StyleFg/StyleBg, Color is one of Palette (including "default").
// Close is true for closing tags such as <#/red#> or <#/bold#>. StyleReset is
// always an immediate, unpaired command.
type StyleTag struct {
	Kind  StyleKind
	Color string
	Close bool
}

// Palette is the canonical portable colour palette. Index 0 is the host
// default colour; indices 1..11 line up with Z-machine colour numbers 2..12.
var Palette = []string{
	"default",
	"black",
	"red",
	"green",
	"yellow",
	"blue",
	"magenta",
	"cyan",
	"white",
	"lightgray",
	"mediumgray",
	"darkgray",
}

var fgNames = map[string]string{
	"color_default": "default",
	"black":         "black",
	"red":           "red",
	"green":         "green",
	"yellow":        "yellow",
	"blue":          "blue",
	"magenta":       "magenta",
	"cyan":          "cyan",
	"white":         "white",
	"lightgray":     "lightgray",
	"mediumgray":    "mediumgray",
	"darkgray":      "darkgray",
}

var attrNames = map[string]StyleKind{
	"bold":    StyleBold,
	"italic":  StyleItalic,
	"reverse": StyleReverse,
	"fixed":   StyleFixed,
}

var bgNames = map[string]string{}

func init() {
	for name := range fgNames {
		if name == "color_default" {
			bgNames["bg_default"] = "default"
			continue
		}
		bgNames["bg_"+name] = name
	}
}

// BoolValue parses common boolean config/flag spellings, returning def when
// the value is empty or unrecognized.
func BoolValue(val string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	return def
}

// ParseBoolStrict parses an explicit boolean flag value (true/false/1/0/...).
func ParseBoolStrict(val string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true", "1", "yes", "on":
		return true, true
	case "false", "0", "no", "off":
		return false, true
	}
	return false, false
}

// PaletteIndex returns the palette index (0 = default) for a canonical color
// name, or -1 if the colour is unknown.
func PaletteIndex(color string) int {
	color = strings.ToLower(strings.TrimSpace(color))
	for i, c := range Palette {
		if c == color {
			return i
		}
	}
	return -1
}

// ParseStyleTag parses a complete raw protocol token such as "<#red#>" or
// "<# /red #>". It returns false for non-style tags (media annotations, custom
// tags, malformed tags).
func ParseStyleTag(raw string) (StyleTag, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "<#") || !strings.HasSuffix(raw, "#>") {
		return StyleTag{}, false
	}
	return ParseStyleContent(raw[2 : len(raw)-2])
}

// ParseStyleContent parses the inside of a <#...#> tag.
func ParseStyleContent(content string) (StyleTag, bool) {
	name := strings.ToLower(strings.TrimSpace(content))
	if name == "" {
		return StyleTag{}, false
	}
	closeTag := false
	if strings.HasPrefix(name, "/") {
		closeTag = true
		name = strings.ToLower(strings.TrimSpace(name[1:]))
	}
	if name == "" {
		return StyleTag{}, false
	}

	if name == "style_reset" {
		if closeTag {
			return StyleTag{}, false
		}
		return StyleTag{Kind: StyleReset}, true
	}
	if color, ok := fgNames[name]; ok {
		return StyleTag{Kind: StyleFg, Color: color, Close: closeTag}, true
	}
	if color, ok := bgNames[name]; ok {
		return StyleTag{Kind: StyleBg, Color: color, Close: closeTag}, true
	}
	if kind, ok := attrNames[name]; ok {
		return StyleTag{Kind: kind, Close: closeTag}, true
	}
	return StyleTag{}, false
}

// StyleTagText returns the canonical single-word command name for a style tag
// (without <#, #>, or a leading slash).
func StyleTagText(st StyleTag) string {
	var name string
	switch st.Kind {
	case StyleFg:
		if st.Color == "default" {
			name = "color_default"
		} else {
			name = st.Color
		}
	case StyleBg:
		name = "bg_" + st.Color
	case StyleBold:
		name = "bold"
	case StyleItalic:
		name = "italic"
	case StyleReverse:
		name = "reverse"
	case StyleFixed:
		name = "fixed"
	case StyleReset:
		return "style_reset"
	}
	if st.Close {
		return "/" + name
	}
	return name
}
