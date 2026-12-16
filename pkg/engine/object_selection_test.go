package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestObjectParsing(t *testing.T) {
	e := NewTestEngine("")

	// Define room content with various object syntaxes
	roomContent := `
@red_key
! look
: print red key

@key, blue
! look
: print blue key

@old_rusty_key, very large
! look
: print rusty key
`

	room, ok := e.loadFileAbstraction(roomContent, "test_room", false)
	if !ok {
		t.Fatalf("Failed to parse room content")
	}

	if len(room.Objects) != 3 {
		t.Fatalf("Expected 3 objects, got %d", len(room.Objects))
	}

	// 1. @red_key
	// Expected: Name="red_key", Names=["red", "key"], OptionalNames=[]
	obj1 := room.Objects[0]
	if obj1.Name != "red_key" {
		t.Errorf("Obj1: Expected Name 'red_key', got '%s'", obj1.Name)
	}
	expectedNames1 := []string{"red", "key"}
	if !reflect.DeepEqual(obj1.Names, expectedNames1) {
		t.Errorf("Obj1: Expected Names %v, got %v", expectedNames1, obj1.Names)
	}
	if len(obj1.OptionalNames) != 0 {
		t.Errorf("Obj1: Expected 0 OptionalNames, got %v", obj1.OptionalNames)
	}

	// 2. @key, blue
	// Expected: Name="key" (because first token "key," trimmed), Names=["key"], OptionalNames=["blue"]
	obj2 := room.Objects[1]
	if obj2.Name != "key" {
		t.Errorf("Obj2: Expected Name 'key', got '%s'", obj2.Name)
	}
	expectedNames2 := []string{"key"}
	if !reflect.DeepEqual(obj2.Names, expectedNames2) {
		t.Errorf("Obj2: Expected Names %v, got %v", expectedNames2, obj2.Names)
	}
	expectedOptional2 := []string{"blue"}
	if !reflect.DeepEqual(obj2.OptionalNames, expectedOptional2) {
		t.Errorf("Obj2: Expected OptionalNames %v, got %v", expectedOptional2, obj2.OptionalNames)
	}

	// 3. @old_rusty_key, very large
	// Expected: Name="old_rusty_key", Names=["old", "rusty", "key"], OptionalNames=["very", "large"]
	obj3 := room.Objects[2]
	if obj3.Name != "old_rusty_key" {
		t.Errorf("Obj3: Expected Name 'old_rusty_key', got '%s'", obj3.Name)
	}
	expectedNames3 := []string{"old", "rusty", "key"}
	if !reflect.DeepEqual(obj3.Names, expectedNames3) {
		t.Errorf("Obj3: Expected Names %v, got %v", expectedNames3, obj3.Names)
	}
	expectedOptional3 := []string{"very", "large"}
	if !reflect.DeepEqual(obj3.OptionalNames, expectedOptional3) {
		t.Errorf("Obj3: Expected OptionalNames %v, got %v", expectedOptional3, obj3.OptionalNames)
	}
}

func TestObjectMatching(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// Define room content
	// We use "look" command which prints to verification
	roomContent := `
@red_key
	! look
		It is a red key.

@key, blue
	! look
		It is a blue key.

@rusty_sword
	! look
		It is a rusty sword.
`
	// Write room content to file because parser abstraction uses getRoom/readFile
	roomFileName := "matching_test_room.if"
	roomPath := filepath.Join(e.getRoomsPath(), roomFileName)
	// Ensure directory exists (NewTestEngine should have created it but to be safe)
	os.MkdirAll(filepath.Dir(roomPath), 0755)

	if err := os.WriteFile(roomPath, []byte(roomContent), 0644); err != nil {
		t.Fatalf("Failed to write test room file: %v", err)
	}
	defer os.Remove(roomPath)

	e.IO.Printf("DEBUG: Room content loaded: '%s'\n", roomContent)
	room, ok := e.loadFileAbstraction(roomContent, "#matching_test_room", true)
	if !ok {
		t.Fatalf("Failed to parse room content")
	}
	if len(room.Objects) == 0 {
		t.Fatalf("Loaded 0 objects from content: '%s'", roomContent)
	}

	// Helper to check match
	checkMatch := func(input string, expectedOutput string) {
		e.IO.(*TestMockIO).Output = []string{} // Reset output
		e.parseInputAbstraction(input, room)

		fullOutput := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(fullOutput, expectedOutput) {
			t.Errorf("Input '%s': Expected output '%s' in results. Got:\n%s", input, expectedOutput, fullOutput)
		}
	}

	// 1. Exact match for multi-word mandatory
	// @red_key needs "red" and "key"
	checkMatch("look red key", "It is a red key.")
	checkMatch("look key red", "It is a red key.") // Order shouldn't matter for mandatory? matchCommand logic handles this?

	// 2. Partial match failure for multi-word mandatory
	// "look key" should NOT match @red_key
	// But it SHOULD match @key, blue (because mandatory "key" is present)
	checkMatch("look key", "It is a blue key.")

	// 3. Optional word Match
	// "look blue key" matches @key, blue with higher score
	checkMatch("look blue key", "It is a blue key.")

	// 4. Underscore handling
	// @rusty_sword -> needs "rusty" and "sword"
	checkMatch("look rusty sword", "It is a rusty sword.")
}

