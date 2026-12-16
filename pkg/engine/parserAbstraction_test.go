package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseInputAbs tests the parseInputAbs function.
// It sets up a test environment, loads a room, and then calls parseInputAbs with a sample command.
func TestParseInputAbs(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// Use parser_abs_testroom.if (created in data_test/rooms)
	// Content: @ object1, ! use, : take object1
	// And Global commands (commands.if) has global_command, alias has use/u.

	// Setup state
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	e.writeKeyValue(statePath, "$_room", "#parser_abs_testroom")
	e.SetScriptContext("#parser_abs_testroom", "")

	room, ok := e.loadRoomAbstraction("#parser_abs_testroom", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Just checking it doesn't panic
	e.parseInputAbstraction("use object1", room)
}

func TestParseInputAbs_ObjectBlocksGlobalCommand(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// Use parser_abs_testroom_2.if
	// Content: @ box, ! look

	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	e.writeKeyValue(statePath, "$_room", "#parser_abs_testroom_2")
	e.SetScriptContext("#parser_abs_testroom_2", "")

	room, ok := e.loadRoomAbstraction("#parser_abs_testroom_2", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	// Capture output via mockIO
	// e.IO.(*TestMockIO).Output = []string{} // Reset if needed (NewTestEngine is fresh)

	e.parseInputAbstraction("look box", room)

	// In the original test, it expected NO output:
	// "look box" -> Matches object "box".
	// Object box has no "! look box" command.
	// But room has "! look".
	// Since "look box" is specific, it matching "box" object prevents "look" (room) from firing?
	// Or maybe it does fire room command if object command not found?
	// Original test asserted output == "".

	output := strings.Join(e.IO.(*TestMockIO).Output, "")
	if output != "" {
		t.Errorf("Expected no output, but got: %s", output)
	}
}

func TestParseInputAbs_DoubleUsage(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	// Use parser_abs_double.if
	// Content: @ testobj, ! double double, : print matched

	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	e.writeKeyValue(statePath, "$_room", "#parser_abs_double")

	e.SetScriptContext("#parser_abs_double", "")

	room, ok := e.loadRoomAbstraction("#parser_abs_double", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	roomData, err := os.ReadFile(filepath.Join(e.getGameFolderPath(), "rooms", "parser_abs_double.if"))
	if err != nil {
		t.Fatalf("Failed to read room file: %v", err)
	}

	// Input "double" should NOT match "! double double"
	matches := e.parseInputAbstractionObject([]string{"double"}, string(roomData), room.Objects[0], room.Name, 0)
	if len(matches) > 0 {
		t.Errorf("Expected no matches for input 'double' against command 'double double', but got %d matches", len(matches))
	}

	// Input "double double" SHOULD match
	matches = e.parseInputAbstractionObject([]string{"double", "double"}, string(roomData), room.Objects[0], room.Name, 0)
	if len(matches) == 0 {
		t.Errorf("Expected matches for input 'double double' against command 'double double', but got none")
	}
}

// TestParseInputAbs_WordConsumedOnceAcrossObjectAndCommand is the "parrot
// problem": the word that matched the object ("polly") is spent, so a topic
// handler "! ask polly" must not fire for "ask polly about banana" — it
// needs the word typed twice ("ask polly about polly").
func TestParseInputAbs_WordConsumedOnceAcrossObjectAndCommand(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()
	e.RegisterInputCommands()

	roomPath := filepath.Join(e.getGameFolderPath(), "rooms", "parser_abs_parrot.if")
	roomContent := "@ polly\n    ! ask polly\n        POLLY_TOPIC\n    ! ask banana\n        BANANA_TOPIC\n"
	if err := os.WriteFile(roomPath, []byte(roomContent), 0o644); err != nil {
		t.Fatalf("Failed to write room file: %v", err)
	}
	defer os.Remove(roomPath)

	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)
	e.writeKeyValue(statePath, "$_room", "#parser_abs_parrot")
	e.SetScriptContext("#parser_abs_parrot", "")

	room, ok := e.loadRoomAbstraction("#parser_abs_parrot", true)
	if !ok {
		t.Fatalf("Failed to load room abstraction")
	}

	run := func(input string) string {
		e.IO.(*TestMockIO).Output = []string{}
		e.parseInputAbstraction(input, room)
		return strings.Join(e.IO.(*TestMockIO).Output, "")
	}

	if out := run("ask polly about banana"); !strings.Contains(out, "BANANA_TOPIC") || strings.Contains(out, "POLLY_TOPIC") {
		t.Errorf("ask polly about banana: expected BANANA_TOPIC only, got: %q", out)
	}
	if out := run("ask polly about polly"); !strings.Contains(out, "POLLY_TOPIC") {
		t.Errorf("ask polly about polly: expected POLLY_TOPIC, got: %q", out)
	}
}
