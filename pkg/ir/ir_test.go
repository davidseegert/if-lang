package ir

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "update .golden IR snapshots")

func TestIRGolden(t *testing.T) {
	caseDir := filepath.Join("testdata", "golden", "syntax_showcase")
	goldenPath := filepath.Join("testdata", "golden", "syntax_showcase.golden")

	proj, err := LoadProject(caseDir)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	got := DumpProject(proj)

	if *updateGolden {
		if err := os.WriteFile(goldenPath, []byte(got), 0644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}

	wantBytes, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden %s (run `go test ./pkg/ir -update` to create): %v", goldenPath, err)
	}
	want := strings.ReplaceAll(string(wantBytes), "\r\n", "\n")
	if got != want {
		t.Fatalf("IR golden mismatch:\n=== want ===\n%s\n=== got ===\n%s", want, got)
	}
}

func TestValidateForTargetAndUnderlines(t *testing.T) {
	dir := t.TempDir()
	roomsDir := filepath.Join(dir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "config.if"), []byte("$ _start_room \"#_main\"\n"), 0644)
	roomSrc := strings.Join([]string{
		"Start",
		"! test",
		"  : set &pi 3.14",
		"  : mud_say \"hello\"",
		"  > <float&f> Rate:",
		"  > <password&pw> Pass:",
	}, "\n") + "\n"
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(roomSrc), 0644)

	proj, err := LoadProject(dir)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}

	// Z-code flags all 4 (float literal, mud_say, float input, password input)
	zWarns := ValidateForTarget(proj, CapsZCode)
	zFormatted := FormatWarnings(proj, zWarns)
	for _, want := range []string{
		"rooms/_main.if:3:13 (unsupported-float)",
		"~~~~",
		"rooms/_main.if:4:5 (unsupported-word)",
		"~~~~~~~",
		"rooms/_main.if:5:5 (unsupported-float-input)",
		"rooms/_main.if:6:5 (unsupported-password-input)",
	} {
		if !strings.Contains(zFormatted, want) {
			t.Errorf("Z-code formatted warnings missing %q:\n%s", want, zFormatted)
		}
	}

	// JS supports floats and password input, so only mud_say should warn.
	jsWarns := ValidateForTarget(proj, CapsJSGen)
	if len(jsWarns) != 1 || jsWarns[0].Key != "mud_word_mud_say" {
		t.Errorf("expected only mud_word_mud_say for JS, got %+v", jsWarns)
	}

	// Glulx supports floats, not mud_say or password input.
	gWarns := ValidateForTarget(proj, CapsGlulx)
	if len(gWarns) != 2 {
		t.Errorf("expected 2 warnings (mud_say + password) for Glulx, got %+v", gWarns)
	}
}
