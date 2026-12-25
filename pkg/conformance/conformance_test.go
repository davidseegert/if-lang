package conformance_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/internal/testvm"
	"github.com/davidseegert/if-lang/pkg/cgen"
	"github.com/davidseegert/if-lang/pkg/engine"
	"github.com/davidseegert/if-lang/pkg/glulx"
	"github.com/davidseegert/if-lang/pkg/jsgen"
	"github.com/davidseegert/if-lang/pkg/lint"
	"github.com/davidseegert/if-lang/pkg/phpgen"
	"github.com/davidseegert/if-lang/pkg/zcode"
)

type skipSpec struct {
	Reason  string `json:"reason"`
	DocTerm string `json:"doc_term"`
}

type caseMeta struct {
	Skip                  map[string]skipSpec `json:"skip"`
	Mode                  string              `json:"mode"` // "exact" (default), "contains", or "none"
	ExpectContains        []string            `json:"expect_contains"`
	ExpectLintCodes       []string            `json:"expect_lint_codes"`
	ExpectCompileWarnings map[string][]string `json:"expect_compile_warnings"`
}

type memStorage struct {
	files map[string][]byte
}

func (m *memStorage) Read(path string) ([]byte, error) {
	d, ok := m.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), d...), nil
}
func (m *memStorage) Write(path string, data []byte) error {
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

func stripProtocolTags(s string) string {
	for {
		start := strings.Index(s, "<#")
		if start < 0 {
			return s
		}
		end := strings.Index(s[start:], "#>")
		if end < 0 {
			return s
		}
		s = s[:start] + s[start+end+2:]
	}
}

func normalizeOutput(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "> > ", ">\n> ")
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		tr := strings.TrimSpace(l)
		if tr == "" {
			continue
		}
		// Standalone protocol-only lines are control events, not prose lines.
		if strings.HasPrefix(tr, "<#") && stripProtocolTags(tr) == "" {
			continue
		}
		tr = strings.TrimSpace(stripProtocolTags(tr))
		if tr != "" {
			lines = append(lines, tr)
		}
	}
	return strings.Join(lines, "\n")
}

