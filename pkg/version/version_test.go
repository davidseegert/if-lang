package version

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"v0.1.0", "0.1.0"},
		{"0.1.0", "0.1.0"},
		{"v0.2.3-4-gabcdef-dirty", "0.2.3-4-gabcdef-dirty"},
		{"dev", "dev"},
	}
	for _, tc := range tests {
		if got := normalize(tc.in); got != tc.want {
			t.Errorf("normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMajorMinorOf(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"0.1.0", "0.1"},
		{"v0.1.4", "0.1"},
		{"v1.2.3-5-g123456-dirty", "1.2"},
		{"dev", "dev"},
	}
	for _, tc := range tests {
		if got := majorMinorOf(tc.in); got != tc.want {
			t.Errorf("majorMinorOf(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHasFlag(t *testing.T) {
	if !HasFlag([]string{"--version"}) {
		t.Error("expected --version to match")
	}
	if !HasFlag([]string{"-version"}) {
		t.Error("expected -version to match")
	}
	if !HasFlag([]string{"-V"}) {
		t.Error("expected -V to match")
	}
	if HasFlag([]string{"--", "--version"}) {
		t.Error("expected -- to stop flag scanning")
	}
	if HasFlag([]string{"--game", "data"}) {
		t.Error("unexpected match")
	}
}

func TestIsBareVersionFlag(t *testing.T) {
	if !IsBareVersionFlag([]string{"--version"}) {
		t.Error("expected bare --version to match")
	}
	if IsBareVersionFlag([]string{"--version", "8"}) {
		t.Error("expected --version 8 not to match bare version flag")
	}
}
