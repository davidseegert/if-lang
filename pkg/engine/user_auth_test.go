package engine

import (
	"crypto/sha512"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

	t.Run("PBKDF2SHA256Vector", func(t *testing.T) {
		// RFC 7914 / common PBKDF2-HMAC-SHA256 test vector: password "password", salt "salt".
		got := hex.EncodeToString(pbkdf2SHA256([]byte("password"), []byte("salt"), 1, 32))
		want := "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"
		if got != want {
			t.Errorf("PBKDF2 vector mismatch: got %s, want %s", got, want)
		}
	})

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

		// Verify file exists and stores a salted PBKDF2 record, not the credential.
		userFile := e.getUserFilePath(username)
		content, err := os.ReadFile(userFile)
		if err != nil {
			t.Fatalf("Failed to read user file: %v", err)
		}
		rec, err := parseUserRecord(content)
		if err != nil {
			t.Fatalf("Failed to parse user record: %v", err)
		}
		if len(rec.salt) != userSaltBytes {
			t.Errorf("Expected %d-byte salt, got %d", userSaltBytes, len(rec.salt))
		}
		if rec.created == 0 {
			t.Errorf("Expected _created timestamp to be recorded")
		}
		if rec.name != username {
			t.Errorf("Expected _name %q, got %q", username, rec.name)
		}
		if strings.Contains(string(content), passHash) || strings.Contains(string(content), password) {
			t.Errorf("User file must not contain raw password or unsalted credential: %s", content)
		}
		if strings.Contains(string(content), "_kdf") || strings.Contains(string(content), "_iter") {
			t.Errorf("User record should not include _kdf/_iter fields: %s", content)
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

	t.Run("Lowercase Storage and Display Name", func(t *testing.T) {
		username := "AliceUser"
		credential := HashPassword("pw")
		if err := e.CreateUser(username, credential); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		canonicalPath := e.getUserFilePath("aliceuser")
		if filepath.Base(canonicalPath) != "aliceuser" {
			t.Fatalf("expected lowercase storage filename, got %s", canonicalPath)
		}
		if _, err := os.Stat(canonicalPath); err != nil {
			t.Fatalf("expected lowercase account file: %v", err)
		}
		raw, _ := os.ReadFile(canonicalPath)
		rec, err := parseUserRecord(raw)
		if err != nil {
			t.Fatalf("parse record: %v", err)
		}
		if rec.name != username {
			t.Fatalf("_name = %q, want %q", rec.name, username)
		}
		if !e.AuthenticateUser("ALICEUSER", credential) {
			t.Errorf("login should be case-insensitive")
		}
		if e.userExists("ALICEUSER") != true {
			t.Errorf("userExists should be case-insensitive")
		}
		e.SetCurrentUser("ALICEUSER")
		defer e.SetCurrentUser("")
		if e.CurrentUser() != "aliceuser" {
			t.Errorf("CurrentUser = %q, want lowercase canonical", e.CurrentUser())
		}
		if e.CurrentDisplayName() != "AliceUser" {
			t.Errorf("CurrentDisplayName = %q, want account _name", e.CurrentDisplayName())
		}
		if err := e.CreateUser("ALICEUSER", credential); err == nil {
			t.Errorf("duplicate username differing only by case should fail")
		}
	})

	t.Run("RenameUser", func(t *testing.T) {
		credential := HashPassword("pw")
		if err := e.CreateUser("BobUser", credential); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		oldSave := filepath.Join(e.getGameSaveFolderPath(), "bobuser.if")
		if err := e.Storage.Write(oldSave, []byte("state")); err != nil {
			t.Fatalf("write save: %v", err)
		}

		if err := e.RenameUser("BOBUSER", "CarolUser"); err != nil {
			t.Fatalf("RenameUser failed: %v", err)
		}
		if e.userExists("bobuser") {
			t.Errorf("old account should be removed")
		}
		if !e.userExists("caroluser") {
			t.Errorf("new lowercase account should exist")
		}
		raw, _ := os.ReadFile(e.getUserFilePath("caroluser"))
		rec, _ := parseUserRecord(raw)
		if rec.name != "CarolUser" {
			t.Errorf("renamed _name = %q, want CarolUser", rec.name)
		}
		if _, err := os.Stat(oldSave); !os.IsNotExist(err) {
			t.Errorf("old save file should be renamed")
		}
		newSave := filepath.Join(e.getGameSaveFolderPath(), "caroluser.if")
		if _, err := os.Stat(newSave); err != nil {
			t.Errorf("new save file missing: %v", err)
		}
		if !e.AuthenticateUser("CAROLUSER", credential) {
			t.Errorf("renamed user cannot authenticate")
		}

		// Case-only change updates _name without moving files.
		if err := e.RenameUser("caroluser", "CAROLUSER"); err != nil {
			t.Fatalf("case-only RenameUser failed: %v", err)
		}
		raw, _ = os.ReadFile(e.getUserFilePath("caroluser"))
		rec, _ = parseUserRecord(raw)
		if rec.name != "CAROLUSER" {
			t.Errorf("case-only rename _name = %q, want CAROLUSER", rec.name)
		}
		if err := e.CreateUser("DaveUser", credential); err != nil {
			t.Fatalf("CreateUser DaveUser failed: %v", err)
		}
		if err := e.RenameUser("caroluser", "DAVEUSER"); err == nil {
			t.Errorf("rename to existing user should fail")
		}
	})

	t.Run("Username Validation", func(t *testing.T) {
		credential := HashPassword("pw")
		if err := e.CreateUser("Alice_01-x.y", credential); err != nil {
			t.Fatalf("username with .-_ should be valid: %v", err)
		}
		if !e.userExists("ALICE_01-X.Y") {
			t.Errorf("username with .-_ should work case-insensitively")
		}
		if e.AuthenticateUser("alice_01-x.y", credential) != true {
			t.Errorf("login with .-_ username failed")
		}
		for _, bad := range []string{"ab", "abcdefghijklmnopqrstu", "bad name", "bad/name", "../etc", "bad\\name", "bad@name"} {
			if err := e.CreateUser(bad, credential); err == nil {
				t.Errorf("expected invalid username %q to be rejected", bad)
			}
		}
	})

	t.Run("Unique Salts Per User", func(t *testing.T) {
		credential := HashPassword("shared-password")
		if err := e.CreateUser("saltuser1", credential); err != nil {
			t.Fatalf("CreateUser saltuser1 failed: %v", err)
		}
		if err := e.CreateUser("saltuser2", credential); err != nil {
			t.Fatalf("CreateUser saltuser2 failed: %v", err)
		}
		raw1, _ := os.ReadFile(e.getUserFilePath("saltuser1"))
		raw2, _ := os.ReadFile(e.getUserFilePath("saltuser2"))
		rec1, err := parseUserRecord(raw1)
		if err != nil {
			t.Fatalf("parse saltuser1: %v", err)
		}
		rec2, err := parseUserRecord(raw2)
		if err != nil {
			t.Fatalf("parse saltuser2: %v", err)
		}
		if string(rec1.salt) == string(rec2.salt) {
			t.Fatalf("Expected unique salts for identical passwords")
		}
		if string(rec1.hash) == string(rec2.hash) {
			t.Fatalf("Expected different stored hashes for identical passwords with different salts")
		}
		if !e.AuthenticateUser("saltuser1", credential) || !e.AuthenticateUser("saltuser2", credential) {
			t.Fatalf("Salted users failed to authenticate")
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
		beforeRaw, _ := os.ReadFile(e.getUserFilePath(username))
		beforeRec, _ := parseUserRecord(beforeRaw)

		// Change password
		err = e.ChangePassword(username, oldHash, newHash)
		if err != nil {
			t.Fatalf("ChangePassword failed: %v", err)
		}
		afterRaw, _ := os.ReadFile(e.getUserFilePath(username))
		afterRec, _ := parseUserRecord(afterRaw)
		if string(beforeRec.salt) == string(afterRec.salt) {
			t.Errorf("Expected ChangePassword to rotate the salt")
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

	t.Run("Admin Reset Password", func(t *testing.T) {
		username := "resetuser"
		oldPass := "oldPassword"
		newPass := "newPassword"
		if err := e.CreateUser(username, HashPassword(oldPass)); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		// Lock the account first; admin reset must clear the lockout.
		for i := 0; i < maxFailedLoginAttempts; i++ {
			if e.AuthenticateUser(username, HashPassword("wrong")) {
				t.Fatalf("wrong password accepted")
			}
		}
		if e.AuthenticateUser(username, HashPassword(oldPass)) {
			t.Fatalf("expected account to be locked before reset")
		}
		beforeRaw, _ := os.ReadFile(e.getUserFilePath(username))
		beforeRec, _ := parseUserRecord(beforeRaw)
		if strings.Contains(string(beforeRaw), "_wrong_login_attempt") || strings.Contains(string(beforeRaw), "_last_login_attempt") {
			t.Fatalf("failed login attempts must not be persisted in user file: %s", beforeRaw)
		}

		if err := e.ResetUserPassword(username, newPass); err != nil {
			t.Fatalf("ResetUserPassword failed: %v", err)
		}
		afterRaw, _ := os.ReadFile(e.getUserFilePath(username))
		afterRec, err := parseUserRecord(afterRaw)
		if err != nil {
			t.Fatalf("parse reset record: %v", err)
		}
		if string(beforeRec.salt) == string(afterRec.salt) {
			t.Errorf("expected admin reset to rotate salt")
		}
		if afterRec.created != beforeRec.created {
			t.Errorf("expected _created to be preserved")
		}
		if afterRec.name != beforeRec.name {
			t.Errorf("expected _name to be preserved")
		}
		if e.AuthenticateUser(username, HashPassword(oldPass)) {
			t.Errorf("old password still works after reset")
		}
		if !e.AuthenticateUser(username, HashPassword(newPass)) {
			t.Errorf("new password failed after reset (lockout should be cleared)")
		}

		if err := e.ResetUserPassword("missinguser", "x"); err == nil {
			t.Errorf("expected reset of missing user to fail")
		}
		if err := e.ResetUserPassword(username, ""); err == nil {
			t.Errorf("expected empty password to fail")
		}
	})

	t.Run("AccountChanged Fingerprint", func(t *testing.T) {
		username := "fingerprintuser"
		credential := HashPassword("pw")
		if err := e.CreateUser(username, credential); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		e.SetCurrentUser(username)
		defer e.SetCurrentUser("")
		if e.AccountChanged() {
			t.Fatalf("fresh session should not be marked changed")
		}
		if err := e.ResetUserPassword(username, "newpw"); err != nil {
			t.Fatalf("ResetUserPassword failed: %v", err)
		}
		if !e.AccountChanged() {
			t.Fatalf("password reset should invalidate session fingerprint")
		}
		e.SetCurrentUser(username)
		if e.AccountChanged() {
			t.Fatalf("refreshed session should be valid again")
		}
		if err := e.RenameUser(username, "FingerprintUser"); err != nil {
			t.Fatalf("RenameUser failed: %v", err)
		}
		if !e.AccountChanged() {
			t.Fatalf("name change should invalidate session fingerprint")
		}
		e.SetCurrentUser(username)
		if e.AuthenticateUser(username, HashPassword("newpw")) != true {
			t.Fatalf("login after reset failed")
		}
		if !e.AccountChanged() {
			t.Fatalf("new login updating _last_login should invalidate older session")
		}
	})

	t.Run("Login Lockout", func(t *testing.T) {
		username := "lockoutuser"
		password := "correctPass"
		passHash := HashPassword(password)
		if err := e.CreateUser(username, passHash); err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		origNow := userNow
		defer func() { userNow = origNow }()
		base := time.Unix(1_800_000_000, 0)
		userNow = func() time.Time { return base }

		wrongHash := HashPassword("wrongPass")
		for i := 1; i <= maxFailedLoginAttempts; i++ {
			if e.AuthenticateUser(username, wrongHash) {
				t.Fatalf("wrong password attempt %d succeeded", i)
			}
		}
		raw, _ := os.ReadFile(e.getUserFilePath(username))
		if strings.Contains(string(raw), "_wrong_login_attempt") || strings.Contains(string(raw), "_last_login_attempt") {
			t.Fatalf("failed login attempts must not be persisted in user file: %s", raw)
		}

		// Even the correct password is rejected during the lockout window.
		userNow = func() time.Time { return base.Add(loginLockoutDuration - time.Second) }
		if e.AuthenticateUser(username, passHash) {
			t.Fatalf("correct password accepted during lockout")
		}

		// After the lockout expires the next correct attempt succeeds and updates _last_login.
		loginTime := base.Add(loginLockoutDuration)
		userNow = func() time.Time { return loginTime }
		if !e.AuthenticateUser(username, passHash) {
			t.Fatalf("correct password rejected after lockout expiry")
		}
		raw, _ = os.ReadFile(e.getUserFilePath(username))
		rec, _ := parseUserRecord(raw)
		if rec.lastLogin != loginTime.Unix() {
			t.Fatalf("_last_login = %d, want %d", rec.lastLogin, loginTime.Unix())
		}
		// Failed count is reset in RAM: three fresh failures should lock again.
		userNow = func() time.Time { return loginTime.Add(time.Minute) }
		for i := 0; i < maxFailedLoginAttempts; i++ {
			e.AuthenticateUser(username, wrongHash)
		}
		if e.AuthenticateUser(username, passHash) {
			t.Fatalf("fresh lockout after successful login reset did not engage")
		}
	})

	t.Run("Password Prompt Hashes Directly", func(t *testing.T) {
		e.RegisterWords()
		inputPass := "secretInput"
		e.IO = NewTestMockIO("")
		e.writeKeyValue(e.getCurrentFilePath(), "$$pw_hash", "")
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
