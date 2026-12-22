package engine

import (
	"strings"
	"testing"
)

func TestDevModeAndDebugCommands(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterInputCommands()

	// Initially Debug is false
	if e.IsDebug() {
		t.Errorf("Expected IsDebug() to be false initially")
	}

	e.SetDebug(true)
	if DevMode && !e.IsDebug() {
		t.Errorf("Expected IsDebug() to be true in dev build when SetDebug(true)")
	}
	if !DevMode && e.IsDebug() {
		t.Errorf("Expected IsDebug() to be false in non-dev build even if SetDebug(true)")
	}

	commands := []string{"_save", "_load", "_reset", "_inventory", "_stack", "_log", "_note"}
	for _, cmd := range commands {
		handler, exists := e.InputCommands[cmd]
		if DevMode {
			if !exists {
				t.Errorf("Expected command %s to exist in dev build", cmd)
			} else {
				// With debug disabled, handler should return false
				e.SetDebug(false)
				if handler(e, []string{cmd}, nil) {
					t.Errorf("Expected command %s to return false when debug is disabled", cmd)
				}
			}
		} else {
			if exists {
				t.Errorf("Expected command %s to NOT exist in non-dev build", cmd)
			}
		}
	}
}

func TestDebugRefusedForEncryptedGame(t *testing.T) {
	// An EncryptedFS-backed engine (embedded assets.blob) must refuse --debug
	// even in a dev build, so a shipped dev-capable binary cannot be turned
	// into a cheat engine by flag alone.
	e, err := NewEngineWithFS(NewTestMockIO(""), "data_test", &EncryptedFS{}, false, false, nil, NewMemoryStorage())
	if err != nil {
		t.Fatalf("failed to create encrypted-game engine: %v", err)
	}
	if e.DebugAllowed() {
		t.Errorf("Expected DebugAllowed() to be false for encrypted game")
	}
	e.SetDebug(true)
	if e.Debug || e.IsDebug() {
		t.Errorf("Expected debug to stay off for encrypted game, got Debug=%v IsDebug=%v", e.Debug, e.IsDebug())
	}

	// Plain-data games keep the existing behaviour.
	plain := NewTestEngine("")
	if !plain.DebugAllowed() {
		t.Errorf("Expected DebugAllowed() to be true for plain game")
	}
	plain.SetDebug(true)
	if DevMode && !plain.IsDebug() {
		t.Errorf("Expected debug to be on for plain game in dev build")
	}
}

func TestDevVariableInspectionAndMutation(t *testing.T) {
	e := NewTestEngine("")
	io := e.IO.(*TestMockIO)
	e.SetDebug(true)

	room := room{Name: "test"}

	// 1. Live variable mutation ($health 50)
	io.Output = nil
	e.parseInputAbstraction("$health 50", room)
	output := strings.TrimSpace(strings.Join(io.Output, ""))
	if DevMode {
		if output != "50" {
			t.Errorf("Expected output '50' after mutation, got '%s'", output)
		}
		val, ok := e.getVariable("$health")
		if !ok || val != "50" {
			t.Errorf("Expected $health to be '50', got '%s'", val)
		}
	} else {
		if output == "50" {
			t.Errorf("Expected $health mutation to not occur in non-dev mode")
		}
	}

	// 2. Live variable inspection ($health)
	io.Output = nil
	e.parseInputAbstraction("$health", room)
	output = strings.TrimSpace(strings.Join(io.Output, ""))
	if DevMode {
		if output != "50" {
			t.Errorf("Expected '50' for $health inspection, got '%s'", output)
		}
	}

	// 3. Temp variable mutation (&counter 10)
	io.Output = nil
	e.parseInputAbstraction("&counter 10", room)
	output = strings.TrimSpace(strings.Join(io.Output, ""))
	if DevMode {
		if output != "10" {
			t.Errorf("Expected '10' for &counter mutation, got '%s'", output)
		}
		if e.TempVariables["counter"] != "10" {
			t.Errorf("Expected e.TempVariables['counter'] to be '10', got '%s'", e.TempVariables["counter"])
		}
	}

	// 4. Temp variable inspection (&counter)
	io.Output = nil
	e.parseInputAbstraction("&counter", room)
	output = strings.TrimSpace(strings.Join(io.Output, ""))
	if DevMode {
		if output != "10" {
			t.Errorf("Expected '10' for &counter inspection, got '%s'", output)
		}
	}

	// 5. System variable protection
	io.Output = nil
	e.parseInputAbstraction("$_room #hacked", room)
	output = strings.TrimSpace(strings.Join(io.Output, ""))
	if DevMode {
		if !strings.Contains(output, "read-only") {
			t.Errorf("Expected read-only error for system variable, got '%s'", output)
		}
	}
}

func TestDevRoomTeleport(t *testing.T) {
	e := NewTestEngine("")
	io := e.IO.(*TestMockIO)
	e.SetDebug(true)

	currentRoom := room{Name: "start"}

	// Teleport to testroom (#testroom exists in data_test/rooms/testroom.if)
	io.Output = nil
	e.parseInputAbstraction("#testroom", currentRoom)
	output := strings.TrimSpace(strings.Join(io.Output, ""))
	if DevMode {
		// Verify room was loaded and state updated
		roomVal, ok := e.readKeyValue(e.getCurrentFilePath(), "$_room")
		if !ok || roomVal != "#testroom" {
			t.Errorf("Expected $_room to be '#testroom' after teleport, got '%s'", roomVal)
		}
	} else {
		if strings.Contains(output, "apple") {
			t.Errorf("Expected teleport to not occur in non-dev mode")
		}
	}
}

func TestDevVariableDumpAndStack(t *testing.T) {
	e := NewTestEngine("")
	io := e.IO.(*TestMockIO)
	e.SetDebug(true)

	// Set sample state and temp variables
	e.writeKeyValue(e.getCurrentFilePath(), "$health", "100")
	e.writeKeyValue(e.getCurrentFilePath(), "$$global_score", "99")
	e.TempVariables["temp_step"] = "1"

	room := room{Name: "test"}

	// 1. Dump all variables ($)
	io.Output = nil
	e.parseInputAbstraction("$", room)
	dumpOutput := strings.Join(io.Output, "")
	if DevMode {
		if !strings.Contains(dumpOutput, "$health: 100") {
			t.Errorf("Expected dump to contain '$health: 100', got:\n%s", dumpOutput)
		}
		if !strings.Contains(dumpOutput, "&temp_step: 1") {
			t.Errorf("Expected dump to contain '&temp_step: 1', got:\n%s", dumpOutput)
		}
	}

	// 2. Dump global variables ($$)
	io.Output = nil
	e.parseInputAbstraction("$$", room)
	globalDump := strings.Join(io.Output, "")
	if DevMode {
		if !strings.Contains(globalDump, "$$global_score: 99") {
			t.Errorf("Expected global dump to contain '$$global_score: 99', got:\n%s", globalDump)
		}
		if strings.Contains(globalDump, "&temp_step") {
			t.Errorf("Global dump should not contain temp variables, got:\n%s", globalDump)
		}
	}

	// 3. Stack inspection (_stack)
	e.clearStack()
	e.stackPush("apple")
	e.stackPush("banana")
	io.Output = nil
	e.parseInputAbstraction("_stack", room)
	stackOutput := strings.Join(io.Output, "")
	if DevMode {
		if !strings.Contains(stackOutput, "apple") || !strings.Contains(stackOutput, "banana") {
			t.Errorf("Expected stack output to contain pushed items, got:\n%s", stackOutput)
		}
	}
}
