package engine

import (
	"os"
	"strings"
	"testing"
)

func TestGetRoom(t *testing.T) {
	e := NewTestEngine("")

	roomData, ok := e.getRoom("#room1")
	if !ok || roomData == "" {
		t.Errorf("getRoom failed")
	}
}

func TestGetCurrentRoom(t *testing.T) {
	e := NewTestEngine("")

	// Set state to testroom
	// We use e.getCurrentFilePath() which defaults to <game>/save/data/_current.if (since currentUser is empty)
	// We need to ensure directory exists? NewEngine doesn't create save dir. e.writeKeyValue does via createIfNotExists.
	// But createIfNotExists uses os.Stat.
	// Since we are using real FS, and mud_test/save/data might not exist if empty.
	// e.writeKeyValue calls createIfNotExists which creates dir.
	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath) // Cleanup

	e.writeKeyValue(currentSavePath, "$_room", "#testroom")

	// Ensure testroom.if exists where expected (we created it in setup)

	roomData, ok := e.getCurrentRoom()
	if !ok || roomData == "" {
		t.Errorf("getCurrentRoom failed")
	}
}

func TestIdentifierExists(t *testing.T) {
	// Use existing room1.if in data_test/rooms
	roomPath := "../../data_test/rooms/room1.if"

	// We need a file that HAS an object. room1.if created via command "echo @ room1 \n : print hello"
	// does NOT have an object definition "@ object". It defines the room "@ room1".
	// identifierExists(file, objectIdentifier, objectName)
	// If checking for room itself? identifier is "@". name is "room1".

	roomData, err := os.ReadFile(roomPath)
	if err != nil {
		t.Fatalf("Failed to read room1.if: %v", err)
	}

	// Check for room1
	if !identifierExists(string(roomData), "@", "room1") {
		t.Errorf("identifierExists failed for room1")
	}
}

func TestRoomNameToRoomPath(t *testing.T) {
	e := NewTestEngine("")
	// e.GameDir is "data_test/mud_test" (from NewTestEngine)

	tests := []struct {
		input          string
		expectedSuffix string
	}{
		// Expected path: <base>/data_test/rooms/test.if
		{"#test", "data_test/rooms/test.if"},
		{"#subdir/test", "data_test/rooms/subdir/test.if"},
	}

	for _, tt := range tests {
		result := e.roomNameToRoomPath(tt.input)
		// result is absolute path usually. Check suffix.
		if !strings.HasSuffix(result, tt.expectedSuffix) {
			t.Errorf("roomNameToRoomPath(%s) = %s; expected suffix %s", tt.input, result, tt.expectedSuffix)
		}
	}
}
