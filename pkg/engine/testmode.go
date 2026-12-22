//go:build !js

package engine

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ---------------------------------------------------------------------------
// .iftest runner
//
// Test files live in a "test" folder next to the game's data folder
// (project layout: data/, save/, test/) and use the .iftest extension.
// Example:
//
//	TEST ada_bread_job
//	    : set $$gold 0
//	    : player_take @bread
//	    : goto #widow_light
//	    INPUT give bread to ada
//	    OUTPUT Tomas job done
//	    EXPECT = 1 $$job_stage
//
// Inside a TEST block:
//   : / ; / $ / & lines   arrange (executed directly, output discarded)
//   % lines               arrange loops (block fed to the interpreter)
//   INPUT <text>                  one player turn; if the turn blocks
//	                             on a choice menu, the next INPUT line
//	                             answers it (number, label, or text),
//	                             exactly like stdin lines in the CLI
//   OUTPUT <text>                 output since last INPUT must contain text
//	                             (before the first INPUT it checks the
//	                             init/intro output)
//	                             (in order; bare OUTPUT collects an indented block)
//   EXPECT <condition>    stack condition like a '?' line, must be true
//   ? / ~ lines           conditional gating of any of the above
//
// Unlike .if, plain text is NOT allowed at test level (only the
// special lines above; text appears only as OUTPUT payload or
// inside % arrange blocks). Use ' comments for annotation.
// ---------------------------------------------------------------------------

type memStorage struct {
	files map[string][]byte
}

func newMemStorage() *memStorage { return &memStorage{files: make(map[string][]byte)} }

func (m *memStorage) Read(path string) ([]byte, error) {
	d, ok := m.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), d...), nil
}

func (m *memStorage) Write(path string, data []byte) error {
	if m.files == nil {
		m.files = make(map[string][]byte)
	}
	m.files[path] = append([]byte(nil), data...)
	return nil
}

func (m *memStorage) Delete(path string) error {
	delete(m.files, path)
	return nil
}

func (m *memStorage) Exists(path string) bool {
	_, ok := m.files[path]
	return ok
}

func (m *memStorage) Rename(oldPath, newPath string) error {
	m.files[newPath] = m.files[oldPath]
	delete(m.files, oldPath)
	return nil
}

// --- parsing ---------------------------------------------------------------

type testLine struct {
	num     int
	raw     string
	indent  int
	trimmed string
}

type testCase struct {
	name  string
	file  string
	line  int
	lines []testLine
}

type testFileResult struct {
	file string
	line int
	msg  string
}

func firstWordUpper(trimmed string) string {
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToUpper(fields[0])
}

func payloadAfterFirstWord(trimmed string) string {
	fields := strings.Fields(trimmed)
	if len(fields) <= 1 {
		return ""
	}
	idx := strings.Index(trimmed, fields[0])
	rest := trimmed[idx+len(fields[0]):]
	return strings.TrimSpace(rest)
}

func parseTestFile(path string) ([]*testCase, []testFileResult) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []testFileResult{{file: path, msg: fmt.Sprintf("cannot read file: %v", err)}}
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	rawLines := strings.Split(content, "\n")

	var tests []*testCase
	var errs []testFileResult
	var cur *testCase
	for idx, raw := range rawLines {
		num := idx + 1
		trimmed := strings.TrimSpace(raw)
		indent := leadingWhitespaceCount(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}
		if indent == 0 && firstWordUpper(trimmed) == "TEST" {
			name := payloadAfterFirstWord(trimmed)
			if name == "" {
				name = fmt.Sprintf("line %d", num)
			}
			cur = &testCase{name: name, file: path, line: num}
			tests = append(tests, cur)
			continue
		}
		if cur == nil {
			errs = append(errs, testFileResult{file: path, line: num, msg: "content outside of a TEST block"})
			continue
		}
		cur.lines = append(cur.lines, testLine{num: num, raw: raw, indent: indent, trimmed: trimmed})
	}
	return tests, errs
}

// --- running ---------------------------------------------------------------

type condFrame struct {
	indent       int
	parentActive bool
	taken        bool
	active       bool
}

type testFailure struct {
	msg string
}

type testRunner struct {
	e          *Engine
	mock       *TestMockIO
	delta      string
	searchFrom int
}

func (r *testRunner) fail(format string, args ...interface{}) *testFailure {
	return &testFailure{msg: fmt.Sprintf(format, args...)}
}

func (r *testRunner) currentActive(frames []condFrame) bool {
	if len(frames) == 0 {
		return true
	}
	return frames[len(frames)-1].active
}

