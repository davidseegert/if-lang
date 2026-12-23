package ir

import "testing"

func TestParseChoiceKey(t *testing.T) {
	cases := []struct {
		raw      string
		wantAuto bool
		wantVal  string
	}{
		{"0", true, ""},
		{"0.open_door", true, "open_door"},
		{"0.go-away", true, "go-away"},
		{"0._v2", true, "_v2"},
		{"0.AskGuard", true, "AskGuard"},
		{"0.5", false, ""},
		{"0.123", false, ""},
		{"0.", false, ""},
		{"0.1abc", false, ""},
		{"0.a.b", false, ""},
		{"0.bad!key", false, ""},
		{"1", false, ""},
		{"a", false, ""},
		{"open_door", false, ""},
	}
	for _, tc := range cases {
		gotAuto, gotVal := ParseChoiceKey(tc.raw)
		if gotAuto != tc.wantAuto || gotVal != tc.wantVal {
			t.Errorf("ParseChoiceKey(%q) = (%v, %q), want (%v, %q)",
				tc.raw, gotAuto, gotVal, tc.wantAuto, tc.wantVal)
		}
	}
}
