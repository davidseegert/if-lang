package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestFindDefinition(t *testing.T) {
	e := NewTestEngine("")
	gameDir := e.getGameFolderPath()

	// Setup test directories
	// we will use "test_entities" as category
	category := "test_entities"
	catDir := filepath.Join(gameDir, category)
	os.MkdirAll(catDir, 0755)

	// Cleanup after test
	defer os.RemoveAll(filepath.Join(gameDir, category+".if"))
	defer os.RemoveAll(catDir)

	// Case 1: Definition in category.if
	// Create data/test_entities.if
	rootFile := filepath.Join(gameDir, category+".if")
	os.WriteFile(rootFile, []byte("Content1"), 0644)

	found := e.FindDefinition(category, "item1", func(content, path string) bool {
		return content == "Content1"
	})
	if !found {
		t.Errorf("Expected to find definition in %s.if", category)
	}

	// Case 2: Definition in category/name.if
	// Create data/test_entities/item2.if
	item2File := filepath.Join(catDir, "item2.if")
	os.WriteFile(item2File, []byte("Content2"), 0644)

	found = e.FindDefinition(category, "item2", func(content, path string) bool {
		return content == "Content2" && path == item2File
	})
	if !found {
		t.Errorf("Expected to find definition in %s/item2.if", category)
	}

	// Case 3: Definition in category/other.if
	// Create data/test_entities/other.if
	otherFile := filepath.Join(catDir, "other.if")
	os.WriteFile(otherFile, []byte("Content3"), 0644)

	// We search for "item3" (doesn't match filename), but content processor finds it
	found = e.FindDefinition(category, "item3", func(content, path string) bool {
		if content == "Content3" {
			return true
		}
		return false
	})
	if !found {
		t.Errorf("Expected to find definition in %s/other.if via generic loop", category)
	}
}

func TestLookupIntegration(t *testing.T) {
	// Verify Aliases work with new system
	e := NewTestEngine("")
	gameDir := e.getGameFolderPath()

	// 1. Alias in aliases/custom.if
	aliasDir := filepath.Join(gameDir, "aliases")
	os.MkdirAll(aliasDir, 0755)
	defer os.RemoveAll(aliasDir)

	customAlias := filepath.Join(aliasDir, "custom.if")
	// "xyz" maps to "xyz" (identity) but we want alias mapping.
	// Format: alias \n real
	// z \n sleep
	// The first line is the CANONICAL name returned.
	os.WriteFile(customAlias, []byte("sleep\nz"), 0644)

	alias := e.getAlias("z")
	if alias != "sleep" {
		t.Errorf("Expected getAlias('z') = 'sleep', got '%s'", alias)
	}

	// 2. Command in commands/custom_cmd.if
	// Already mostly covered by main engine tests, but explicitly ensuring new lookup works
	cmdDir := filepath.Join(gameDir, "commands")
	os.MkdirAll(cmdDir, 0755)
	defer os.RemoveAll(cmdDir) // Be careful not to delete existing? In test env it's tmp.

	customCmd := filepath.Join(cmdDir, "custom_cmd.if")
	// ! jump \n print You jump.
	os.WriteFile(customCmd, []byte("! jump\nprint You jump."), 0644)

	// We need a room to run this context
	e.SetCurrentRoomName("testroom")

	// Hook IO
	e.IO = &MockIO{}

	// Try execute (Input "jump")
	// parseInputAbstraction uses FindDefinition.
	// Since we are mocking engine state, we can't easily call parseInputAbstraction directly without full room setup.
	// But we can check if FindDefinition finds it.

	found := false
	e.FindDefinition("commands", "jump", func(content, path string) bool {
		found = true
		return true
	})

	if !found {
		t.Errorf("Failed to find command 'jump' in commands/custom_cmd.if")
	}

	// 3. Space to Underscore mapping
	// "pick up" -> "commands/pick_up.if"
	pickUpFile := filepath.Join(cmdDir, "pick_up.if")
	os.WriteFile(pickUpFile, []byte("! pick up\nprint You pick it up."), 0644)

	found = false
	e.FindDefinition("commands", "pick up", func(content, path string) bool {
		found = true
		return true
	})

	if !found {
		t.Errorf("Failed to find command 'pick up' as 'pick_up.if'")
	}
}

// MockIO implementation for testing
type MockIO struct {
	LastOutput string
}

func (m *MockIO) Print(a ...interface{}) {
	// m.LastOutput = fmt.Sprint(a...)
}

func (m *MockIO) Println(a ...interface{}) {
	// m.LastOutput = fmt.Sprintln(a...)
}

func (m *MockIO) Printf(format string, a ...interface{}) {
	// m.LastOutput = fmt.Sprintf(format, a...)
}

func (m *MockIO) ReadInput() (string, error) {
	return "", nil // Return empty string or mock input as needed
}

func (m *MockIO) ReadPassword() (string, error) {
	return "", nil
}

func (m *MockIO) SetChoices(options []ChoiceOption) {}

func (m *MockIO) SetPrompt(prompt string) {}

func (m *MockIO) ReadLine() string {
	return ""
}
func (m *MockIO) Clear()               {}
func (m *MockIO) PrintError(err error) {}

func TestCaseSensitiveFSObjectLookup(t *testing.T) {
	mapFS := fstest.MapFS{
		"objects/CaseObject.if": {
			Data: []byte("@ CaseObject\n$ test \"case_value\"\n"),
		},
	}
	e := &Engine{
		GameDir: "data",
		GameFS:  mapFS,
		IO:      &TestMockIO{},
	}

	for _, name := range []string{"CaseObject", "caseobject", "CASEOBJECT"} {
		found := e.FindDefinition("objects", name, func(content, path string) bool {
			return strings.Contains(content, "@ CaseObject")
		})
		if !found {
			t.Errorf("FindDefinition(\"objects\", %q) failed on case-sensitive MapFS", name)
		}

		gotPath, _, ok := e.resolveObjectPath("@@" + name)
		if !ok || filepath.Base(gotPath) != "CaseObject.if" {
			t.Errorf("resolveObjectPath(\"@@%s\") = (%q, %v), want basename CaseObject.if", name, gotPath, ok)
		}
	}
}