func (r *testRunner) evalCondition(tokens []Token) bool {
	r.e.clearStack()
	if len(tokens) > 0 && !r.e.interpretScriptLine(tokens) {
		return false
	}
	return r.e.stackPopBoolean()
}

func conditionTokens(trimmed string) []Token {
	toks := splitScriptString(trimmed)
	if len(toks) == 0 {
		return nil
	}
	if toks[0].Value == "?" || toks[0].Value == "~" {
		return toks[1:]
	}
	// Attached form like "?=..." / "~=...": strip the marker char and re-split.
	rest := strings.TrimSpace(trimmed[1:])
	if rest == "" {
		return nil
	}
	return splitScriptString(rest)
}

func stripLeadingRunes(s string, n int) string {
	count := 0
	for i, ch := range s {
		if count >= n {
			return s[i:]
		}
		if ch == ' ' || ch == '\t' {
			count++
			continue
		}
		return s[i:]
	}
	return ""
}

func (r *testRunner) runInput(text string, lineNum int, tc *testCase) *testFailure {
	e := r.e
	mark := len(r.mock.Output)

	if !e.hasPendingWait() {
		roomRef, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
		if !ok || roomRef == "" {
			roomRef = e.CurrentRoomName()
		}
		if _, ok := e.loadRoomAbstraction(roomRef, true); !ok {
			return r.fail("TEST %s (line %d): cannot load room %q for INPUT %q", tc.name, lineNum, roomRef, text)
		}
	}

	e.RunTurn(text)

	r.delta = strings.Join(r.mock.Output[mark:], "")
	r.searchFrom = 0
	return nil
}

func (r *testRunner) checkOutput(text string, lineNum int, tc *testCase) *testFailure {
	if r.searchFrom > len(r.delta) {
		r.searchFrom = len(r.delta)
	}
	idx := strings.Index(r.delta[r.searchFrom:], text)
	if idx < 0 {
		snippet := r.delta
		if len(snippet) > 400 {
			snippet = snippet[:400] + "…"
		}
		return r.fail("TEST %s (line %d): OUTPUT not found: %q\n  output since last INPUT: %q", tc.name, lineNum, text, snippet)
	}
	r.searchFrom += idx + len(text)
	return nil
}

