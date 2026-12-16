package engine

import (
	"os"
	"strings"
	"testing"
)

func TestVariableResolution(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords() // Register words so tests can use print, etc.

	// Setup state
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	// Create current save file (NewTestEngine points to data_test, but we need _current.if)
	// writeKeyValue creates it.
	e.writeKeyValue(statePath, "$_room", "#resolution_room")

	// Load room
	roomName := "#resolution_room"
	room, ok := e.loadRoomAbstraction(roomName, true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Helper to run command and check output
	runAndCheck := func(cmd, expected string) {
		e.IO.(*TestMockIO).Output = []string{} // Reset output
		e.parseInputAbstraction(cmd, room)

		output := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(output, expected) {
			t.Errorf("Command '%s': Expected output containing '%s', got '%s'", cmd, expected, output)
		}
	}

	// 1. Bubble Up Test
	// Inside Object, $test should be object_local_value
	runAndCheck("check_bubble Box", "object_local_value")

	// Inside Room, $test should be room_value
	runAndCheck("check_room_bubble", "room_value")

	// 2. Explicit Global Test
	// Inside Object, $$test should be global_value
	runAndCheck("check_global_explicit Box", "global_value")

	// 3. Explicit Room Test
	// Inside Object, #resolution_room$test should be room_value
	runAndCheck("check_room_explicit_from_obj Box", "room_value")

	// 4. Object Lookup Test - Bubble Up (@object$var)
	// Local object lookup from room level
	runAndCheck("check_obj_lookup_local", "object_local_value")

	// Global object lookup (GlobalBox not in room, only in objects folder)
	runAndCheck("check_global_obj_lookup Box", "object_global_value")

	// Local object bubble up from inside object (Box exists locally in room)
	runAndCheck("check_local_obj_bubble Box", "object_local_value")

	// 5. Explicit Global Object Lookup Test (@@object$var)
	// Explicit global object lookup (GlobalBox)
	runAndCheck("check_explicit_global_obj_lookup Box", "object_global_value")

	// Explicit global from room level
	runAndCheck("check_explicit_global_from_room", "object_global_value")

	// Critical test: @@Box$test should return global box value even though local Box exists
	runAndCheck("check_explicit_global_obj_when_local_exists Box", "box_global_value")
}
