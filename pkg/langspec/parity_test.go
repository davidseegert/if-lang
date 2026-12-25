package langspec_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/pkg/engine"
	"github.com/davidseegert/if-lang/pkg/ir"
	"github.com/davidseegert/if-lang/pkg/langspec"
	"github.com/davidseegert/if-lang/pkg/lint"
)

func TestRegistryIntegrity(t *testing.T) {
	seenWords := make(map[string]bool, len(langspec.Words))
	for _, w := range langspec.Words {
		if w.Name == "" {
			t.Fatal("empty word name in langspec.Words")
		}
		if seenWords[w.Name] {
			t.Errorf("duplicate word %q in langspec.Words", w.Name)
		}
		seenWords[w.Name] = true
		if w.Signature == "" || w.Description == "" || w.Category == "" || w.GrammarGroup == "" {
			t.Errorf("word %q is missing required metadata", w.Name)
		}
	}

	seenVars := make(map[string]bool, len(langspec.SystemVars))
	for _, sv := range langspec.SystemVars {
		if sv.Name == "" {
			t.Fatal("empty system var name in langspec.SystemVars")
		}
		if seenVars[sv.Name] {
			t.Errorf("duplicate system var %q in langspec.SystemVars", sv.Name)
		}
		seenVars[sv.Name] = true
	}

	seenCB := make(map[string]bool, len(langspec.Callbacks))
	for _, cb := range langspec.Callbacks {
		if seenCB[cb] {
			t.Errorf("duplicate callback %q in langspec.Callbacks", cb)
		}
		seenCB[cb] = true
	}
}

func TestEngineWordParity(t *testing.T) {
	e := engine.NewTestEngine("")
	e.RegisterUserCommands()
	e.RegisterMudCommands()

	for _, w := range langspec.Words {
		if _, ok := e.Words[w.Name]; !ok {
			if _, unsup := w.Unsupported[langspec.TargetEngine]; !unsup {
				t.Errorf("langspec word %q is not registered in pkg/engine", w.Name)
			}
		}
	}
	for name := range e.Words {
		if !langspec.IsBuiltinWord(name) {
			t.Errorf("pkg/engine registers word %q which is missing from pkg/langspec", name)
		}
	}
}

func TestLintAndIRParity(t *testing.T) {
	if len(lint.BuiltInWords) != len(langspec.Words) {
		t.Errorf("lint.BuiltInWords len=%d != langspec.Words len=%d", len(lint.BuiltInWords), len(langspec.Words))
	}
	if len(ir.BuiltinWords) != len(langspec.Words) {
		t.Errorf("ir.BuiltinWords len=%d != langspec.Words len=%d", len(ir.BuiltinWords), len(langspec.Words))
	}
	for _, w := range langspec.Words {
		if _, ok := lint.BuiltInWords[w.Name]; !ok {
			t.Errorf("word %q missing from lint.BuiltInWords", w.Name)
		}
		if !ir.BuiltinWords[w.Name] {
			t.Errorf("word %q missing from ir.BuiltinWords", w.Name)
		}
	}
	if len(lint.SystemVars) != len(langspec.SystemVars) {
		t.Errorf("lint.SystemVars len=%d != langspec.SystemVars len=%d", len(lint.SystemVars), len(langspec.SystemVars))
	}
	if len(ir.ValidCallbackNames) != len(langspec.Callbacks) {
		t.Errorf("ir.ValidCallbackNames len=%d != langspec.Callbacks len=%d", len(ir.ValidCallbackNames), len(langspec.Callbacks))
	}
	if len(engine.ValidCallbackNames) != len(langspec.Callbacks) {
		t.Errorf("engine.ValidCallbackNames len=%d != langspec.Callbacks len=%d", len(engine.ValidCallbackNames), len(langspec.Callbacks))
	}
	for _, cb := range langspec.Callbacks {
		if !ir.ValidCallbackNames[cb] {
			t.Errorf("callback %q missing from ir.ValidCallbackNames", cb)
		}
		if !engine.ValidCallbackNames[cb] {
			t.Errorf("callback %q missing from engine.ValidCallbackNames", cb)
		}
	}
}

