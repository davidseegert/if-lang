package engine

import (
	"fmt"
	"testing"
)

func TestSetLanguage(t *testing.T) {
	e := NewTestEngine("")
	e.setLanguage("DE")
	if e.CurrentLanguage != "DE" {
		t.Errorf("Expected language to be DE, but got %v", e.CurrentLanguage)
	}

	e.setLanguage("EN")
	if e.CurrentLanguage != "EN" {
		t.Errorf("Expected language to be EN, but got %v", e.CurrentLanguage)
	}
}

func TestGetTranslation(t *testing.T) {
	e := NewTestEngine("")
	e.I18nDir = "i18n_test"
	// We need to set e.BasePath if i18n_test is not in default "data"?
	// i18nDir is relative to GameFolder.
	// Default GameDir is "data".
	// Test environment: usually runs in pkg/engine.
	// "i18n_test" folder exists in root? Or relative to package?
	// Existing test assumed i18nDir was reachable.
	// If I run go test ./pkg/engine, pwd is pkg/engine.
	// But previous code `loadAndSetLanguage` used `getGameFolderPath`.
	// `getGameFolderPath` finds executable dir or uses BasePath.
	// I should probably set BasePath to where `i18n_test` is expected to be relative to.
	// If `i18n_test` is in project root (as suggested by "i18nDir += "_test""), I might need to point BasePath to root.
	// However, `testing_utils` usually runs `go test`.
	// Let's assume the previous test environment setup was sufficient for `getGameFolderPath` to find it, OR it relied on default behavior.
	// But wait, `i18nDir` is global.
	// `loadAndSetLanguage` does `filepath.Join(e.getGameFolderPath(), i18nDir)`.
	// If `e.BasePath` is empty, it uses executable dir.
	// For `go test`, executable is in `/tmp/...`.
	// So `getGameFolderPath` might be wrong if not setting BasePath.
	// Tests usually need to set BasePath if they rely on file system not in /tmp.
	// I will assume for now that I should set BasePath to `../../..` or similar if needed, but the original test didn't `SetBasePath`.
	// Oh, `config_test.go` might have set it? Or maybe `i18n_test` worked because `i18nDir` was just valid relative path?
	// If `getGameFolderPath` returns `/tmp/.../data`, and `i18nDir` is `i18n_test`...
	// Maybe the test data is copied there?
	// Or maybe the original test failed if not running from root?
	// The original test `TestGetTranslation` didn't set base path.
	// But `TestVariableScope` did.
	// I'll leave `e.BasePath` default for now (empty), which triggers `executable` logic.
	// If it fails, I'll fix it.

	// Ensure English is loaded for initial tests
	e.loadAndSetLanguage("en")

	// Test with English (default)
	e.setLanguage("EN")
	translation := e.getTranslation("UNKNOWN_COMMAND", "test")
	expected := fmt.Sprintf(e.Translations["UNKNOWN_COMMAND"]["EN"], "test")
	if translation != expected {
		t.Errorf("Expected %s, got %s", expected, translation)
	}

	// Test with German
	e.loadAndSetLanguage("de") // Load German translations
	e.setLanguage("DE")
	translation = e.getTranslation("UNKNOWN_COMMAND", "test")
	expected = fmt.Sprintf(e.Translations["UNKNOWN_COMMAND"]["DE"], "test")
	if translation != expected {
		t.Errorf("Expected %s, got %s", expected, translation)
	}

	// Test with German, but key only exists in English (fallback)
	e.loadAndSetLanguage("de") // Ensure German is loaded, with EN fallback
	e.setLanguage("DE")
	// Temporarily remove DE translation for a key to test fallback
	originalDE := e.Translations["ERROR_NO_ROOM"]["DE"]
	delete(e.Translations["ERROR_NO_ROOM"], "DE")

	translation = e.getTranslation("ERROR_NO_ROOM")
	expected = e.Translations["ERROR_NO_ROOM"]["EN"]
	if translation != expected {
		t.Errorf("Expected %s, got %s", expected, translation)
	}

	// Restore original DE translation
	e.Translations["ERROR_NO_ROOM"]["DE"] = originalDE

	// Test for a non-existent key
	e.loadAndSetLanguage("en") // Reset to English for this test
	e.setLanguage("EN")
	translation = e.getTranslation("NON_EXISTENT_KEY")
	expected = "NON_EXISTENT_KEY"
	if translation != expected {
		t.Errorf("Expected %s, got %s", expected, translation)
	}
}
