package lint

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndexAndValidateWorkspace(t *testing.T) {
	tmpDir := t.TempDir()

	// Create rooms, objects, words, variables
	roomsDir := filepath.Join(tmpDir, "rooms")
	objectsDir := filepath.Join(tmpDir, "objects")
	wordsDir := filepath.Join(tmpDir, "words")
	for _, d := range []string{roomsDir, objectsDir, wordsDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}

	_ = os.WriteFile(filepath.Join(tmpDir, "variables.if"), []byte("$ health 100\n$ start #hall\n"), 0644)
	_ = os.WriteFile(filepath.Join(objectsDir, "Furniture.if"), []byte("@ Furniture\n    Solid wood.\n"), 0644)
	_ = os.WriteFile(filepath.Join(objectsDir, "Key.if"), []byte("@ Key\n    A brass key.\n"), 0644)
	_ = os.WriteFile(filepath.Join(wordsDir, "heal.if"), []byte("^ heal\n    : set $health 100\n"), 0644)

	hallContent := strings.Join([]string{
		"You are in the main hall.",
		"@ Chair < Furniture",
		"    A wooden chair.",
		"! north",
		"    : goto #kitchen",
		"! heal_me",
		"    : heal",
		"    ? > $health 50",
		"        Feeling great!",
		"    ~",
		"        Still weak.",
		"! buy <number$amount> <word$item>",
		"    : set &cost * $amount 5",
		"! give_msg <object$target> <text$msg>",
		"    : print str_concat $target $msg",
		"^ _enter",
		"    : print and true or false true",
		"^ _exit",
		"    : object_move @Chair #_hidden",
		"! test_features",
		"    &flag 1",
		"    : print pick 2 \"a\" \"b\"",
		"    ? and_all true true",
		"    ? or_all false true",
		"    ? and = 0 0 or_n 2 false true",
		"    ? and_n 3 true true true",
		"    > Pick:",
		"      0 Hidden ? = &flag 0",
		"        Nope",
		"      0 Visible ? player_has @Key",
		"        Yep",
		"    : return",
	}, "\n")
	_ = os.WriteFile(filepath.Join(roomsDir, "hall.if"), []byte(hallContent), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "kitchen.if"), []byte("The kitchen.\n! south\n    : goto #hall\n"), 0644)

	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics on valid workspace, got %+v", diags)
	}

	if len(idx.Rooms) != 2 {
		t.Errorf("expected 2 rooms, got %d", len(idx.Rooms))
	}
	if _, ok := idx.Words["heal"]; !ok {
		t.Errorf("expected custom word 'heal' to be indexed")
	}
}

func TestValidateDiagnostics(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("Main room.\n"), 0644)

	idx := NewIndex(tmpDir)
	_ = idx.Rebuild()

	badRoomFile := filepath.Join(roomsDir, "broken.if")
	badContent := strings.Join([]string{
		"@ Table < MissingParent",
		"! jump",
		"    : goto #nonexistent_room",
		"    : + 1",
		"    : unknown_forth_word 42",
		"    : set $_room #_main",
		"    : print $never_defined_var",
		"~",
		"    Orphan else",
		"! badcmd <invalidplaceholder>",
	}, "\n")

	diags := idx.ValidateDocument(badRoomFile, badContent)
	codes := make(map[string]bool)
	for _, d := range diags {
		codes[d.Code] = true
	}

	expectedCodes := []string{
		"unknown-parent-object",
		"missing-room",
		"stack-underflow",
		"unknown-word",
		"readonly-system-var",
		"undefined-variable",
		"dangling-else",
		"invalid-placeholder",
	}

	for _, exp := range expectedCodes {
		if !codes[exp] {
			t.Errorf("expected diagnostic code %q, got diagnostics: %+v", exp, diags)
		}
	}

	underflowDiags := idx.ValidateDocument(badRoomFile, strings.Join([]string{
		"! badagg",
		"    : print and_all",
		"    : print and_n 3 true true",
		"    : print or_n 2 true",
	}, "\n"))
	underflowCount := 0
	for _, d := range underflowDiags {
		if d.Code == "stack-underflow" {
			underflowCount++
		}
	}
	if underflowCount != 3 {
		t.Errorf("expected 3 stack-underflow diagnostics for and_all/and_n/or_n, got %d (%+v)", underflowCount, underflowDiags)
	}
}

