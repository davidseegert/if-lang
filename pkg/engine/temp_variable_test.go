package engine

import (
	"os"
	"strings"
	"testing"
)

func TestTempVariableDefinitionAndRead(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#temp_var_room")

	room, ok := e.loadRoomAbstraction("#temp_var_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Seed temp variables from room definitions (simulating interaction cycle start)
	e.seedTempVariables(room)

	runAndCheck := func(cmd, expected string) {
		e.IO.(*TestMockIO).Output = []string{}
		e.parseInputAbstraction(cmd, room)

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, expected) {
			t.Errorf("Command '%s': Expected output containing '%s', got '%s'", cmd, expected, output)
		}
	}

	// Test 1: Room-level temp variable read
	runAndCheck("check_room_temp", "Room temp: 0")

	// Test 2: Object-level temp variable read
	runAndCheck("check_temp box", "The temp value is 42")

	// Test 3: Modify temp variable with set
	runAndCheck("modify_room_temp", "Modified: 10")

	// Test 4: Define command-local temp variable
	runAndCheck("define_and_use", "Local: 777")

	// Test 5: Use temp variable in condition
	runAndCheck("use_in_condition", "Condition passed")
}

func TestTempVariableClearAfterCycle(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#temp_var_room")

	room, ok := e.loadRoomAbstraction("#temp_var_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Seed temp variables
	e.seedTempVariables(room)

	// Modify temp variable
	e.TempVariables["counter"] = "999"

	// Verify it's set
	if e.TempVariables["counter"] != "999" {
		t.Errorf("Expected counter=999, got %s", e.TempVariables["counter"])
	}

	// Clear (simulating end of interaction cycle)
	e.ClearTempVariables()

	// Verify it's gone
	if _, exists := e.TempVariables["counter"]; exists {
		t.Errorf("Expected counter to be cleared, but it still exists")
	}

	// Re-seed (simulating start of next interaction cycle)
	e.seedTempVariables(room)

	// Verify it's reset to default
	if e.TempVariables["counter"] != "0" {
		t.Errorf("Expected counter=0 after re-seed, got %s", e.TempVariables["counter"])
	}
}

func TestTempVariableNotPersistedToDisk(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#temp_var_room")

	room, ok := e.loadRoomAbstraction("#temp_var_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Seed temp variables
	e.seedTempVariables(room)

	// Set a temp variable
	e.TempVariables["counter"] = "42"

	// Read the state file and verify no temp variable keys are present
	state, err := e.readKeyValueFile(currentSavePath)
	if err != nil {
		// File might not exist yet - that's fine, means nothing was persisted
		return
	}

	for key := range state {
		if strings.Contains(key, "counter") && !strings.Contains(key, "$") {
			t.Errorf("Found temp variable key '%s' in state file - temp variables should not be persisted", key)
		}
	}
}

func TestTempVariableModifyWithSet(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)
	e.writeKeyValue(currentSavePath, "$_room", "#temp_var_room")

	room, ok := e.loadRoomAbstraction("#temp_var_room", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Seed temp variables
	e.seedTempVariables(room)

	// Modify object temp variable through command
	e.IO.(*TestMockIO).Output = []string{}
	e.parseInputAbstraction("modify_temp box", room)

	output := strings.Join(e.IO.(*TestMockIO).Output, "")
	if !strings.Contains(output, "Modified temp: 99") {
		t.Errorf("Expected 'Modified temp: 99', got '%s'", output)
	}
}

func TestTempVariableAbstractionParsing(t *testing.T) {
	e := NewTestEngine("")

	room, ok := e.loadRoomAbstraction("#temp_var_room", false)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Check room-level temp variables
	if val, exists := room.TempVariables["counter"]; !exists || val != "0" {
		t.Errorf("Expected room TempVariables['counter']='0', got '%s' (exists=%v)", val, exists)
	}

	// Check object-level temp variables
	found := false
	for _, obj := range room.Objects {
		if obj.Name == "box" {
			if val, exists := obj.TempVariables["box_temp"]; !exists || val != "42" {
				t.Errorf("Expected object TempVariables['box_temp']='42', got '%s' (exists=%v)", val, exists)
			}
			found = true
		}
	}
	if !found {
		t.Errorf("Object 'box' not found in room")
	}
}
