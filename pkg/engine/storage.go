package engine

// Storage abstracts mutable state persistence (save files, variable state, user data).
// The OS implementation uses the filesystem; the WASM implementation uses localStorage.
// This is the third I/O pillar alongside IO (user interaction) and GameFS (read-only game data).
type Storage interface {
	// Read returns the full content of a state file.
	Read(path string) ([]byte, error)
	// Write writes data to a state file, creating parent directories if needed.
	Write(path string, data []byte) error
	// Delete removes a state file. Returns nil if file does not exist.
	Delete(path string) error
	// Exists checks if a state file exists.
	Exists(path string) bool
	// Rename moves a state file from oldPath to newPath.
	Rename(oldPath, newPath string) error
}
