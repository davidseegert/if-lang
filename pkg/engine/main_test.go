package engine

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	// Initialize i18n for tests is now processed per engine instance.
	// We don't need global init.

	// Run all tests
	code := m.Run()
	// Exit with the test code
	os.Exit(code)
}
