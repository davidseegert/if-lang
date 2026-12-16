package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type MockMudManager struct {
	BroadcastCalls []string // Stores "room:msg"
	Players        []string
}

func (m *MockMudManager) Broadcast(roomName, message string) {
	m.BroadcastCalls = append(m.BroadcastCalls, fmt.Sprintf("%s:%s", roomName, message))
}

func (m *MockMudManager) GetPlayersInRoom(roomName string) []string {
	return m.Players
}

func (m *MockMudManager) GetAllOnlineUsers() []string {
	return m.Players
}

func (m *MockMudManager) SendToUser(username, message string) {
	// For testing, just append to BroadcastCalls with a specific prefix
	m.BroadcastCalls = append(m.BroadcastCalls, fmt.Sprintf("PRIVATE:%s:%s", username, message))
}

func (m *MockMudManager) LockFile(filePath string) func() {
	return func() {}
}

func (m *MockMudManager) ReadUserKeyValue(username, filePath, key string) (string, bool, error) {
	return "", false, fmt.Errorf("session not found")
}

func (m *MockMudManager) WriteUserKeyValue(username, filePath, key, value string) error {
	return fmt.Errorf("session not found")
}

func (m *MockMudManager) DeleteUserKeyValue(username, filePath, key string) error {
	return fmt.Errorf("session not found")
}

