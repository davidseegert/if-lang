//go:build !js

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStaticGameDataCachesSurviveTurnClear(t *testing.T) {
	e, _ := setupTempGame(t, map[string]string{
		"rooms/_main.if": "Start\n",
		"aliases.if":     "foo\nbar\n",
	})

	e.StaticGameData = true
	if got := e.getAlias("bar"); got != "foo" {
		t.Fatalf("initial alias bar = %q, want foo", got)
	}

	// Change alias file on disk. Static builds must keep serving cached data.
	aliasPath := filepath.Join(e.resolvedGameDir, "aliases.if")
	if err := os.WriteFile(aliasPath, []byte("foo\nbaz\n"), 0644); err != nil {
		t.Fatalf("write aliases: %v", err)
	}
	e.clearStaticCaches()

	if got := e.getAlias("bar"); got != "foo" {
		t.Fatalf("static cache lost alias bar: got %q, want foo", got)
	}
	if got := e.getAlias("baz"); got != "baz" {
		t.Fatalf("static cache unexpectedly reloaded baz -> %q", got)
	}
}

func TestStaticGameDataCachesRoomAndRawFile(t *testing.T) {
	e, _ := setupTempGame(t, map[string]string{
		"rooms/_main.if": "$ _name \"Alt\"\n? $flag\n    Nur Text\n@ item, thing\n    Beschreibung\n    ! look\n        ALT\n",
	})
	e.StaticGameData = true

	r1, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("loadRoomAbstraction failed")
	}
	if len(r1.Objects) != 1 || r1.Objects[0].Name != "item" {
		t.Fatalf("unexpected initial room objects: %+v", r1.Objects)
	}

	// Verify template was recognized as state-independent and caches populated.
	e.mu.RLock()
	if len(e.fileTemplateCache) == 0 {
		e.mu.RUnlock()
		t.Fatal("expected file template cache to be populated")
	}
	if cached, ok := e.roomAbstractionCache["#_main"]; !ok || len(cached.Objects) != 1 {
		e.mu.RUnlock()
		t.Fatal("expected room abstraction cache to be populated")
	}
	e.mu.RUnlock()

	// Change room source on disk; static build keeps cached abstraction/content.
	roomPath := filepath.Join(e.resolvedGameDir, "rooms", "_main.if")
	if err := os.WriteFile(roomPath, []byte("$ _name \"Neu\"\n@ item2\n    Neu\n"), 0644); err != nil {
		t.Fatalf("write room: %v", err)
	}
	e.clearStaticCaches()

	r2, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("cached loadRoomAbstraction failed")
	}
	if len(r2.Objects) != 1 || r2.Objects[0].Name != "item" {
		t.Fatalf("static build reloaded changed room: %+v", r2.Objects)
	}
	data, err := e.ReadGameFile(roomPath)
	if err != nil {
		t.Fatalf("ReadGameFile: %v", err)
	}
	if !strings.Contains(string(data), "Alt") {
		t.Fatalf("raw file cache reloaded changed room source: %q", string(data))
	}
}

func TestCompileFileTemplateDetectsStructuralConditionals(t *testing.T) {
	textOnly := compileFileTemplate("? $flag\n    Nur Text\n@ obj\n    Desc\n")
	if textOnly.conditionalAffectsAbstraction {
		t.Fatal("text-only conditional should not mark abstraction as state-dependent")
	}

	structural := compileFileTemplate("? $flag\n    ! action\n        BODY\n")
	if !structural.conditionalAffectsAbstraction {
		t.Fatal("conditional with structural command must be marked state-dependent")
	}

	commandBody := compileFileTemplate("! action\n    ? $flag\n        TEXT\n    @ not_an_object_in_body\n")
	if commandBody.conditionalAffectsAbstraction {
		t.Fatal("conditional inside command body is skipped by abstraction parser")
	}
}

func TestStaticGameDataCachesGlobalCommands(t *testing.T) {
	e, _ := setupTempGame(t, map[string]string{
		"rooms/_main.if": "Start\n",
		"commands.if":    "! ping\n    PONG\n",
	})
	e.StaticGameData = true

	cmds := e.loadGlobalCommands()
	if len(cmds) != 1 || cmds[0].names[0] != "ping" {
		t.Fatalf("unexpected global commands: %+v", cmds)
	}

	cmdPath := filepath.Join(e.resolvedGameDir, "commands.if")
	if err := os.WriteFile(cmdPath, []byte("! pong\n    PONG2\n"), 0644); err != nil {
		t.Fatalf("write commands: %v", err)
	}
	e.clearStaticCaches()
	cmds2 := e.loadGlobalCommands()
	if len(cmds2) != 1 || cmds2[0].names[0] != "ping" {
		t.Fatalf("static global command cache changed: %+v", cmds2)
	}

	// Non-static (hot reload) builds must pick up the changed file after clear.
	e.StaticGameData = false
	e.clearStaticCaches()
	cmds3 := e.loadGlobalCommands()
	if len(cmds3) != 1 || cmds3[0].names[0] != "pong" {
		t.Fatalf("hot-reload global commands did not update: %+v", cmds3)
	}
}

func TestStaticGameDataDoesNotCacheStructuralConditionals(t *testing.T) {
	e, _ := setupTempGame(t, map[string]string{
		"rooms/_main.if": "? $flag\n    ! extra\n        EXTRA\n! normal\n    NORMAL\n",
	})
	e.StaticGameData = true
	statePath := e.getCurrentFilePath()
	e.writeKeyValue(statePath, "$flag", "false")

	r1, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("loadRoomAbstraction failed")
	}
	if len(r1.Commands) != 1 || r1.Commands[0].Names[0] != "normal" {
		t.Fatalf("expected only normal command with flag=false, got %+v", r1.Commands)
	}

	e.writeKeyValue(statePath, "$flag", "true")
	r2, ok := e.loadRoomAbstraction("#_main", true)
	if !ok {
		t.Fatal("loadRoomAbstraction failed on second call")
	}
	foundExtra := false
	for _, cmd := range r2.Commands {
		if len(cmd.Names) > 0 && cmd.Names[0] == "extra" {
			foundExtra = true
		}
	}
	if !foundExtra {
		t.Fatalf("state-dependent structural conditional was cached incorrectly: %+v", r2.Commands)
	}
}