func splitInputs(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.TrimSuffix(raw, "\n")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

func findCCompiler() string {
	for _, cc := range []string{"cc", "clang", "gcc"} {
		if p, err := exec.LookPath(cc); err == nil {
			return p
		}
	}
	return ""
}

func detectLanguage(gameDir string) string {
	data, err := os.ReadFile(filepath.Join(gameDir, "config.if"))
	if err != nil {
		return "EN"
	}
	if strings.Contains(string(data), "\"DE\"") {
		return "DE"
	}
	return "EN"
}

func checkCompileWarnings(t *testing.T, target string, want []string, got string) {
	t.Helper()
	for _, sub := range want {
		if !strings.Contains(got, sub) {
			t.Errorf("[%s] compile warnings missing %q\n--- warnings ---\n%s", target, sub, got)
		}
	}
}

func TestConformanceSuite(t *testing.T) {
	rootDir := filepath.Join("..", "..", "testdata", "conformance")
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		t.Fatalf("read conformance dir %s: %v", rootDir, err)
	}
	var cases []string
	for _, ent := range entries {
		if ent.IsDir() {
			cases = append(cases, ent.Name())
		}
	}
	sort.Strings(cases)
	if len(cases) == 0 {
		t.Fatalf("no conformance test cases found in %s", rootDir)
	}

	compatDocPath := filepath.Join("..", "..", "..", "if-website", "content", "docs", "deployment", "compatibility.md")
	compatDocBytes, compatDocErr := os.ReadFile(compatDocPath)
	compatDoc := string(compatDocBytes)

	ccPath := findCCompiler()
	nodePath, _ := exec.LookPath("node")
	phpPath, _ := exec.LookPath("php")

	for _, caseName := range cases {
		caseDir := filepath.Join(rootDir, caseName)
		t.Run(caseName, func(t *testing.T) {
			inBytes, err := os.ReadFile(filepath.Join(caseDir, "input.txt"))
			if err != nil {
				t.Fatalf("read input.txt: %v", err)
			}
			inputRaw := strings.ReplaceAll(string(inBytes), "\r\n", "\n")
			if !strings.HasSuffix(inputRaw, "\n") {
				inputRaw += "\n"
			}
			inputLines := splitInputs(inputRaw)

			meta := caseMeta{Mode: "exact"}
			if mb, err := os.ReadFile(filepath.Join(caseDir, "meta.json")); err == nil {
				if err := json.Unmarshal(mb, &meta); err != nil {
					t.Fatalf("parse meta.json: %v", err)
				}
				if meta.Mode == "" {
					meta.Mode = "exact"
				}
			}

			// Enforce that every skip carries a non-empty reason and is documented in compatibility.md.
			for target, sk := range meta.Skip {
				if strings.TrimSpace(sk.Reason) == "" {
					t.Errorf("meta.json skip for %q must specify a non-empty reason", target)
				}
				if strings.TrimSpace(sk.DocTerm) == "" {
					t.Errorf("meta.json skip for %q must specify a non-empty doc_term matching compatibility.md", target)
				} else if compatDocErr == nil && !strings.Contains(compatDoc, sk.DocTerm) {
					t.Errorf("meta.json skip doc_term %q (for %q) not found in %s", sk.DocTerm, target, compatDocPath)
				}
			}

			isSkipped := func(target string) bool {
				_, ok := meta.Skip[target]
				return ok
			}

			// Optional static lint diagnostic assertions.
			if len(meta.ExpectLintCodes) > 0 {
				t.Run("lint", func(t *testing.T) {
					idx := lint.NewIndex(caseDir)
					diags, err := idx.ValidateWorkspace()
					if err != nil {
						t.Fatalf("ValidateWorkspace: %v", err)
					}
					gotCodes := make(map[string]bool, len(diags))
					for _, d := range diags {
						gotCodes[d.Code] = true
					}
					for _, wantCode := range meta.ExpectLintCodes {
						if !gotCodes[wantCode] {
							t.Errorf("expected lint diagnostic code %q, got diagnostics: %+v", wantCode, diags)
						}
					}
				})
			}

			var wantNorm string
			if meta.Mode == "exact" {
				expBytes, err := os.ReadFile(filepath.Join(caseDir, "expected.txt"))
				if err != nil {
					t.Fatalf("read expected.txt: %v", err)
				}
				wantNorm = normalizeOutput(string(expBytes))
			}

			checkOutput := func(t *testing.T, backend, got string) {
				t.Helper()
				if meta.Mode == "none" {
					return
				}
				if meta.Mode == "contains" {
					rest := got
					for _, sub := range meta.ExpectContains {
						idx := strings.Index(rest, sub)
						if idx < 0 {
							t.Fatalf("[%s] output missing ordered substring %q\n--- remaining output ---\n%s\n--- full output ---\n%s",
								backend, sub, rest, got)
						}
						rest = rest[idx+len(sub):]
					}
					return
				}
				gotNorm := normalizeOutput(got)
				if gotNorm != wantNorm {
					t.Fatalf("[%s] output mismatch\n=== want ===\n%s\n=== got ===\n%s", backend, wantNorm, gotNorm)
				}
			}

			// 1. Go Engine (reference runtime)
			if !isSkipped("engine") {
				t.Run("engine", func(t *testing.T) {
					mockIO := engine.NewTestMockIO(inputRaw)
					e, err := engine.NewEngineWithStorage(mockIO, caseDir, false, false, nil, &memStorage{files: make(map[string][]byte)})
					if err != nil {
						t.Fatalf("NewEngineWithStorage: %v", err)
					}
					e.BasePath = filepath.Dir(caseDir)
					e.GameDir = filepath.Base(caseDir)
					e.SaveDir = t.TempDir()
					// Plain-text conformance compares visible prose; presentation
					// commands are verified by dedicated style tests/backends.
					e.OverrideConfig("_tags", "false")
					e.Run(detectLanguage(caseDir))
					checkOutput(t, "engine", strings.Join(mockIO.Output, ""))
				})
			}

			// 2 & 3. Z-Machine v5 and v8 (pure-Go test VM)
			for _, ver := range []int{5, 8} {
				bname := "zcode-v5"
				if ver == 8 {
					bname = "zcode-v8"
				}
				if isSkipped(bname) {
					continue
				}
				t.Run(bname, func(t *testing.T) {
					var warnBuf bytes.Buffer
					res, err := zcode.Compile(zcode.CompileOptions{
						GameDir:    caseDir,
						Version:    ver,
						WarnWriter: &warnBuf,
					})
					if err != nil {
						t.Fatalf("zcode.Compile(v%d): %v", ver, err)
					}
					checkCompileWarnings(t, bname, meta.ExpectCompileWarnings[bname], warnBuf.String())
					got, err := testvm.RunZMachine(res.StoryBytes, inputLines)
					if err != nil {
						t.Fatalf("RunZMachine: %v\nOutput:\n%s", err, got)
					}
					checkOutput(t, bname, got)
				})
			}

			// 4. Glulx 3.1.2 (pure-Go Glulx + Glk test VM)
			if !isSkipped("glulx") {
				t.Run("glulx", func(t *testing.T) {
					var warnBuf bytes.Buffer
					res, err := glulx.Compile(glulx.CompileOptions{
						GameDir:    caseDir,
						WarnWriter: &warnBuf,
					})
					if err != nil {
						t.Fatalf("glulx.Compile: %v", err)
					}
					checkCompileWarnings(t, "glulx", meta.ExpectCompileWarnings["glulx"], warnBuf.String())
					got, err := testvm.RunGlulx(res.StoryBytes, inputLines)
					if err != nil {
						t.Fatalf("RunGlulx: %v\nOutput:\n%s", err, got)
					}
					checkOutput(t, "glulx", got)
				})
			}

			// 5. ANSI C89 Transpiler (compiles & runs natively if a C compiler is present)
			if !isSkipped("cgen") {
				t.Run("cgen", func(t *testing.T) {
					if ccPath == "" {
						t.Skip("no C compiler found in PATH")
					}
					var warnBuf bytes.Buffer
					res, err := cgen.Compile(cgen.CompileOptions{
						GameDir:    caseDir,
						WarnWriter: &warnBuf,
					})
					if err != nil {
						t.Fatalf("cgen.Compile: %v", err)
					}
					checkCompileWarnings(t, "cgen", meta.ExpectCompileWarnings["cgen"], warnBuf.String())
					workDir := t.TempDir()
					cFile := filepath.Join(workDir, "game.c")
					binFile := filepath.Join(workDir, "game")
					if err := os.WriteFile(cFile, []byte(res.CSource), 0644); err != nil {
						t.Fatal(err)
					}
					buildCmd := exec.Command(ccPath, "-std=c89", "-pedantic", "-Wall", "-Wextra", "-Werror", "-O2", cFile, "-lm", "-o", binFile)
					if out, err := buildCmd.CombinedOutput(); err != nil {
						t.Fatalf("C89 compile failed: %v\n%s", err, string(out))
					}
					runCmd := exec.Command(binFile)
					runCmd.Dir = workDir
					runCmd.Stdin = strings.NewReader(inputRaw)
					var stdout, stderr bytes.Buffer
					runCmd.Stdout = &stdout
					runCmd.Stderr = &stderr
					if err := runCmd.Run(); err != nil {
						t.Fatalf("C89 binary failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
					}
					checkOutput(t, "cgen", stdout.String())
				})
			}

			// 6. ES5 UMD JavaScript Compiler (runs via node if present)
			if !isSkipped("jsgen") {
				t.Run("jsgen", func(t *testing.T) {
					if nodePath == "" {
						t.Skip("node not found in PATH")
					}
					var warnBuf bytes.Buffer
					res, err := jsgen.Compile(jsgen.CompileOptions{
						GameDir:    caseDir,
						WarnWriter: &warnBuf,
					})
					if err != nil {
						t.Fatalf("jsgen.Compile: %v", err)
					}
					checkCompileWarnings(t, "jsgen", meta.ExpectCompileWarnings["jsgen"], warnBuf.String())
					workDir := t.TempDir()
					jsFile := filepath.Join(workDir, "game.js")
					runnerFile := filepath.Join(workDir, "runner.js")
					if err := os.WriteFile(jsFile, []byte(res.JSSource), 0644); err != nil {
						t.Fatal(err)
					}
					runnerJS := `const fs = require('fs');
const path = require('path');
const IFGame = require('./game.js');
const inputs = JSON.parse(process.argv[2]);
const saveDir = process.argv[3];
const game = IFGame.create({
    stripProtocol: true,
    onOutput: function (s) { process.stdout.write(s); },
    storage: {
        save: function (slot, data) {
            const p = path.join(saveDir, 'save_' + String(slot).replace(/[^a-zA-Z0-9_-]/g, '_') + '.json');
            fs.writeFileSync(p, data, 'utf8');
            return true;
        },
        load: function (slot) {
            const p = path.join(saveDir, 'save_' + String(slot).replace(/[^a-zA-Z0-9_-]/g, '_') + '.json');
            if (!fs.existsSync(p)) return null;
            return fs.readFileSync(p, 'utf8');
        }
    }
});
game.start();
for (let i = 0; i < inputs.length && game.isRunning(); i++) {
    game.sendInput(inputs[i]);
}
`
					if err := os.WriteFile(runnerFile, []byte(runnerJS), 0644); err != nil {
						t.Fatal(err)
					}
					inJSON, err := json.Marshal(inputLines)
					if err != nil {
						t.Fatal(err)
					}
					runCmd := exec.Command(nodePath, runnerFile, string(inJSON), workDir)
					runCmd.Dir = workDir
					var stdout, stderr bytes.Buffer
					runCmd.Stdout = &stdout
					runCmd.Stderr = &stderr
					if err := runCmd.Run(); err != nil {
						t.Fatalf("JS runner failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
					}
					checkOutput(t, "jsgen", stdout.String())
				})
			}

			// 7. PHP Bytecode VM Compiler (runs via php CLI if present)
			if !isSkipped("phpgen") {
				t.Run("phpgen", func(t *testing.T) {
					if phpPath == "" {
						t.Skip("php not found in PATH")
					}
					var warnBuf bytes.Buffer
					res, err := phpgen.Compile(phpgen.CompileOptions{
						GameDir:    caseDir,
						WarnWriter: &warnBuf,
					})
					if err != nil {
						t.Fatalf("phpgen.Compile: %v", err)
					}
					checkCompileWarnings(t, "phpgen", meta.ExpectCompileWarnings["phpgen"], warnBuf.String())
					workDir := t.TempDir()
					phpFile := filepath.Join(workDir, "game.php")
					saveDir := filepath.Join(workDir, "save")
					if err := os.WriteFile(phpFile, []byte(res.PHPSource), 0644); err != nil {
						t.Fatal(err)
					}
					sid := "0123456789abcdef"
					var stdin bytes.Buffer
					req0, _ := json.Marshal(map[string]interface{}{
						"action": "start", "sid": sid, "save_dir": saveDir,
					})
					stdin.Write(req0)
					stdin.WriteByte('\n')
					for _, ln := range inputLines {
						req, _ := json.Marshal(map[string]interface{}{
							"action": "input", "sid": sid, "save_dir": saveDir, "input": ln,
						})
						stdin.Write(req)
						stdin.WriteByte('\n')
					}
					runCmd := exec.Command(phpPath, phpFile)
					runCmd.Dir = workDir
					runCmd.Stdin = &stdin
					var stdout, stderr bytes.Buffer
					runCmd.Stdout = &stdout
					runCmd.Stderr = &stderr
					if err := runCmd.Run(); err != nil {
						t.Fatalf("PHP runner failed: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
					}
					if stderr.Len() > 0 {
						t.Fatalf("PHP runner emitted stderr:\n%s", stderr.String())
					}
					var combined strings.Builder
					for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
						if strings.TrimSpace(line) == "" {
							continue
						}
						var r struct {
							Output string `json:"output"`
						}
						if err := json.Unmarshal([]byte(line), &r); err != nil {
							t.Fatalf("PHP invalid JSON %q: %v", line, err)
						}
						combined.WriteString(r.Output)
					}
					checkOutput(t, "phpgen", combined.String())
				})
			}
		})
	}
}