func TestUserReportedReproduction(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// Exact content from user report
	roomContent := `
@ yellow_key
	! test
		Yellow key

@ key, red
	! test
		Red key

@ key, blue
	! test
		Blue key

@ key
	! test
		Key without color
`
	// Write room content to file
	roomFileName := "reproduction_test_room.if"
	roomPath := filepath.Join(e.getGameFolderPath(), "rooms", roomFileName)
	if err := os.MkdirAll(filepath.Dir(roomPath), 0755); err != nil {
		t.Fatalf("Failed to create room dir: %v", err)
	}
	if err := os.WriteFile(roomPath, []byte(roomContent), 0644); err != nil {
		t.Fatalf("Failed to write room file: %v", err)
	}
	defer os.Remove(roomPath)

	room, ok := e.loadFileAbstraction(roomContent, "#reproduction_test_room", true)
	if !ok {
		t.Fatalf("Failed to parse room content")
	}
	if len(room.Objects) == 0 {
		t.Fatalf("Loaded 0 objects from content: '%s'", roomContent)
	}

	// Helper to check match
	checkMatch := func(input string, expectedOutput string) {
		e.IO.(*TestMockIO).Output = []string{} // Reset output
		e.parseInputAbstraction(input, room)

		fullOutput := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(fullOutput, expectedOutput) {
			t.Errorf("Input '%s': Expected output '%s' in results. Got:\n%s", input, expectedOutput, fullOutput)
		}
	}

	checkMatch("yellow key test", "Yellow key")
	checkMatch("red key test", "Red key")
	checkMatch("blue key test", "Blue key")

	// User reported these failing in CLI (matching "Key without color" instead)
	checkMatch("key red test", "Red key")
	checkMatch("key blue test", "Blue key")

	checkMatch("key test", "Key without color")
}

func TestSyntaxRobustness(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// Content with attached @
	roomContent := `
@key
	! look
		Keys without space
`
	// reuse file name pattern
	roomFileName := "syntax_test_room.if"
	roomPath := filepath.Join(e.getGameFolderPath(), "rooms", roomFileName)
	if err := os.MkdirAll(filepath.Dir(roomPath), 0755); err != nil {
		t.Fatalf("Failed to create dir")
	}
	os.WriteFile(roomPath, []byte(roomContent), 0644)
	defer os.Remove(roomPath)

	room, ok := e.loadFileAbstraction(roomContent, "#syntax_test_room", true)
	if !ok {
		t.Fatalf("Failed to parse")
	}

	if len(room.Objects) == 0 {
		t.Fatalf("Loaded 0 objects")
	}

	checkMatch := func(input string, expectedOutput string) {
		e.IO.(*TestMockIO).Output = []string{}
		e.parseInputAbstraction(input, room)
		fullOutput := strings.Join(e.IO.(*TestMockIO).Output, "")
		if !strings.Contains(fullOutput, expectedOutput) {
			t.Errorf("Input '%s': Expected '%s'. Got:\n%s", input, expectedOutput, fullOutput)
		}
	}

	checkMatch("look key", "Keys without space")
}
