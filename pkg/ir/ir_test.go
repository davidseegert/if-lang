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

func TestParseWordParamsAndRegistry(t *testing.T) {
	cases := []struct {
		tok    string
		wantOK bool
		want   WordParam
	}{
		{"&amount", true, WordParam{VarName: "amount", Type: WordParamAny, Raw: "&amount"}},
		{"<number&a>", true, WordParam{VarName: "a", Type: WordParamNumber, Raw: "<number&a>"}},
		{"<integer&n>", true, WordParam{VarName: "n", Type: WordParamInteger, Raw: "<integer&n>"}},
		{"<int&n2>", true, WordParam{VarName: "n2", Type: WordParamInteger, Raw: "<int&n2>"}},
		{"<float&f>", true, WordParam{VarName: "f", Type: WordParamFloat, Raw: "<float&f>"}},
		{"<string&s>", true, WordParam{VarName: "s", Type: WordParamString, Raw: "<string&s>"}},
		{"<text&t>", true, WordParam{VarName: "t", Type: WordParamString, Raw: "<text&t>"}},
		{"<boolean&b>", true, WordParam{VarName: "b", Type: WordParamBoolean, Raw: "<boolean&b>"}},
		{"<bool&b2>", true, WordParam{VarName: "b2", Type: WordParamBoolean, Raw: "<bool&b2>"}},
		{"<room&r>", true, WordParam{VarName: "r", Type: WordParamRoom, Raw: "<room&r>"}},
		{"<object&o>", true, WordParam{VarName: "o", Type: WordParamObject, Raw: "<object&o>"}},
		{"<word&w>", true, WordParam{VarName: "w", Type: WordParamWord, Raw: "<word&w>"}},
		{"$amount", false, WordParam{}},
		{"<number$a>", false, WordParam{}},
		{"<unknown&a>", false, WordParam{}},
		{"<number&a:1..5>", false, WordParam{}},
		{"&", false, WordParam{}},
	}
	for _, tc := range cases {
		got, ok := ParseWordParam(tc.tok)
		if ok != tc.wantOK {
			t.Errorf("ParseWordParam(%q) ok=%v, want %v", tc.tok, ok, tc.wantOK)
			continue
		}
		if ok && (got.VarName != tc.want.VarName || got.Type != tc.want.Type || got.Raw != tc.want.Raw) {
			t.Errorf("ParseWordParam(%q) = %+v, want %+v", tc.tok, got, tc.want)
		}
	}

	name, params, variadic, inv, dups := ParseWordHeader([]string{"^", "myword", "<number&a>", "&b", "$bad", "&a", "'comment", "&ignored"})
	if name != "myword" || variadic || len(params) != 2 || len(inv) != 1 || inv[0] != "$bad" || len(dups) != 1 || dups[0] != "a" {
		t.Fatalf("unexpected ParseWordHeader result: name=%q variadic=%v params=%+v inv=%v dups=%v", name, variadic, params, inv, dups)
	}
	name2, params2, variadic2, inv2, dups2 := ParseWordHeader([]string{"^heal", "&amt"})
	if name2 != "heal" || variadic2 || len(params2) != 1 || params2[0].VarName != "amt" || len(inv2) != 0 || len(dups2) != 0 {
		t.Fatalf("unexpected compact ParseWordHeader result: name=%q variadic=%v params=%+v inv=%v dups=%v", name2, variadic2, params2, inv2, dups2)
	}
	vName, vParams, vVar, vInv, vDups := ParseWordHeader([]string{"^", "vsum", "<integer&n>", "...", "'tail"})
	if vName != "vsum" || !vVar || len(vParams) != 1 || vParams[0].VarName != "n" || len(vInv) != 0 || len(vDups) != 0 {
		t.Fatalf("unexpected variadic ParseWordHeader result: name=%q variadic=%v params=%+v inv=%v dups=%v", vName, vVar, vParams, vInv, vDups)
	}
	_, bParams, bVar, bInv, _ := ParseWordHeader([]string{"^", "badvar", "...", "&after", "..."})
	if !bVar || len(bParams) != 0 || len(bInv) != 2 || bInv[0] != "&after" || bInv[1] != "..." {
		t.Fatalf("expected tokens after '...' flagged as invalid, got variadic=%v params=%+v inv=%v", bVar, bParams, bInv)
	}

	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "rooms"), 0755)
	_ = os.MkdirAll(filepath.Join(dir, "words"), 0755)
	_ = os.WriteFile(filepath.Join(dir, "config.if"), []byte("$ _start_room \"#_main\"\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "words", "calc.if"), []byte("^ add_num <float&x> &y\n    : + &x &y\n^ sum_all ...\n    : stack_size\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "rooms", "_main.if"), []byte("Start\n^ room_fn &r\n    : print &r\n@ box\n    Box\n    ^ box_fn <integer&v>\n        : print &v\n"), 0644)

	proj, err := LoadProject(dir)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	reg := BuildWordRegistry(proj)
	found := map[string]int{}
	variadics := map[string]bool{}
	for _, b := range reg.Bodies {
		found[b.Name] = len(b.Params)
		variadics[b.Name] = b.Variadic
	}
	if found["add_num"] != 2 || found["room_fn"] != 1 || found["box_fn"] != 1 || found["sum_all"] != 0 || !variadics["sum_all"] || variadics["add_num"] {
		t.Fatalf("expected params & variadic propagated to WordBodyEntry, got params=%+v variadic=%+v", found, variadics)
	}
	zWarns := ValidateForTarget(proj, CapsZCode)
	hasFloatParamWarn := false
	for _, w := range zWarns {
		if w.Code == "unsupported-float-param" {
			hasFloatParamWarn = true
		}
	}
	if !hasFloatParamWarn {
		t.Errorf("expected unsupported-float-param warning for Z-code, got %+v", zWarns)
	}
}
