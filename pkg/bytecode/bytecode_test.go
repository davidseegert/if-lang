package bytecode

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/davidseegert/if-lang/pkg/ir"
)

func TestCompileSharedAndMudMetadata(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"config.if":    "$ _start_room \"#_main\"\n$ _shared_drop_on_logout true\n",
		"variables.if": "$ personal 1\n$* world_lever false\n",
		"rooms/_main.if": `$* gate_open false
@* crown
    $* shine 5
    A golden crown.
! shout
    : mud_broadcast "hi"
    : print object_holder @crown
    : print $_player
`,
	}
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}

	proj, err := ir.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	prog := Compile(proj, CompileOptions{
		TargetName:    "PHP",
		AllowMudWords: true,
		MudMode:       true,
	})
	if !prog.SharedDropOnLogout {
		t.Fatalf("expected SharedDropOnLogout=true")
	}

	sharedVars := map[string]bool{}
	for _, sp := range prog.PersistSpecs {
		if sp.Shared {
			sharedVars[prog.VarNames[sp.VarNameID]] = true
		}
	}
	for _, want := range []string{"world_lever", "gate_open", "shine"} {
		if !sharedVars[want] {
			t.Fatalf("expected %q to be marked Shared in PersistSpecs, got %v", want, sharedVars)
		}
	}
	if sharedVars["personal"] {
		t.Fatalf("did not expect personal var to be marked Shared")
	}

	foundSharedCrown := false
	for _, ospec := range prog.ObjStates {
		if prog.ObjNames[ospec.ObjNameID] == "crown" && ospec.Shared {
			foundSharedCrown = true
		}
	}
	if !foundSharedCrown {
		t.Fatalf("expected @* crown ObjState to have Shared=true")
	}

	// Verify mud_broadcast and object_holder were emitted as OpWord (not mud_unsupported)
	seenBroadcast := false
	seenHolder := false
	seenSysPlayer := false
	for _, fn := range prog.Funcs {
		for _, in := range fn {
			if in.Op == OpWord && in.Str == "mud_broadcast" {
				seenBroadcast = true
			}
			if in.Op == OpWord && in.Str == "object_holder" {
				seenHolder = true
			}
			if in.Op == OpPushRef && in.A == TySysVar && (in.B>>16) == SysPlayer {
				seenSysPlayer = true
			}
		}
	}
	if !seenBroadcast || !seenHolder || !seenSysPlayer {
		t.Fatalf("expected AllowMudWords emissions: broadcast=%v holder=%v sysPlayer=%v", seenBroadcast, seenHolder, seenSysPlayer)
	}
}
