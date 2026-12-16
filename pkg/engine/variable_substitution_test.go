package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVariableSubstitutionInDescription(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// 1. Setup Global Object with Variable
	objectsDir := filepath.Join(e.getGameFolderPath(), "objects")
	os.MkdirAll(objectsDir, 0755)

	coinPath := filepath.Join(objectsDir, "Coin.if")
	coinContent := `@ Coin
	You have $_amount coins.
`
	if err := os.WriteFile(coinPath, []byte(coinContent), 0644); err != nil {
		t.Fatalf("Failed to write coin file: %v", err)
	}
	defer os.Remove(coinPath)

	// 2. Setup Room
	roomName := "var_sub_room"
	roomPath := filepath.Join(e.getRoomsPath(), roomName+".if")
	roomContent := "Empty room.\n"
	if err := os.WriteFile(roomPath, []byte(roomContent), 0644); err != nil {
		t.Fatalf("Failed to write room file: %v", err)
	}
	defer os.Remove(roomPath)

	// 3. Setup State
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	e.writeKeyValue(statePath, "$_room", "#"+roomName)
	// Player has 5 coins
	e.writeKeyValue(statePath, "@Coin$_location", "_inventory")
	e.writeKeyValue(statePath, "@Coin$_amount", "5")

	// Load room
	e.SetScriptContext("#"+roomName, "")
	room, ok := e.loadRoomAbstraction("#"+roomName, true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// 4. Action: "Coin"
	e.IO.(*TestMockIO).Output = []string{}
	e.parseInputAbstraction("Coin", room)

	// 5. Assert
	output := strings.Join(e.IO.(*TestMockIO).Output, "")
	expected := "You have 5 coins."

	if !strings.Contains(output, expected) {
		t.Errorf("Expected output containing '%s', got: '%s'", expected, output)
	}
}
