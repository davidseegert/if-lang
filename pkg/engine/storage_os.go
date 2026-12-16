//go:build !js

package engine

import (
	"fmt"
	"os"
	"path/filepath"
)

// OSStorage implements Storage using the OS filesystem.
type OSStorage struct{}

func NewOSStorage() *OSStorage {
	return &OSStorage{}
}

func (s *OSStorage) Read(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (s *OSStorage) Write(path string, data []byte) error {
	// Ensure parent directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("error creating directory %s: %w", dir, err)
	}
	return os.WriteFile(path, data, 0644)
}

func (s *OSStorage) Delete(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil // Deleting a non-existent file is not an error
	}
	return err
}

func (s *OSStorage) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *OSStorage) Rename(oldPath, newPath string) error {
	// Ensure destination directory exists
	dir := filepath.Dir(newPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("error creating directory %s: %w", dir, err)
	}
	return os.Rename(oldPath, newPath)
}

// NewEngine creates an Engine with the default OS filesystem storage.
// This is the standard constructor for CLI, Server, and MUD builds.
func NewEngine(ioInstance IO, gameDir string, logInput bool, mudMode bool, mudManager MudManager) (*Engine, error) {
	return NewEngineWithStorage(ioInstance, gameDir, logInput, mudMode, mudManager, NewOSStorage())
}