func (r *testRunner) varDiagnostics(payload string) string {
	var parts []string
	for _, f := range strings.Fields(payload) {
		if strings.HasPrefix(f, "$") {
			if val, ok := r.e.getVariable(f); ok {
				parts = append(parts, fmt.Sprintf("%s=%s", f, val))
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "\n  state: " + strings.Join(parts, " ")
}

func (r *testRunner) run(tc *testCase) *testFailure {
	frames := []condFrame{}
	lines := tc.lines

	popDeeperThan := func(indent int) {
		for len(frames) > 0 && frames[len(frames)-1].indent > indent {
			frames = frames[:len(frames)-1]
		}
	}
	// Conditional frames only cover lines indented deeper than the ?/~ line.
	// A line at the same indentation closes the conditional chain and runs
	// unconditionally (unless a new ? starts another chain).
	popAtOrDeeperThan := func(indent int) {
		for len(frames) > 0 && frames[len(frames)-1].indent >= indent {
			frames = frames[:len(frames)-1]
		}
	}

	i := 0
	for i < len(lines) {
		ln := lines[i]
		i++
		trimmed := ln.trimmed

		// --- conditional open: new chain at this indentation ---
		if strings.HasPrefix(trimmed, "?") {
			for len(frames) > 0 && frames[len(frames)-1].indent >= ln.indent {
				frames = frames[:len(frames)-1]
			}
			parent := r.currentActive(frames)
			taken := false
			if parent {
				taken = r.evalCondition(conditionTokens(trimmed))
			}
			frames = append(frames, condFrame{indent: ln.indent, parentActive: parent, taken: taken, active: parent && taken})
			continue
		}

		// --- conditional branch: continues the chain at this indentation ---
		if strings.HasPrefix(trimmed, "~") {
			popDeeperThan(ln.indent)
			if len(frames) == 0 || frames[len(frames)-1].indent != ln.indent {
				return r.fail("TEST %s (line %d): '~' without matching '?' at the same indentation", tc.name, ln.num)
			}
			f := &frames[len(frames)-1]
			rest := strings.TrimSpace(trimmed[1:])
			if rest == "" {
				f.active = f.parentActive && !f.taken
				if f.active {
					f.taken = true
				}
			} else if f.parentActive && !f.taken {
				v := r.evalCondition(conditionTokens(trimmed))
				f.active = v
				if v {
					f.taken = true
				}
			} else {
				f.active = false
			}
			continue
		}

		popAtOrDeeperThan(ln.indent)
		active := r.currentActive(frames)
		kw := firstWordUpper(trimmed)
		isInput := kw == "INPUT"
		isOutput := kw == "OUTPUT"
		isExpect := kw == "EXPECT"

		// --- OUTPUT (inline or indented block); always consume payload lines ---
		if isOutput {
			payload := payloadAfterFirstWord(trimmed)
			var expected []string
			if payload != "" {
				expected = []string{payload}
			} else {
				for i < len(lines) && lines[i].indent > ln.indent {
					if lines[i].trimmed != "" {
						expected = append(expected, lines[i].trimmed)
					}
					i++
				}
			}
			if active {
				for _, exp := range expected {
					if f := r.checkOutput(exp, ln.num, tc); f != nil {
						return f
					}
				}
			}
			continue
		}

		// --- arrange loop block (% ...): feed whole block to the interpreter ---
		if strings.HasPrefix(trimmed, "%") {
			var block []string
			block = append(block, stripLeadingRunes(ln.raw, ln.indent))
			for i < len(lines) && lines[i].indent > ln.indent {
				block = append(block, stripLeadingRunes(lines[i].raw, ln.indent))
				i++
			}
			if active {
				r.e.interpret(strings.Join(block, "\n"))
				r.e.flowSignal = flowNone
			}
			continue
		}

		if !active {
			continue
		}

		if strings.HasPrefix(trimmed, ">") || strings.HasPrefix(trimmed, "<") {
			return r.fail("TEST %s (line %d): '>'/'<' shorthand was removed; use INPUT/OUTPUT instead", tc.name, ln.num)
		}

		// --- INPUT ---
		if isInput {
			payload := payloadAfterFirstWord(trimmed)
			if f := r.runInput(payload, ln.num, tc); f != nil {
				return f
			}
			continue
		}

		// --- EXPECT ---
		if isExpect {
			payload := payloadAfterFirstWord(trimmed)
			if payload == "" {
				return r.fail("TEST %s (line %d): EXPECT without a condition", tc.name, ln.num)
			}
			if !r.evalCondition(splitScriptString(payload)) {
				return r.fail("TEST %s (line %d): EXPECT failed: %s%s", tc.name, ln.num, payload, r.varDiagnostics(payload))
			}
			continue
		}

		// --- arrange script lines ---
		if strings.HasPrefix(trimmed, ":") || strings.HasPrefix(trimmed, ";") ||
			strings.HasPrefix(trimmed, "$") || strings.HasPrefix(trimmed, "&") {
			r.e.interpretLine(ln.raw, ln.indent, -1, false)
			r.e.flowSignal = flowNone
			continue
		}

		// Unknown all-caps directive is almost certainly a typo.
		if kw == strings.Fields(trimmed)[0] && len(kw) >= 3 && isAllCapsWord(kw) {
			return r.fail("TEST %s (line %d): unknown directive %q (expected TEST, INPUT, OUTPUT, EXPECT, ?, ~, :, ;, %%)", tc.name, ln.num, strings.Fields(trimmed)[0])
		}
		// Unlike .if, plain text has no meaning at test level: only
		// special lines are allowed (game text belongs in OUTPUT
		// payloads). Fail loudly instead of silently ignoring, so
		// typos and stray prose cannot pass unnoticed.
		return r.fail("TEST %s (line %d): plain text is not allowed in a TEST block: %q (use ' for comments)", tc.name, ln.num, trimmed)
	}
	return nil
}

func isAllCapsWord(s string) bool {
	hasLetter := false
	for _, ch := range s {
		if ch < 'A' || ch > 'Z' {
			return false
		}
		hasLetter = true
	}
	return hasLetter
}

func newTestRunner(gameDirAbs string, saveDir string) (*testRunner, error) {
	mock := NewTestMockIO("")
	e, err := NewEngineWithStorage(mock, gameDirAbs, false, false, nil, newMemStorage())
	if err != nil {
		return nil, err
	}
	e.BasePath = filepath.Dir(gameDirAbs)
	e.GameDir = filepath.Base(gameDirAbs)
	e.SaveDir = saveDir
	e.loadAndSetLanguage(e.GetConfig("_language", "EN"))
	r := &testRunner{e: e, mock: mock}
	e.initNewGame()
	// Prime the output delta with everything init printed (intro /
	// start room) instead of discarding it: OUTPUT lines before
	// the first INPUT assert against this. The first INPUT resets
	// the delta as before, so existing tests are unaffected.
	r.delta = strings.Join(mock.Output, "")
	r.searchFrom = 0
	return r, nil
}

// RunTestFiles runs the given .iftest files against the game in gameDirAbs,
// writing a PASS/FAIL report to out. Returns 0 when every test passes.
func RunTestFiles(gameDirAbs string, testFiles []string, out io.Writer) int {
	passed, failed := 0, 0
	for _, file := range testFiles {
		tests, parseErrs := parseTestFile(file)
		for _, pe := range parseErrs {
			failed++
			fmt.Fprintf(out, "FAIL %s:%d: %s\n", pe.file, pe.line, pe.msg)
		}
		for _, tc := range tests {
			saveDir, _ := os.MkdirTemp("", "iftest-*")
			runner, err := newTestRunner(gameDirAbs, saveDir)
			if err != nil {
				failed++
				fmt.Fprintf(out, "FAIL %s:%d %s: cannot create engine: %v\n", tc.file, tc.line, tc.name, err)
				os.RemoveAll(saveDir)
				continue
			}
			failure := runner.run(tc)
			os.RemoveAll(saveDir)
			if failure != nil {
				failed++
				fmt.Fprintf(out, "FAIL %s:%d %s: %s\n", tc.file, tc.line, tc.name, failure.msg)
			} else {
				passed++
				fmt.Fprintf(out, "PASS %s:%d %s\n", tc.file, tc.line, tc.name)
			}
		}
	}
	fmt.Fprintf(out, "%d passed, %d failed\n", passed, failed)
	if failed > 0 {
		return 1
	}
	return 0
}

func resolveTestGameDir(gameDir string) string {
	if filepath.IsAbs(gameDir) {
		return gameDir
	}
	// Prefer the current project's folder (the usual `if --test -game data`
	// run from the project root); fall back to executable-relative like the
	// engine constructor does.
	if abs, err := filepath.Abs(gameDir); err == nil {
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			return abs
		}
	}
	if ex, err := os.Executable(); err == nil {
		exePath := filepath.Join(filepath.Dir(ex), gameDir)
		if info, err := os.Stat(exePath); err == nil && info.IsDir() {
			return exePath
		}
	}
	abs, err := filepath.Abs(gameDir)
	if err != nil {
		return gameDir
	}
	return abs
}

// RunTestCLI is the --test entry point used by the unified `if` binary.
// Usage:
//
//	if --test [-game <dataDir>] [--test-dir <dir>] [testFileOrDir]
//
// Without an explicit test location, all *.iftest files are collected
// recursively from the "test" folder next to the game data folder
// (project layout: data/, save/, test/).
func RunTestCLI(args []string, out io.Writer) int {
	gameDir := "data"
	testDirFlag := ""
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--game" || arg == "-game":
			if i+1 < len(args) {
				gameDir = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "--game="):
			gameDir = strings.TrimPrefix(arg, "--game=")
		case strings.HasPrefix(arg, "-game="):
			gameDir = strings.TrimPrefix(arg, "-game=")
		case arg == "--test-dir" || arg == "-test-dir":
			if i+1 < len(args) {
				testDirFlag = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "--test-dir="):
			testDirFlag = strings.TrimPrefix(arg, "--test-dir=")
		case arg == "--test" || arg == "-test":
			// Tolerate the mode flag appearing in remaining args.
		default:
			positional = append(positional, arg)
		}
	}

	gameDirAbs := resolveTestGameDir(gameDir)

	var testFiles []string
	if len(positional) > 0 {
		target := positional[0]
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			testFiles = []string{target}
		} else {
			testDirFlag = target
		}
	}

	if len(testFiles) == 0 {
		testDir := testDirFlag
		if testDir == "" {
			testDir = filepath.Join(filepath.Dir(gameDirAbs), "test")
		}
		if !filepath.IsAbs(testDir) {
			if abs, err := filepath.Abs(testDir); err == nil {
				// Prefer the path as given relative to the game project root
				// when it exists (e.g. --test-dir test).
				if _, err := os.Stat(abs); err == nil {
					testDir = abs
				} else if alt := filepath.Join(filepath.Dir(gameDirAbs), testDir); alt != testDir {
					if _, err := os.Stat(alt); err == nil {
						testDir = alt
					}
				}
			}
		}
		_ = filepath.WalkDir(testDir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".iftest") {
				testFiles = append(testFiles, path)
			}
			return nil
		})
		sort.Strings(testFiles)
		if len(testFiles) == 0 {
			fmt.Fprintf(out, "no .iftest files found in %s\n", testDir)
			return 1
		}
	}

	return RunTestFiles(gameDirAbs, testFiles, out)
}