func TestRunCLI(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("Welcome!\n"), 0644)

	var buf bytes.Buffer
	errCount := RunCLI([]string{"--game", tmpDir}, &buf)
	if errCount != 0 {
		t.Errorf("expected 0 errors, got %d (%s)", errCount, buf.String())
	}
	if !strings.Contains(buf.String(), "no issues found") {
		t.Errorf("unexpected CLI output: %s", buf.String())
	}

	// Verify RunCLI renders source line + ~~~~ underline for diagnostics.
	_ = os.WriteFile(filepath.Join(roomsDir, "bad.if"), []byte("! go\n    : goto #missing_room\n"), 0644)
	buf.Reset()
	errCount = RunCLI([]string{"--game", tmpDir}, &buf)
	if errCount == 0 {
		t.Fatalf("expected errors for missing room, got 0")
	}
	if !strings.Contains(buf.String(), ": goto #missing_room") || !strings.Contains(buf.String(), "~~~~") {
		t.Errorf("expected source snippet with ~~~~ underline in CLI output, got:\n%s", buf.String())
	}
}

func TestSysInputValidation(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(strings.Join([]string{
		"! north",
		"    You can't go $_input .. .",
		"    ? = $_input \"north\"",
		"        Same",
	}, "\n")), 0644)

	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid $_input usage, got %+v", diags)
	}

	roDiags := idx.ValidateDocument(filepath.Join(roomsDir, "_main.if"), "! bad\n    : set $_input \"hack\"\n")
	hasRO := false
	for _, d := range roDiags {
		if d.Code == "readonly-system-var" {
			hasRO = true
		}
	}
	if !hasRO {
		t.Errorf("expected readonly-system-var diagnostic for : set $_input, got %+v", roDiags)
	}
}

func TestSysObjectValidation(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	objsDir := filepath.Join(tmpDir, "objects")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.MkdirAll(objsDir, 0755)
	_ = os.WriteFile(filepath.Join(objsDir, "takeable.if"), []byte(strings.Join([]string{
		"@ takeable",
		"    ! take",
		"        ? not player_has $_object",
		"            : player_take $_object",
		"            Took $_object",
	}, "\n")), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("@ cup < takeable\n    A cup.\n"), 0644)

	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid $_object usage, got %+v", diags)
	}

	roDiags := idx.ValidateDocument(filepath.Join(roomsDir, "_main.if"), "@ cup\n    ! bad\n        : set $_object @cup\n")
	hasRO := false
	for _, d := range roDiags {
		if d.Code == "readonly-system-var" {
			hasRO = true
		}
	}
	if !hasRO {
		t.Errorf("expected readonly-system-var diagnostic for : set $_object, got %+v", roDiags)
	}
}

func TestParseDocumentSymbolsStackedAliases(t *testing.T) {
	content := "Room.\n\n" +
		"@ regenschirm, black < takeable\n" +
		"@ umbrella, black\n" +
		"@ brolly, black\n" +
		"    A black umbrella.\n\n" +
		"    ! take\n" +
		"        Taken.\n"
	syms := ParseDocumentSymbols("rooms/_main.if", content, "_main")
	var objs []SymbolDef
	for _, s := range syms {
		if s.Kind == SymbolObject {
			objs = append(objs, s)
		}
	}
	if len(objs) != 1 {
		t.Fatalf("expected stacked @ lines to merge into 1 object symbol, got %d (%+v)", len(objs), objs)
	}
	o := objs[0]
	// Canonical = first header line; anchor = topmost (first) header line.
	if o.Name != "regenschirm" {
		t.Errorf("expected canonical name regenschirm, got %q", o.Name)
	}
	if o.Location.Line != 2 {
		t.Errorf("expected symbol anchored at first header line 2, got %d", o.Location.Line)
	}
	if o.Parent != "takeable" {
		t.Errorf("expected parent takeable, got %q", o.Parent)
	}
	if !strings.Contains(o.Detail, "aliases: umbrella, brolly") {
		t.Errorf("expected aliases listed in detail, got %q", o.Detail)
	}
	foundTake := false
	for _, ch := range o.Children {
		if ch.Kind == SymbolCommand && strings.Contains(ch.Name, "take") {
			foundTake = true
		}
	}
	if !foundTake {
		t.Errorf("expected ! take as child command, got %+v", o.Children)
	}
}

