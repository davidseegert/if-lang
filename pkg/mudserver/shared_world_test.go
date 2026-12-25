package mudserver

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/pkg/cgen"
	"github.com/davidseegert/if-lang/pkg/engine"
	"github.com/davidseegert/if-lang/pkg/glulx"
	"github.com/davidseegert/if-lang/pkg/jsgen"
	"github.com/davidseegert/if-lang/pkg/zcode"
)

func TestGameServerSharedWorldStoreAndCompiledTargets(t *testing.T) {
	tmpDir := t.TempDir()
	gameDir := filepath.Join(tmpDir, "data")
	write := func(rel, content string) {
		full := filepath.Join(gameDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	write("config.if", "$ _shared_drop_on_logout true\n$ _start_room \"#_main\"\n")
	write("variables.if", "$* global_flag false\n")
	write("objects/crown.if", `@* crown
    $ _location #_main
    A crown.
`)
	write("rooms/_main.if", `$* gate_open false
Room.
! act
    : set $gate_open true
    : set $$global_flag true
    : player_take @crown
    P $_player N $_player_name H ..
    : print object_holder @crown
`)

	// Verify all 4 ahead-of-time compilers accept $* / @* / $_player / $_player_name / object_holder.
	outDir := filepath.Join(tmpDir, "dist")
	if _, err := cgen.Compile(cgen.CompileOptions{GameDir: gameDir, OutputPath: filepath.Join(outDir, "game.c"), WarnWriter: io.Discard}); err != nil {
		t.Fatalf("cgen.Compile failed: %v", err)
	}
	if _, err := jsgen.Compile(jsgen.CompileOptions{GameDir: gameDir, OutputPath: filepath.Join(outDir, "game.js"), WarnWriter: io.Discard}); err != nil {
		t.Fatalf("jsgen.Compile failed: %v", err)
	}
	if _, err := zcode.Compile(zcode.CompileOptions{GameDir: gameDir, OutputPath: filepath.Join(outDir, "game.z5"), WarnWriter: io.Discard}); err != nil {
		t.Fatalf("zcode.Compile failed: %v", err)
	}
	if _, err := glulx.Compile(glulx.CompileOptions{GameDir: gameDir, OutputPath: filepath.Join(outDir, "game.ulx"), WarnWriter: io.Discard}); err != nil {
		t.Fatalf("glulx.Compile failed: %v", err)
	}

	// Verify GameServer WorldStore + _shared_drop_on_logout
	srv := NewGameServer(gameDir, "EN")
	worldDir := filepath.Join(tmpDir, "save", "data", "_world")
	ws, err := engine.NewWorldStore(engine.NewOSStorage(), worldDir)
	if err != nil {
		t.Fatalf("NewWorldStore: %v", err)
	}
	srv.SetWorldStore(ws)

	io := NewWebIO()
	e, err := engine.NewEngineWithStorage(io, gameDir, false, true, srv, engine.NewOSStorage())
	if err != nil {
		t.Fatalf("NewEngineWithStorage: %v", err)
	}
	e.BasePath = tmpDir
	e.ResumeSession("EN")
	_ = e.CreateUser("Alice", engine.HashPassword("pw"))
	e.SetCurrentUser("Alice")
	e.WriteKeyValueDirect("$_room", "#_main")
	e.SetScriptContext("#_main", "")
	e.RunTurn("act")

	if v, ok := srv.ReadSharedKeyValue("#_main$gate_open"); !ok || v != "true" {
		t.Fatalf("#_main$gate_open = %q (%v), want true", v, ok)
	}
	if v, ok := srv.ReadSharedKeyValue("@crown$_location"); !ok || v != "_inventory:alice" {
		t.Fatalf("@crown$_location = %q (%v), want _inventory:alice", v, ok)
	}

	// ReleaseSharedOnDisconnect honors _shared_drop_on_logout true
	e.ReleaseSharedOnDisconnect()
	if v, ok := srv.ReadSharedKeyValue("@crown$_location"); ok {
		t.Fatalf("expected @crown$_location unset on disconnect when _shared_drop_on_logout=true, got %q", v)
	}

	// Verify world shard flushed to disk for gate_open
	shardBytes, err := os.ReadFile(filepath.Join(worldDir, "rooms", "_main.if"))
	if err != nil {
		t.Fatalf("expected room shard: %v", err)
	}
	if !strings.Contains(string(shardBytes), "#_main$gate_open true") {
		t.Fatalf("room shard = %q, want #_main$gate_open true", string(shardBytes))
	}
}
