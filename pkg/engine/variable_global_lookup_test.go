package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlobalVariableBubbleUp(t *testing.T) {
	// 1. Setup Temporary Game Directory
	tempDir, err := os.MkdirTemp("", "if_repro_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir) // Clean up

	// Create subdirectories
	if err := os.Mkdir(filepath.Join(tempDir, "rooms"), 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}

	// 2. Create variables.if with a global variable
	varsContent := `$ test "GLOBAL_VALUE"`
	if err := os.WriteFile(filepath.Join(tempDir, "variables.if"), []byte(varsContent), 0644); err != nil {
		t.Fatalf("Failed to write variables.if: %v", err)
	}

	// 3. Create a room that uses the global variable
	roomContent := `repro_room
	print $test
`
	if err := os.WriteFile(filepath.Join(tempDir, "rooms", "repro_room.if"), []byte(roomContent), 0644); err != nil {
		t.Fatalf("Failed to write repro_room.if: %v", err)
	}

	// 4. Initialize Engine pointing to temp dir
	e := NewTestEngine("") // Use existing helper but override paths

	// Override paths to point to our temp dir
	e.BasePath = tempDir
	e.GameDir = "."
	// Update GameFS with new path
	e.GameFS, _ = NewDataFS(e.getGameFolderPath())

	// 5. Run the test
	// Initialize MockIO to capture output
	e.IO = NewTestMockIO("")

	// Load the room (optional, but ensures it exists)
	// Note: loading the room interprets it.
	// _, ok := e.loadRoomAbstraction("#repro_room", true)
	// if !ok {
	// 	t.Fatalf("Failed to load repro_room")
	// }

	// Set context to the room
	e.SetScriptContext("#repro_room", "")

	// Execute 'print $test'
	e.interpret("print $test")

	output := strings.Join(e.IO.(*TestMockIO).Output, "")
	if !strings.Contains(output, "GLOBAL_VALUE") {
		t.Errorf("Expected output to contain 'GLOBAL_VALUE', but got: '%s'", output)
	}

	// Also check if it bubbled up an error
	if strings.Contains(output, "ERROR") {
		t.Errorf("Output contains ERROR: %s", output)
	}
}