func TestValidateObjectRefsInCommandsAndLocationVars(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	objsDir := filepath.Join(tmpDir, "objects")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.MkdirAll(objsDir, 0755)

	_ = os.WriteFile(filepath.Join(objsDir, "lantern.if"), []byte("@ lantern\n    A lantern.\n"), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "attic.if"), []byte("Attic.\n@ statue\n    A statue.\n"), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(strings.Join([]string{
		"Main room.",
		"@ chest",
		"    A chest.",
		"@ silver key",
		"    $ _location @chest",
		"    A key.",
		"! light @lantern",
		"    Lit.",
		"! polish @@lantern",
		"    Polished.",
		"! inspect #attic@statue",
		"    Inspected.",
		"! unlock @silver_key",
		"    Unlocked.",
	}, "\n")), 0644)

	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid command object refs and $_location, got %+v", diags)
	}

	warnDiags := idx.ValidateDocument(filepath.Join(roomsDir, "_main.if"), strings.Join([]string{
		"! examine @missing_obj",
		"    Missing.",
		"@ key",
		"    $ _location @missing_chest",
	}, "\n"))
	missingCount := 0
	for _, d := range warnDiags {
		if d.Code == "missing-object" {
			missingCount++
		}
	}
	if missingCount != 2 {
		t.Fatalf("expected 2 missing-object diagnostics, got %+v", warnDiags)
	}
}

func TestOptionalCommandWordsLint(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(strings.Join([]string{
		"Main room.",
		"@ cloak",
		"    A cloak.",
		"@ hook",
		"    A hook.",
		"! hang <object$item>, up",
		"    Hanging $item.",
		"! put @cloak, up",
		"    Put.",
		"! beckon <object$item> ...",
		"    Beckoned $item.",
		"! summon <object$item> on <text>",
		"    Summoned $item.",
		"! probe <object> <word> <number> <float>",
		"    Probed.",
	}, "\n")), 0644)

	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for optional command words, got %+v", diags)
	}
	if len(idx.Variables["item"]) == 0 {
		t.Errorf("expected placeholder $item in optional command to be indexed")
	}

	warnDiags := idx.ValidateDocument(filepath.Join(roomsDir, "_main.if"), strings.Join([]string{
		"! examine @missing_obj, up",
		"    Missing.",
	}, "\n"))
	missingCount := 0
	for _, d := range warnDiags {
		if d.Code == "missing-object" {
			missingCount++
		}
	}
	if missingCount != 1 {
		t.Fatalf("expected 1 missing-object diagnostic for optional object ref, got %+v", warnDiags)
	}
}

func TestCallbacksInWordsValidation(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	wordsDir := filepath.Join(tmpDir, "words")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.MkdirAll(wordsDir, 0755)

	_ = os.WriteFile(filepath.Join(wordsDir, "_load.if"), []byte("^ _load\n    Loaded.\n"), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("Main room.\n^ _enter\n    Entered.\n! go\n    Ok.\n"), 0644)

	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid _load in words/, got %+v", diags)
	}
	if _, ok := idx.Callbacks["_load"]; !ok {
		t.Errorf("expected _load to be indexed in idx.Callbacks")
	}

	typoDiags := idx.ValidateDocument(filepath.Join(wordsDir, "_typo.if"), "^ _lod\n    Oops.\n")
	if len(typoDiags) != 1 || typoDiags[0].Code != "unknown-callback" {
		t.Fatalf("expected unknown-callback warning for _lod, got %+v", typoDiags)
	}

	callHookDiags := idx.ValidateDocument(filepath.Join(roomsDir, "_main.if"), strings.Join([]string{
		"Main room.",
		"^ _enter",
		"    Entered.",
		"! bad",
		"    : _load",
		"    : _enter",
	}, "\n"))
	if len(callHookDiags) != 2 {
		t.Fatalf("expected 2 errors when calling _load and _enter, got %+v", callHookDiags)
	}
	for _, d := range callHookDiags {
		if d.Code != "unknown-word" || !strings.Contains(d.Message, "Lifecycle hook") {
			t.Errorf("unexpected diagnostic for calling lifecycle hook: %+v", d)
		}
	}
}

