package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlobalObjectLookup(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// 1. Setup Global Object
	objectsDir := filepath.Join(e.getGameFolderPath(), "objects")
	os.MkdirAll(objectsDir, 0755)

	globalObjPath := filepath.Join(objectsDir, "GlobalApple.if")
	globalObjContent := `@ GlobalApple
	This is a global apple.
`
	if err := os.WriteFile(globalObjPath, []byte(globalObjContent), 0644); err != nil {
		t.Fatalf("Failed to write global object file: %v", err)
	}
	defer os.Remove(globalObjPath)

	// 2. Setup Room (Empty, no objects)
	roomName := "empty_lookup_room"
	roomPath := filepath.Join(e.getRoomsPath(), roomName+".if")
	roomContent := "This room is empty.\n"
	if err := os.WriteFile(roomPath, []byte(roomContent), 0644); err != nil {
		t.Fatalf("Failed to write room file: %v", err)
	}
	defer os.Remove(roomPath)

	// 3. Setup State: Player has GlobalApple
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	e.writeKeyValue(statePath, "$_room", "#"+roomName)
	// Add GlobalApple to inventory
	// Key: @GlobalApple$_location = _inventory
	e.writeKeyValue(statePath, "@GlobalApple$_location", "_inventory")
	e.writeKeyValue(statePath, "@GlobalApple$_amount", "1")

	// Load the room
	e.SetScriptContext("#"+roomName, "")
	room, ok := e.loadRoomAbstraction("#"+roomName, true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// 4. Action: "GlobalApple" (should print description)
	// Reset output
	e.IO.(*TestMockIO).Output = []string{}

	// Parse input "GlobalApple"
	// parseInputAbstraction should detect keys, find it in inventory,
	// call getObject to get description, and print it.
	e.parseInputAbstraction("GlobalApple", room)

	// 5. Assert: Description is printed
	output := strings.Join(e.IO.(*TestMockIO).Output, "")
	expected := "This is a global apple."
	if !strings.Contains(output, expected) {
		t.Errorf("Expected description '%s', got: '%s'", expected, output)
	}
}