func TestMudCommands(t *testing.T) {
	// Use the dedicated test game directory
	// Assume we are running from pkg/engine, so go up two levels to find data_test
	// Or just use absolute path logic if we can find project root.
	// But tests run in the package dir.
	// We need to construct path to data_test/mud_test relative to pkg/engine.
	// ../../data_test/mud_test
	gameDir := "../../data_test"

	// Ensure cleanup of user files created during test
	defer func() {
		os.Remove(filepath.Join(gameDir, "save", "activeUser.if"))
		os.Remove(filepath.Join(gameDir, "save", "offlineUser.if"))
	}()

	mockIO := NewTestMockIO("")
	mockMud := &MockMudManager{
		Players: []string{"activeUser", "otherUser"},
	}

	// Create engine with MudMode=true and MockMudManager
	e, err := NewEngine(mockIO, gameDir, false, true, mockMud)
	if err != nil {
		t.Fatalf("Failed to create engine: %v", err)
	}

	absGameDir, _ := filepath.Abs(gameDir)
	// BasePath logic:
	// gameDir = ../../data_test
	// Abs(gameDir) = <root>/data_test
	// BasePath should be <root> so that GameDir "data_test" resolves to <root>/data_test
	e.BasePath = filepath.Dir(absGameDir)
	e.GameDir = "data_test"
	e.GameFS, _ = NewDataFS(e.getGameFolderPath())

	e.RegisterWords()
	e.RegisterMudCommands()
	e.loadAndSetLanguage("en")

	// Setup state
	e.SetCurrentUser("activeUser")
	e.SetCurrentRoomName("#_main") // Matches _main.if in data_test/rooms

	t.Run("Say Command", func(t *testing.T) {
		mockMud.BroadcastCalls = []string{} // Reset
		e.stackPushString("Hello World")

		handler, ok := e.Words["mud_say"]
		if !ok {
			t.Fatalf("say command not registered")
		}
		handler(e)

		if len(mockMud.BroadcastCalls) != 1 {
			t.Errorf("Expected 1 broadcast, got %d", len(mockMud.BroadcastCalls))
		}
		expected := "#_main:activeUser says: Hello World"
		if len(mockMud.BroadcastCalls) > 0 && mockMud.BroadcastCalls[0] != expected {
			t.Errorf("Expected broadcast '%s', got '%s'", expected, mockMud.BroadcastCalls[0])
		}
	})

	t.Run("Online Command", func(t *testing.T) {
		handler, ok := e.Words["mud_online"]
		if !ok {
			t.Fatalf("online command not registered")
		}
		handler(e)

		// Check output
		found := false
		for _, line := range mockIO.Output {
			if line == "Online users: activeUser, otherUser\n" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected user list in output. Got: %v", mockIO.Output)
		}
	})

	t.Run("Apostrophe Command (Do)", func(t *testing.T) {
		mockMud.BroadcastCalls = []string{} // Reset
		e.stackPushString("dances")

		handler, ok := e.Words["mud_emote"]
		if !ok {
			t.Fatalf("' command not registered")
		}
		handler(e)

		expected := "#_main:activeUser dances"
		if len(mockMud.BroadcastCalls) > 0 && mockMud.BroadcastCalls[0] != expected {
			t.Errorf("Expected broadcast '%s', got '%s'", expected, mockMud.BroadcastCalls[0])
		}
	})

	t.Run("Give Command (Offline User)", func(t *testing.T) {
		handler, ok := e.Words["mud_give"]
		if !ok {
			t.Fatalf("give command not registered")
		}

		// Setup inventory for activeUser
		e.writeKeyValue(e.getCurrentFilePath(), "@apple$_amount", "1")
		e.writeKeyValue(e.getCurrentFilePath(), "@apple$_location", "_inventory")

		// Push arguments: give offlineUser @apple 1
		e.stackPushInteger(1) // amount
		e.stackPush("@apple")
		e.stackPushString("offlineUser")

		// Clear output
		mockIO.Output = []string{}

		handler(e)

		// Expect failure because user not in room
		found := false
		for _, line := range mockIO.Output {
			if line == "User offlineUser is not here.\n" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected 'not here' message for offline user. Got: %v", mockIO.Output)
		}
	})

	t.Run("Give Command (With Amount)", func(t *testing.T) {
		handler, ok := e.Words["mud_give"]
		if !ok {
			t.Fatalf("give command not registered")
		}

		// Setup activeUser inventory: 5 coins
		e.writeKeyValue(e.getCurrentFilePath(), "@coin$_amount", "5")
		e.writeKeyValue(e.getCurrentFilePath(), "@coin$_location", "_inventory")

		// Setup otherUser file
		otherUserPath := filepath.Join(e.getGameSaveFolderPath(), "otherUser.if")
		// Ensure clean start
		os.Remove(otherUserPath)
		// e.updateFileInventory creates file if needed (implicitly via writeKeyValue)

		// Push arguments: give otherUser @coin 2
		e.stackPushInteger(2)
		e.stackPush("@coin") // Push raw object reference, not string
		e.stackPushString("otherUser")

		mockIO.Output = []string{}
		mockMud.BroadcastCalls = []string{}

		handler(e)

		// Verify output
		expectedOutput := "You gave 2 @coin to otherUser.\n"
		if len(mockIO.Output) == 0 || mockIO.Output[len(mockIO.Output)-1] != expectedOutput {
			t.Errorf("Expected output '%s', got %v", expectedOutput, mockIO.Output)
		}

		// Verify broadcast
		expectedBroadcast := "#_main:activeUser gave 2 @coin to otherUser."
		if len(mockMud.BroadcastCalls) == 0 || mockMud.BroadcastCalls[len(mockMud.BroadcastCalls)-1] != expectedBroadcast {
			t.Errorf("Expected broadcast '%s', got %v", expectedBroadcast, mockMud.BroadcastCalls)
		}

		// Verify inventory of activeUser
		val, _ := e.readKeyValue(e.getCurrentFilePath(), "@coin$_amount")
		if val != "3" {
			t.Errorf("Expected activeUser to have 3 coins, got %s", val)
		}

		// Verify inventory of otherUser
		valOther, _ := e.readKeyValue(otherUserPath, "@coin$_amount")
		if valOther != "2" {
			t.Errorf("Expected otherUser to have 2 coins, got %s", valOther)
		}
	})

	t.Run("Goto Command Broadcasts", func(t *testing.T) {
		mockMud.BroadcastCalls = []string{} // Reset
		mockIO.Output = []string{}          // Reset

		// Existing room setup: _main.if exists.
		// We need another room to goto.
		// Create a temporary room file `room2.if` in `data_test/rooms`
		// e.getRoomsPath() = data_test/rooms
		roomsDir := e.getRoomsPath()
		room2Path := filepath.Join(roomsDir, "room2.if")
		_ = os.WriteFile(room2Path, []byte("This is room 2"), 0644)
		defer os.Remove(room2Path)

		// Push room argument
		e.stackPush("#room2")

		handler, ok := e.Words["goto"]
		if !ok {
			t.Fatalf("goto command not registered")
		}
		handler(e)

		// Verify Broadcasts
		// 1. Left room (current was #_main)
		// 2. Entered room (new is #room2)
		if len(mockMud.BroadcastCalls) != 2 {
			t.Errorf("Expected 2 broadcasts, got %d. Calls: %v", len(mockMud.BroadcastCalls), mockMud.BroadcastCalls)
		} else {
			expectedLeft := "#_main:activeUser left the room."
			expectedEntered := "#room2:activeUser entered the room."
			if mockMud.BroadcastCalls[0] != expectedLeft {
				t.Errorf("Expected first broadcast '%s', got '%s'", expectedLeft, mockMud.BroadcastCalls[0])
			}
			if mockMud.BroadcastCalls[1] != expectedEntered {
				t.Errorf("Expected second broadcast '%s', got '%s'", expectedEntered, mockMud.BroadcastCalls[1])
			}
		}

		// Verify `printUsersInRoom` output
		// mockMud.Players = ["activeUser", "otherUser"]
		// otherUser should be printed as being in the room
		found := false
		for _, line := range mockIO.Output {
			if strings.Contains(line, "otherUser is in the room.") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected 'otherUser is in the room.' in output. Got: %v", mockIO.Output)
		}
		if !found {
			t.Errorf("Expected 'otherUser is in the room.' in output. Got: %v", mockIO.Output)
		}
	})

	t.Run("Whisper Command", func(t *testing.T) {
		mockMud.BroadcastCalls = []string{} // Reset
		mockIO.Output = []string{}          // Reset

		// simulate @otherUser secret message
		// Parser pushes: message, username -> then calls whisper
		// Stack structure expected by whisper:
		// Top: targetUser
		// Bottom: message
		// Note my implementation: targetUser := e.stackPopString(), message := e.stackPopString()
		// So push order should be: Push(message), Push(targetUser) so Pop gives user then message.

		e.stackPushString("secret message") // Message
		e.stackPushString("otherUser")      // Target

		handler, ok := e.Words["mud_whisper"]
		if !ok {
			t.Fatalf("whisper command not registered")
		}
		handler(e)

		// Verify Sender Output
		expectedSender := "You whisper to otherUser: secret message\n"
		if len(mockIO.Output) == 0 || mockIO.Output[len(mockIO.Output)-1] != expectedSender {
			t.Errorf("Expected sender output '%s', got %v", expectedSender, mockIO.Output)
		}

		// Verify Receiver (MockMud BroadcastCalls with PRIVATE prefix)
		// activeUser whispers to otherUser
		expectedPrivate := "PRIVATE:otherUser:activeUser whispers: secret message"
		if len(mockMud.BroadcastCalls) != 1 || mockMud.BroadcastCalls[0] != expectedPrivate {
			t.Errorf("Expected private message '%s', got %v", expectedPrivate, mockMud.BroadcastCalls)
		}
	})
}