func TestScriptBlockParenLinting(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("Main.\n"), 0644)
	idx := NewIndex(tmpDir)
	_ = idx.Rebuild()
	mainFile := filepath.Join(roomsDir, "_main.if")

	// Valid own-stack expressions with attached parens and quoted strings
	// containing parentheses must not produce unknown-word/stack diagnostics.
	valid := strings.Join([]string{
		"Main.",
		"! ok",
		`    : print + (+ 1 1) (+ 7 4)`,
		`    : print + (dup 5)`,
		`    : print str_concat ("a(b)") "!"`,
		`    : print (str_concat "a(b)" "!")`,
		`    ? = (+ 1 1) 2`,
		"        Good",
		`    %i (1..3)`,
		"        IT: $i",
		`    : print (+ (5 stack_clear) 7)`,
		"! quit",
		"    : quit",
	}, "\n")
	if diags := idx.ValidateDocument(mainFile, valid); len(diags) != 0 {
		t.Fatalf("expected no diagnostics for valid script blocks, got %+v", diags)
	}

	// Stack underflow inside a block is detected relative to the block's own frame.
	underflow := idx.ValidateDocument(mainFile, "Main.\n! bad\n    : print (+ + 1 2)\n")
	foundUnderflow := false
	for _, d := range underflow {
		if d.Code == "stack-underflow" {
			foundUnderflow = true
		}
	}
	if !foundUnderflow {
		t.Fatalf("expected stack-underflow inside block, got %+v", underflow)
	}

	// Unmatched parentheses produce a dedicated diagnostic and stop stack checks.
	for _, content := range []string{
		"Main.\n! bad\n    : print (+ 1 2\n",
		"Main.\n! bad\n    : print 1 + 2)\n",
	} {
		diags := idx.ValidateDocument(mainFile, content)
		if len(diags) == 0 || diags[0].Code != "unmatched-paren" {
			t.Fatalf("expected unmatched-paren diagnostic for %q, got %+v", content, diags)
		}
		for _, d := range diags {
			if d.Code == "unknown-word" || d.Code == "stack-underflow" {
				t.Fatalf("unexpected cascading diagnostic for %q: %+v", content, diags)
			}
		}
	}
}

func TestWordParamsLintAndArity(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	wordsDir := filepath.Join(tmpDir, "words")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.MkdirAll(wordsDir, 0755)

	_ = os.WriteFile(filepath.Join(wordsDir, "math.if"), []byte("^ add2 <number&a> &b\n    : + &a &b\n^ sum_all ...\n    : stack_size\n^ head_rest &a ...\n    : + &a 1\n"), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("Main.\n! ok\n    : print add2 3 4\n    : print sum_all\n    : print sum_all 1 2\n    : print head_rest 5 6\n"), 0644)

	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid word params, got %+v", diags)
	}
	cw, ok := idx.Words["add2"]
	if !ok || len(cw.Params) != 2 || cw.Variadic {
		t.Fatalf("expected add2 indexed with 2 params (non-variadic), got %+v", cw)
	}
	sv, ok := idx.Words["sum_all"]
	if !ok || len(sv.Params) != 0 || !sv.Variadic {
		t.Fatalf("expected sum_all indexed as variadic with 0 fixed params, got %+v", sv)
	}
	hr, ok := idx.Words["head_rest"]
	if !ok || len(hr.Params) != 1 || !hr.Variadic {
		t.Fatalf("expected head_rest indexed as variadic with 1 fixed param, got %+v", hr)
	}

	// Underflow on fixed & variadic-with-head custom word calls
	undDiags := idx.ValidateDocument(filepath.Join(roomsDir, "_main.if"), "Main.\n! bad\n    : print add2 3\n    : print head_rest\n")
	if len(undDiags) != 2 || undDiags[0].Code != "stack-underflow" || undDiags[1].Code != "stack-underflow" {
		t.Errorf("expected 2 stack-underflow diagnostics, got %+v", undDiags)
	}

	// Invalid, duplicate, variadic placement, and callback params
	badWordDiags := idx.ValidateDocument(filepath.Join(wordsDir, "bad.if"), strings.Join([]string{
		"^ _load &x",
		"    Bad.",
		"^ _after_input ...",
		"    Bad.",
		"^ f1 $bad <badtype&y> &x &x",
		"    : print &x",
		"^ f2 ... &after ...",
		"    : stack_size",
	}, "\n"))
	codes := map[string]int{}
	for _, d := range badWordDiags {
		codes[d.Code]++
	}
	if codes["callback-params"] != 2 || codes["invalid-word-param"] != 4 || codes["duplicate-word-param"] != 1 {
		t.Errorf("unexpected param diagnostic codes: %+v (%+v)", codes, badWordDiags)
	}
}

