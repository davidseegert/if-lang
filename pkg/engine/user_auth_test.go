package engine

import (
	"crypto/sha512"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUserAuth(t *testing.T) {
	// Setup temporary directory for tests
	tempDir, err := os.MkdirTemp("", "if_auth_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, "test_game", false, true, nil)
	if err != nil {
		t.Fatalf("Failed to create engine: %v", err)
	}
	e.BasePath = tempDir
	e.GameDir = "data_test_auth"
	// Update GameFS with new path
	e.GameFS, _ = NewDataFS(e.getGameFolderPath())

	// Manually ensure users directory exists because CreateUser might expect parent dirs?
	// Actually CreateUser calls MkdirAll.

	t.Run("HashPassword", func(t *testing.T) {
		pass := "mySecretPassword"
		hash := HashPassword(pass)

		// Setup expected manual calculation
		hasher := sha512.New()
		hasher.Write([]byte(pass + GlobalSalt))
		expected := hex.EncodeToString(hasher.Sum(nil))

		if hash != expected {
			t.Errorf("HashPassword mismatch. Got %s, want %s", hash, expected)
		}
	})

	t.Run("CreateUser and Authenticate", func(t *testing.T) {
		username := "testuser"
		password := "password123"
		passHash := HashPassword(password)

		// Create user
		err := e.CreateUser(username, passHash)
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		// Verify file exists and contains hash
		userFile := e.getUserFilePath(username)
		content, err := os.ReadFile(userFile)
		if err != nil {
			t.Fatalf("Failed to read user file: %v", err)
		}
		if string(content) != passHash {
			t.Errorf("User file content mismatch. Got %s, want %s", string(content), passHash)
		}

		// Authenticate Success
		if !e.AuthenticateUser(username, passHash) {
			t.Errorf("AuthenticateUser failed with correct hash")
		}

		// Authenticate Failure
		wrongHash := HashPassword("wrongpassword")
		if e.AuthenticateUser(username, wrongHash) {
			t.Errorf("AuthenticateUser succeeded with wrong hash")
		}
	})

	t.Run("ChangePassword", func(t *testing.T) {
		username := "changeuser"
		oldPass := "oldPass"
		newPass := "newPass"
		oldHash := HashPassword(oldPass)
		newHash := HashPassword(newPass)

		err := e.CreateUser(username, oldHash)
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		// Change password
		err = e.ChangePassword(username, oldHash, newHash)
		if err != nil {
			t.Fatalf("ChangePassword failed: %v", err)
		}

		// Verify new hash works
		if !e.AuthenticateUser(username, newHash) {
			t.Errorf("AuthenticateUser failed with new hash")
		}

		// Verify old hash fails
		if e.AuthenticateUser(username, oldHash) {
			t.Errorf("AuthenticateUser succeeded with old hash")
		}
	})

	t.Run("Password Prompt Hashes Directly", func(t *testing.T) {
		e.RegisterWords()
		inputPass := "secretInput"
		e.IO = NewTestMockIO("")
		e.interpret("> <password&pw> Password:\n: set $$pw_hash &pw")
		e.flowSignal = flowNone
		if !e.isPendingPassword() {
			t.Fatalf("Expected pending password wait")
		}
		e.RunTurn(inputPass)

		got, ok := e.getVariable("$$pw_hash")
		expectedHash := HashPassword(inputPass)
		if !ok || strings.Trim(got, `"`) != expectedHash {
			t.Errorf("password prompt result mismatch. Got %q, want %q", got, expectedHash)
		}
	})

	t.Run("Login Command Room Transition", func(t *testing.T) {
		e.RegisterWords()
		e.RegisterUserCommands()

		username := "transuser"
		password := "pass"
		passHash := HashPassword(password)
		if err := e.CreateUser(username, passHash); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		// Create _main.if for the test
		mainRoomPath := filepath.Join(e.BasePath, e.GameDir, "rooms", "_main.if")
		os.MkdirAll(filepath.Dir(mainRoomPath), 0755)
		os.WriteFile(mainRoomPath, []byte("Main Room Content"), 0644)
		defer os.Remove(mainRoomPath)

		// 1. Test Login - Default to #_main

		e.stackPushString(passHash) // Login expects hashed password (from input_password)
		e.stackPushString(username)

		if _, ok := e.Words["mud_login"]; !ok {
			t.Fatalf("Login command not registered")
		}

		e.Words["mud_login"](e) // Execute login

		if e.CurrentUser() != username {
			t.Errorf("Expected CurrentUser to be %s, got '%s'. Output: %v", username, e.CurrentUser(), mockIO.Output)
		}

		// Verify $_room is set to #_main in user file
		userStatePath := e.getCurrentFilePath()
		roomRef, ok := e.readKeyValue(userStatePath, "$_room")
		if !ok || roomRef != "#_main" {
			t.Errorf("Expected newly logged in user to be in #_main, got %s", roomRef)
		}

		// 2. Test Login - Restore saved room
		// Logout and manually set room to something else
		e.SetCurrentUser("") // Logout
		// Write a different room to user's save file manually
		e.SetCurrentUser(username) // Temporarily set so getCurrentFilePath works
		e.writeKeyValue(userStatePath, "$_room", "#test_room")
		e.SetCurrentUser("") // Reset

		// Setup mock room file for test_room
		testRoomPath := filepath.Join(e.BasePath, e.GameDir, "rooms", "test_room.if")
		os.MkdirAll(filepath.Dir(testRoomPath), 0755)
		os.WriteFile(testRoomPath, []byte("Test Room Content"), 0644)
		defer os.Remove(testRoomPath)

		// Login again
		e.stackPushString(passHash)
		e.stackPushString(username)
		e.Words["mud_login"](e)

		if e.CurrentUser() != username {
			t.Errorf("Expected CurrentUser to be %s, got %s", username, e.CurrentUser())
		}

		// Verify script context is set to #test_room
		if e.CurrentRoomName() != "#test_room" {
			t.Errorf("Expected context room to be #test_room, got %s", e.CurrentRoomName())
		}
	})
}
