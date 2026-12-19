package tagreg

import "testing"

func TestParseStyleTags(t *testing.T) {
	cases := []struct {
		raw  string
		ok   bool
		want StyleTag
	}{
		{"<#red#>", true, StyleTag{Kind: StyleFg, Color: "red"}},
		{"<# /red #>", true, StyleTag{Kind: StyleFg, Color: "red", Close: true}},
		{"<#lightgray#>", true, StyleTag{Kind: StyleFg, Color: "lightgray"}},
		{"<#color_default#>", true, StyleTag{Kind: StyleFg, Color: "default"}},
		{"<#bg_blue#>", true, StyleTag{Kind: StyleBg, Color: "blue"}},
		{"<#bg_default#>", true, StyleTag{Kind: StyleBg, Color: "default"}},
		{"<#/bg_mediumgray#>", true, StyleTag{Kind: StyleBg, Color: "mediumgray", Close: true}},
		{"<#bold#>", true, StyleTag{Kind: StyleBold}},
		{"<#italic#>", true, StyleTag{Kind: StyleItalic}},
		{"<#reverse#>", true, StyleTag{Kind: StyleReverse}},
		{"<#fixed#>", true, StyleTag{Kind: StyleFixed}},
		{"<#/bold#>", true, StyleTag{Kind: StyleBold, Close: true}},
		{"<#style_reset#>", true, StyleTag{Kind: StyleReset}},
		{"<#image foo.png#>", false, StyleTag{}},
		{"<#/style_reset#>", false, StyleTag{}},
		{"<#underline#>", false, StyleTag{}},
		{"<#red extra#>", false, StyleTag{}},
	}
	for _, tc := range cases {
		got, ok := ParseStyleTag(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseStyleTag(%q) = %+v, %v; want %+v, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPaletteIndex(t *testing.T) {
	if PaletteIndex("default") != 0 || PaletteIndex("black") != 1 || PaletteIndex("red") != 2 || PaletteIndex("darkgray") != 11 {
		t.Fatalf("unexpected palette indexing")
	}
	if PaletteIndex("purple") != -1 {
		t.Fatalf("unknown colour should return -1")
	}
}
