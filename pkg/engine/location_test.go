package engine

import (
	"os"
	"testing"
)

func TestTakeDropLocation(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords() // Ensure words (take, drop) are registered?
	// The test manually simulates take/drop via updateInventory, so maybe words aren't strictly needed
	// unless we call executeScriptWord.

	// Setup state - use e.getCurrentFilePath()
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	// Set valid room context for the test
	roomName := "testroom"
	e.SetCurrentRoomName("#" + roomName)
	e.writeKeyValue(statePath, "$_room", e.CurrentRoomName())

	// Helper to read state
	readState := func(key string) string {
		val, ok := e.readKeyValue(statePath, key)
		if !ok {
			return ""
		}
		return val
	}

	// 1. Simulate "take local_item"
	// We need to set context manually as we are not running the full interpreter loop
	e.SetScriptContext("#"+roomName, "")
	e.SetCommandVariables(nil)

	e.stackPush("@local_item")
	// Execute take logic directly via word handler if possible or updateInventory
	e.updateInventory("@local_item", 1) // Simulating "take @local_item" which calls updateInventory(..., 1)

	// Verify inventory (via state.if)
	// Key: #testroom@local_item$_amount
	// Location: #testroom@local_item$_location
	// statePath is already declared above, so we don't redeclare it.
	amtKey := "#testroom@local_item$_amount"
	locKey := "#testroom@local_item$_location"

	// writeKeyValue (called by updateInventory) might fail if CurrentRoom is not set or file logic is wrong.
	// NewTestEngine uses data_test.

	amtVal := readState(amtKey)
	if amtVal != "1" {
		t.Errorf("Expected inventory amount %s to be '1', got '%s'", amtKey, amtVal)
	}

	locVal := readState(locKey)
	if locVal != "_inventory" {
		t.Errorf("Expected location %s to be '_inventory', got '%s'", locKey, locVal)
	}

	// Verify playerHas
	if !e.playerHas("@local_item") {
		t.Errorf("Expected playerHas('@local_item') to be true")
	}

	// 2. Simulate "drop local_item"
	// Setup stack for drop
	// drop command in words.go pops stack, updates inventory -1, calls updateObjectLocation

	// Manually simulating 'drop' behavior
	e.updateInventory("@local_item", -1)
	// Drop command logic from words.go:
	// currentRoomName is stored in e.CurrentRoomName
	targetLocation := "#" + extractRoomName(e.CurrentRoomName())
	e.updateObjectLocation("@local_item", targetLocation)

	// Verify inventory amount is 0
	amtVal = readState(amtKey)
	if amtVal != "0" {
		t.Errorf("Expected inventory amount to be '0', got '%s'", amtVal)
	}

	// Verify location variable updated to room
	locVal = readState(locKey)
	if locVal != "#testroom" {
		t.Errorf("Expected location %s to be '#testroom', got '%s'", locKey, locVal)
	}

	// 3. Test Interaction Check Logic

	// Case A: Object is in room (loc=#testroom). Interaction Allowed.

	// logic: set #testroom@local_item$_location = #otherroom
	e.writeKeyValue(statePath, locKey, "#otherroom")
	// 4. Test Global Object interaction
	// key.if is in data_test/objects/key.if

	// Take global key
	e.updateInventory("@key", 1) // should set @key$_location = _inventory

	// Verify global location variable
	globalLocKey := "@key$_location"
	globalAmtKey := "@key$_amount"

	locVal = readState(globalLocKey)
	if locVal != "_inventory" {
		t.Errorf("Expected global location %s to be '_inventory', got '%s'", globalLocKey, locVal)
	}
	amtVal = readState(globalAmtKey)
	if amtVal != "1" {
		t.Errorf("Expected global amount %s to be '1', got '%s'", globalAmtKey, amtVal)
	}

	// Drop global key
	e.updateInventory("@key", -1)
	// target location should be #testroom
	targetLocation = "#testroom"
	e.updateObjectLocation("@key", targetLocation) // simulating drop logic

	locVal = readState(globalLocKey)
	if locVal != "#testroom" {
		t.Errorf("Expected global location %s to be '#testroom', got '%s'", globalLocKey, locVal)
	}
	amtVal = readState(globalAmtKey)
	if amtVal != "0" {
		t.Errorf("Expected global amount %s to be '0', got '%s'", globalAmtKey, amtVal)
	}
}
