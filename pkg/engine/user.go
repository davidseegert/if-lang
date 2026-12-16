package engine

import (
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

// getUsersPath returns the path to the users directory for the current game
func (e *Engine) getUsersPath() string {
	return filepath.Join(e.BasePath, "users", e.GameDir)
}

func (e *Engine) getUserFilePath(username string) string {
	// Simple file with username as name, no extension needed or maybe keeping one is cleaner?
	// User request: "filename should only be <username> the content of the file only the hash."
	return filepath.Join(e.getUsersPath(), username)
}

func validateUsername(username string) bool {
	if len(username) < 3 || len(username) > 20 {
		return false
	}
	return usernameRegex.MatchString(username)
}

// HashPassword combines the password with the global salt and returns the hash.
// This is exposed so it can be used by input_password command.
func HashPassword(password string) string {
	hash := sha512.New()
	hash.Write([]byte(password + GlobalSalt))
	return hex.EncodeToString(hash.Sum(nil))
}

// loadUserHash reads the stored hash for a user.
func (e *Engine) loadUserHash(username string) (string, error) {
	filePath := e.getUserFilePath(username)
	data, err := e.Storage.Read(filePath)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// CreateUser creates a new user with the given password hash.
// Note: passwordHash should already be hashed! (e.g. from input_password)
// However, the interface in user_commands might pass raw password if we don't change that flow.
// BUT, the plan says words.go input_password pushes HASH to stack.
// So user_commands will pop HASH.
// So CreateUser should expect HASH.
func (e *Engine) CreateUser(username, passwordHash string) error {
	if !validateUsername(username) {
		return fmt.Errorf("invalid username")
	}

	// Check if user exists
	if _, err := e.loadUserHash(username); err == nil {
		return fmt.Errorf("user already exists")
	}

	filePath := e.getUserFilePath(username)
	return e.Storage.Write(filePath, []byte(passwordHash))
}

// AuthenticateUser verifies the username against the provided password hash.
// passwordHash is the hash provided by the user (via input_password).
func (e *Engine) AuthenticateUser(username, passwordHash string) bool {
	storedHash, err := e.loadUserHash(username)
	if err != nil {
		return false
	}
	return storedHash == passwordHash
}

// ChangePassword updates the user's password hash.
// Expects oldHash and newHash to be the hashed versions of the passwords.
func (e *Engine) ChangePassword(username, oldHash, newHash string) error {
	storedHash, err := e.loadUserHash(username)
	if err != nil {
		return err
	}

	if storedHash != oldHash {
		return fmt.Errorf("invalid password")
	}

	filePath := e.getUserFilePath(username)
	return e.Storage.Write(filePath, []byte(newHash))
}
