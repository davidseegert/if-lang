package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStorageWriteCreatesDirectories(t *testing.T) {
	// Verify that Storage.Write creates parent directories automatically
	// (this was previously handled by the removed createIfNotExists function).

	e := NewTestEngine("")

	basePath := e.getGameSaveFolderPath()

	// Use a unique subdir for this test
	dirPath := filepath.Join(basePath, "test_storage_write_creates_dirs")
	defer os.RemoveAll(dirPath) // Cleanup

	filePath := filepath.Join(dirPath, "test_file.txt")

	err := e.Storage.Write(filePath, []byte("test content"))
	if err != nil {
		t.Fatalf("Storage.Write failed: %v", err)
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Errorf("File was not created")
	}
}

// TestReadWriteKeyValue tests the writeKeyValue and readKeyValue functions.
// It verifies that a key-value pair can be successfully written to and read from a file.
// It also tests reading a non-existent key.
func TestReadWriteKeyValue(t *testing.T) {
	// Since writeKeyValue uses i18nError (via readKeyValueFile potentially), we need an engine.
	e := NewTestEngine("")

	filename := "test_kv_data.if"
	// Use save folder
	filePath := filepath.Join(e.getGameSaveFolderPath(), filename)
	defer os.Remove(filePath)

	key := "test_key"
	value := "test_value"

	// writeKeyValue creates file if not exists.
	e.writeKeyValue(filePath, key, value)

	gotValue, ok := e.readKeyValue(filePath, key)
	if !ok || gotValue != value {
		t.Errorf("readKeyValue failed, got: %v, %v, want: %v, true", gotValue, ok, value)
	}

	_, ok = e.readKeyValue(filePath, "nonexistent_key")
	if ok {
		t.Errorf("readKeyValue should have failed for nonexistent key")
	}
}
