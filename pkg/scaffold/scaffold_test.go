package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldProject(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "if_test_scaffold_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	testTarget := filepath.Join(tmpDir, "mygame")

	// 1. Successful scaffold
	if err := Run(testTarget); err != nil {
		t.Fatalf("Expected Run to succeed, got: %v", err)
	}

	// Verify required files
	expectedFiles := []string{
		filepath.Join(testTarget, "config.if"),
		filepath.Join(testTarget, "variables.if"),
		filepath.Join(testTarget, "aliases.if"),
		filepath.Join(testTarget, "commands.if"),
		filepath.Join(testTarget, "rooms", "_main.if"),
	}

	for _, file := range expectedFiles {
		if _, err := os.Stat(file); os.IsNotExist(err) {
			t.Errorf("Expected file '%s' to exist after scaffold", file)
		}
	}

	configData, err := os.ReadFile(filepath.Join(testTarget, "config.if"))
	if err != nil {
		t.Fatalf("Read config.if: %v", err)
	}
	if !strings.Contains(string(configData), "$ _describe_room_objects true") {
		t.Errorf("Expected scaffold config to enable _describe_room_objects, got:\n%s", configData)
	}

	// 2. Abort when directory already exists
	if err := Run(testTarget); err == nil {
		t.Errorf("Expected Run to fail because directory already exists")
	}
}
