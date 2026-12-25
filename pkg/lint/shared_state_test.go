package lint

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLintSharedVariablesAndObjects(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) string {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		return full
	}

	write("variables.if", "$* world_day 1\n$* _room \"bad\"\n")
	write("objects/crown.if", "@* golden_crown\n    $* redundant true\n    A crown.\n")
	write("rooms/_main.if", `$* gate_open false
$ world_day 99
$ dup 1
$* dup 2
Room text $gate_open.
! pull
    $* inside_cmd true
    : set $gate_open true
`)

	idx := NewIndex(dir)
	if err := idx.Rebuild(); err != nil {
		t.Fatalf("Rebuild failed: %v", err)
	}

	// Verify Shared flags indexed for LSP hover/completion
	if defs := idx.Objects[NormalizeKey("golden_crown")]; len(defs) == 0 || !defs[0].Shared {
		t.Fatalf("expected golden_crown indexed as Shared=true, got %+v", defs)
	}
	if defs := idx.Variables[NormalizeKey("gate_open")]; len(defs) == 0 || !defs[0].Shared {
		t.Fatalf("expected gate_open indexed as Shared=true, got %+v", defs)
	}

	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("ValidateWorkspace failed: %v", err)
	}
	codes := map[string]bool{}
	for _, d := range diags {
		codes[d.Code] = true
	}

	for _, want := range []string{
		"reserved-shared-variable",
		"redundant-shared-in-shared-object",
		"shared-shadowing",
		"duplicate-shared-personal-var",
		"shared-var-in-command",
	} {
		if !codes[want] {
			t.Errorf("expected diagnostic code %q, got codes=%v", want, codes)
		}
	}
}