func TestCompilerWordSwitchParity(t *testing.T) {
	backends := []struct {
		target langspec.Target
		file   string
	}{
		{langspec.TargetCGen, filepath.Join("..", "bytecode", "compiler.go")},
		{langspec.TargetJSGen, filepath.Join("..", "bytecode", "compiler.go")},
		{langspec.TargetPHPGen, filepath.Join("..", "bytecode", "compiler.go")},
		{langspec.TargetZCode, filepath.Join("..", "zcode", "compiler.go")},
		{langspec.TargetGlulx, filepath.Join("..", "glulx", "compiler.go")},
	}

	for _, b := range backends {
		t.Run(string(b.target), func(t *testing.T) {
			cases := extractWordSwitchCases(t, b.file)
			for _, w := range langspec.Words {
				if !cases[w.Name] {
					if _, unsup := w.Unsupported[b.target]; !unsup {
						t.Errorf("backend %s compiler.go missing case for word %q (and not declared unsupported in langspec)", b.target, w.Name)
					}
				}
			}
			for name := range cases {
				if !langspec.IsBuiltinWord(name) {
					t.Errorf("backend %s compiler.go handles unknown word %q not in pkg/langspec", b.target, name)
				}
			}
		})
	}
}

func extractWordSwitchCases(t *testing.T, filePath string) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filePath, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", filePath, err)
	}
	found := make(map[string]bool)
	matchedSwitch := false
	ast.Inspect(f, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		ident, ok := sw.Tag.(*ast.Ident)
		if !ok || ident.Name != "word" {
			return true
		}
		matchedSwitch = true
		for _, stmt := range sw.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			for _, expr := range cc.List {
				lit, ok := expr.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				val, err := strconv.Unquote(lit.Value)
				if err == nil {
					found[val] = true
				}
			}
		}
		return false
	})
	if !matchedSwitch {
		t.Fatalf("no `switch word` found in %s", filePath)
	}
	return found
}

func TestEditorGrammarParity(t *testing.T) {
	vscodePath := filepath.Join("..", "..", "..", "if-vscode", "syntaxes", "if.tmLanguage.json")
	if raw, err := os.ReadFile(vscodePath); err == nil {
		content := string(raw)
		for _, w := range langspec.Words {
			if w.GrammarGroup == langspec.GroupOperator {
				continue
			}
			if !strings.Contains(content, w.Name) {
				t.Errorf("VS Code grammar %s missing built-in word %q (run `go generate ./pkg/langspec`)", vscodePath, w.Name)
			}
		}
	}

	websitePaths := []string{
		filepath.Join("..", "..", "..", "if-website", "static", "if.tmLanguage.json"),
		filepath.Join("..", "..", "..", "if-website", "static", "grammars", "if.tmLanguage.json"),
	}
	for _, websitePath := range websitePaths {
		if raw, err := os.ReadFile(websitePath); err == nil {
			content := string(raw)
			for _, w := range langspec.Words {
				if w.GrammarGroup == langspec.GroupOperator {
					continue
				}
				if !strings.Contains(content, w.Name) {
					t.Errorf("Website grammar %s missing built-in word %q (run `go generate ./pkg/langspec`)", websitePath, w.Name)
				}
			}
		}
	}

	zedPath := filepath.Join("..", "..", "..", "if-zed", "tree-sitter-if", "grammar.js")
	if raw, err := os.ReadFile(zedPath); err == nil {
		content := string(raw)
		for _, w := range langspec.Words {
			if w.GrammarGroup == langspec.GroupOperator {
				continue
			}
			if !strings.Contains(content, "'"+w.Name+"'") {
				t.Errorf("Zed grammar %s missing built-in word %q (run `go generate ./pkg/langspec`)", zedPath, w.Name)
			}
		}
	}
}
