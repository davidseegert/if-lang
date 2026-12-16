package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestErrorDisplay verifies that errors show column positions and underlines
// TestErrorDisplay verifies that errors show column positions and underlines
func TestErrorDisplay(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	// Create necessary temporary i18n dir/file for custom error message test
	// We can use a unique temp dir just for i18n to avoid messing with global project i18n during parallel tests?
	// But we are in `enginetest` package (engine).
	// Let's use `data_test/i18n_temp` and set i18nDir to that.

	tempI18nDir := filepath.Join(e.getGameFolderPath(), "i18n_temp") // data_test/i18n_temp
	os.MkdirAll(tempI18nDir, 0755)
	defer os.RemoveAll(tempI18nDir)

	e.I18nDir = tempI18nDir

	// Add ErrorWordNotFound translation
	i18nContent := `
{
	"ErrorWordNotFound": "ERROR: Word '%s' not found"
}
`
	if err := os.WriteFile(filepath.Join(e.I18nDir, "en.json"), []byte(i18nContent), 0644); err != nil {
		t.Fatalf("Failed to write i18n file: %v", err)
	}

	// Force reload language
	e.loadAndSetLanguage("en")

	// Create a test file with an error
	// Use data_test/rooms/bad_room.if
	testFile := filepath.Join(e.getGameFolderPath(), "rooms", "bad_room.if")
	testContent := ": unknown_command + 1 2\n"
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}
	defer os.Remove(testFile)

	// Also create required state file or just set context context
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)
	e.writeKeyValue(statePath, "$_room", "#bad_room") // Not strictly needed for pushParseFile loop but good practice

	// Execute the test file (should trigger error)
	e.pushParseFile(testFile, 1)
	e.interpret(testContent)
	e.popParseFile()

	// Verify error message format
	output := strings.Join(e.IO.(*TestMockIO).Output, "")

	if !strings.Contains(output, "ERROR:") {
		t.Errorf("Expected error output to contain 'ERROR:', got:\n%s", output)
	}

	// Check file/line context
	// Check file/line context
	if !strings.Contains(output, fmt.Sprintf("%s:%d", testFile, 1)) {
		t.Errorf("Expected file:line context, got:\n%s", output)
	}

	// Check for underline
	if !strings.Contains(output, "^") && !strings.Contains(output, "~") {
		// e.displaySourceWithUnderline uses ~
		t.Errorf("Expected underline (~~~~) on error, got:\n%s", output)
	}

	fmt.Printf("Test output:\n%s\n", output)
}