func TestValidateQuotedStringsAfterOpenParen(t *testing.T) {
	dir := t.TempDir()
	roomsDir := filepath.Join(dir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatal(err)
	}
	src := "Start.\n! test\n    : print (\"hello world\")\n    : print (\"a ' b\")\n    : print (\"a ) b\")\n    : print (str_concat \"hello world\" \"!\")\n"
	mainPath := filepath.Join(roomsDir, "_main.if")
	if err := os.WriteFile(mainPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	idx := NewIndex(dir)
	diags := idx.ValidateDocument(mainPath, src)
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics, got %+v", diags)
	}
}

func TestSetRequiresDeclaredPersistentVar(t *testing.T) {
	dir := t.TempDir()
	roomsDir := filepath.Join(dir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatal(err)
	}
	src := strings.Join([]string{
		"$ declared 0",
		"Start.",
		"! ok",
		"    : set $declared 1",
		"    : set &tmp 2",
		"    : print &tmp",
		"! bad",
		"    : set $undeclared 1",
	}, "\n")
	mainPath := filepath.Join(roomsDir, "_main.if")
	if err := os.WriteFile(mainPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	idx := NewIndex(dir)
	diags := idx.ValidateDocument(mainPath, src)
	if len(diags) != 1 || diags[0].Code != "undefined-variable" || diags[0].Severity != SeverityError {
		t.Fatalf("expected 1 undefined-variable error for : set $undeclared, got %+v", diags)
	}
}

func TestPlayerObjectAndColonIdentifiers(t *testing.T) {
	dir := t.TempDir()
	roomsDir := filepath.Join(dir, "rooms")
	objectsDir := filepath.Join(dir, "objects")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.MkdirAll(objectsDir, 0755)

	_ = os.WriteFile(filepath.Join(objectsDir, "_player.if"), []byte("@ _player\n    $ _location #hall\n"), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "hall.if"), []byte(strings.Join([]string{
		"Hall.",
		"@ bob",
		"    Bob.",
		"! swap",
		"    : player_set @bob",
		"    : object_move @bob @_player",
		"    Who: $_player $_player_name $_mud_user",
		"    %p mud_players_here",
		"        $p",
	}, "\n")), 0644)

	idx := NewIndex(dir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid 0.2 player usage, got %+v", diags)
	}
	if idx.StartRoom != "hall" {
		t.Fatalf("expected StartRoom 'hall' from objects/_player.if, got %q", idx.StartRoom)
	}

	// Colon in author-declared identifiers must produce reserved-colon-identifier errors.
	badSrc := strings.Join([]string{
		"$ player:hp 10",
		"& tmp:val 1",
		"@ item:rare",
		"    Rare.",
		"^ do:thing",
		"    Hi.",
	}, "\n")
	badDiags := idx.ValidateDocument(filepath.Join(roomsDir, "hall.if"), badSrc)
	colonErrs := 0
	for _, d := range badDiags {
		if d.Code == "reserved-colon-identifier" {
			colonErrs++
		}
	}
	if colonErrs != 4 {
		t.Fatalf("expected 4 reserved-colon-identifier errors, got %d (%+v)", colonErrs, badDiags)
	}
}
