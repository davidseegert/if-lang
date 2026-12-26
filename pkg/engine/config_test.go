//go:build !js

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigDefaultValues(t *testing.T) {
	e := NewTestEngine("")

	if p := e.GetPrompt(); p != "> " {
		t.Errorf("Expected default prompt '> ', got %q", p)
	}

	if cc := e.GetConfigBool("_tags", true); cc != true {
		t.Errorf("Expected default _tags true, got %v", cc)
	}

	if d := e.GetConfigBool("_debug", false); d != false {
		t.Errorf("Expected default _debug false, got %v", d)
	}

	if inv := e.GetConfig("_message_inventory_empty", "Inventory is empty."); inv != "Inventory is empty." {
		t.Errorf("Expected default inventory empty message, got %q", inv)
	}
}

func TestConfigSingleFile(t *testing.T) {
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.if")
	content := `$ _prompt "» "
$ _message_unknown_command "Pardon?"
$ _tags false
$ _debug 1
`
	if err := os.WriteFile(configFile, []byte(content), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."

	if p := e.GetPrompt(); p != "» " {
		t.Errorf("Expected prompt '» ', got %q", p)
	}
	if msg := e.GetConfig("_message_unknown_command", ""); msg != "Pardon?" {
		t.Errorf("Expected message 'Pardon?', got %q", msg)
	}
	if cc := e.GetConfigBool("_tags", true); cc {
		t.Errorf("Expected _tags false, got %v", cc)
	}
	if d := e.GetConfigBool("_debug", false); !d {
		t.Errorf("Expected _debug true, got %v", d)
	}
}

func TestConfigFolderMultipleFiles(t *testing.T) {
	tmpDir := t.TempDir()
	configDir := filepath.Join(tmpDir, "config")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatalf("Failed to create config dir: %v", err)
	}

	// Multiple files with arbitrary names
	if err := os.WriteFile(filepath.Join(configDir, "01_ui.if"), []byte(`$ _prompt "=> "`), 0644); err != nil {
		t.Fatalf("Failed to write 01_ui.if: %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "02_messages.if"), []byte(`$ _message_unknown_command "What?"`), 0644); err != nil {
		t.Fatalf("Failed to write 02_messages.if: %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "03_flags.if"), []byte(`$ _tags false`), 0644); err != nil {
		t.Fatalf("Failed to write 03_flags.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."

	if p := e.GetPrompt(); p != "=> " {
		t.Errorf("Expected prompt '=> ', got %q", p)
	}
	if msg := e.GetConfig("_message_unknown_command", ""); msg != "What?" {
		t.Errorf("Expected message 'What?', got %q", msg)
	}
	if cc := e.GetConfigBool("_tags", true); cc {
		t.Errorf("Expected _tags false, got %v", cc)
	}
}

func TestConfigFileAndFolderPrecedence(t *testing.T) {
	tmpDir := t.TempDir()
	configDir := filepath.Join(tmpDir, "config")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatalf("Failed to create config dir: %v", err)
	}

	// Root config.if
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _prompt "> "
$ _message_unknown_command "Default unknown"`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	// Folder overrides _prompt
	if err := os.WriteFile(filepath.Join(configDir, "override.if"), []byte(`$ _prompt "$ "`), 0644); err != nil {
		t.Fatalf("Failed to write override.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."

	if p := e.GetPrompt(); p != "$ " {
		t.Errorf("Expected folder to override root config.if prompt, got %q", p)
	}
	if msg := e.GetConfig("_message_unknown_command", ""); msg != "Default unknown" {
		t.Errorf("Expected root config.if message to remain, got %q", msg)
	}
}

func TestConfigHotReload(t *testing.T) {
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.if")
	if err := os.WriteFile(configFile, []byte(`$ _prompt "> "`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."

	if p := e.GetPrompt(); p != "> " {
		t.Fatalf("Expected prompt '> ', got %q", p)
	}

	// Modify config on disk
	if err := os.WriteFile(configFile, []byte(`$ _prompt ">>> "`), 0644); err != nil {
		t.Fatalf("Failed to update config.if: %v", err)
	}

	// Clear cache (simulating start of next game loop turn)
	e.clearStaticCaches()

	if p := e.GetPrompt(); p != ">>> " {
		t.Errorf("Expected hot-reloaded prompt '>>> ', got %q", p)
	}
}

func TestConfigUnknownCommandBehavior(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("Test room.\n"), 0644); err != nil {
		t.Fatalf("Failed to write _main.if: %v", err)
	}

	// 1. Test custom message
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _message_unknown_command "I do not understand that."`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."
	r, _ := e.loadRoomAbstraction("_main", false)

	mockIO.Output = []string{}
	e.parseInputAbstraction("nonexistentcmd", r)
	output := strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "I do not understand that.") {
		t.Errorf("Expected custom unknown command message, got %q", output)
	}

	// 2. Test silenced message (empty string)
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _message_unknown_command ""`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}
	e.clearStaticCaches()

	mockIO.Output = []string{}
	e.parseInputAbstraction("nonexistentcmd", r)
	output = strings.Join(mockIO.Output, "")
	if strings.Contains(output, "No command recognized.") || strings.Contains(output, "I do not understand that.") {
		t.Errorf("Expected silent unknown command output, got %q", output)
	}
}

func TestConfigEmptyInputBehavior(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte("Test room.\n"), 0644); err != nil {
		t.Fatalf("Failed to write _main.if: %v", err)
	}

	// Custom empty input message
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _message_empty_input "Please enter a command."`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."
	r, _ := e.loadRoomAbstraction("_main", false)

	mockIO.Output = []string{}
	e.parseInputAbstraction("", r)
	output := strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "Please enter a command.") {
		t.Errorf("Expected empty input message 'Please enter a command.', got %q", output)
	}
}

func TestConfigTagsAndChoiceProtocol(t *testing.T) {
	script := `> What do you want to do?
  1 Nothing
    . You stand still.
  2 Run
    . You run away.`

	// 1. Control codes enabled
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _tags true`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."

	e.interpret(script)
	e.RunTurn("1")
	output := strings.Join(mockIO.Output, "")

	if !strings.Contains(output, "<# choice #>") {
		t.Errorf("Expected <# choice #> in output, got:\n%s", output)
	}
	if !strings.Contains(output, "<# /choice #>") {
		t.Errorf("Expected <# /choice #> in output, got:\n%s", output)
	}
	if !strings.Contains(output, "<# choice_clear #>") {
		t.Errorf("Expected <# choice_clear #> in output, got:\n%s", output)
	}

	// 2. Control codes disabled via _tags
	e.clearStaticCaches()
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _tags false`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO = NewTestMockIO("")
	e.IO = mockIO
	e.interpret(script)
	e.RunTurn("1")
	output = strings.Join(mockIO.Output, "")

	if strings.Contains(output, "<# choice #>") || strings.Contains(output, "<# /choice #>") || strings.Contains(output, "<# choice_clear #>") {
		t.Errorf("Expected no control codes when _tags is false, got:\n%s", output)
	}
}

func TestConfigPromptChoiceIntegration(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte("$ _prompt \"PROMPT> \"\n$ _start_room \"#_main\"\n"), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}
	mainIF := `> Select an option:
  1 First
    . Selected first.
`
	if err := os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(mainIF), 0644); err != nil {
		t.Fatalf("Failed to write _main.if: %v", err)
	}

	mockIO := NewTestMockIO("1\n")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."

	e.Run("EN")
	output := strings.Join(mockIO.Output, "")

	if !strings.Contains(output, "PROMPT> ") {
		t.Errorf("Expected custom prompt 'PROMPT> ' in choice output, got:\n%s", output)
	}
	if !strings.Contains(output, "Selected first.") {
		t.Errorf("Expected 'Selected first.' in choice output, got:\n%s", output)
	}
}

func TestConfigSystemVariablesInScript(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _prompt "TEST> "`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."
	e.RegisterWords()

	// 1. Interpolation in text
	e.interpret("Current prompt is $_prompt")
	output := strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "Current prompt is TEST> ") {
		t.Errorf("Expected interpolated prompt 'TEST> ', got %q", output)
	}

	// 2. Fetching via Forth words
	mockIO.Output = []string{}
	e.interpret(": print $_prompt")
	output = strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "TEST> ") {
		t.Errorf("Expected stack print of $_prompt to output 'TEST> ', got %q", output)
	}

	// 3. System variables are read-only
	mockIO.Output = []string{}
	e.interpret(`: set $_prompt "NEW> "`)
	output = strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "ERROR: System variable [$_prompt] is read-only.") {
		t.Errorf("Expected read-only error for system variable, got %q", output)
	}
}

func TestConfigInventoryMessages(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _message_inventory_empty "You carry nothing at all."
$ _message_inventory_header "Your Possessions:"`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."
	e.RegisterWords()

	// 1. Empty inventory
	mockIO.Output = []string{}
	e.interpret(": player_inventory_print")
	output := strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "You carry nothing at all.") {
		t.Errorf("Expected custom empty inventory message, got %q", output)
	}

	// 2. Inventory with items
	currentSave := e.getCurrentFilePath()
	defer os.Remove(currentSave)
	e.writeKeyValue(currentSave, "@key$_location", "@_player")
	e.writeKeyValue(currentSave, "@key$_amount", "1")

	mockIO.Output = []string{}
	e.interpret(": player_inventory_print")
	output = strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "Your Possessions:") {
		t.Errorf("Expected custom inventory header, got %q", output)
	}
	if !strings.Contains(output, "key") {
		t.Errorf("Expected item listed, got %q", output)
	}
}

func TestConfigMudDisabledMessage(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "config.if"), []byte(`$ _message_mud_disabled "MUD Notice: '%s' is not permitted online."`), 0644); err != nil {
		t.Fatalf("Failed to write config.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."
	e.MudMode = true

	mockIO.Output = []string{}
	e.saveGame("testsave")
	output := strings.Join(mockIO.Output, "")
	if !strings.Contains(output, "MUD Notice: 'save' is not permitted online.") {
		t.Errorf("Expected custom mud disabled message, got %q", output)
	}
}

func TestConfigStartRoom(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatalf("Failed to create rooms dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(roomsDir, "intro.if"), []byte("Welcome to the custom start room!\n"), 0644); err != nil {
		t.Fatalf("Failed to write intro.if: %v", err)
	}
	objectsDir := filepath.Join(tmpDir, "objects")
	if err := os.MkdirAll(objectsDir, 0755); err != nil {
		t.Fatalf("Failed to create objects dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(objectsDir, "_player.if"), []byte("@ _player\n    $ _location #intro\n"), 0644); err != nil {
		t.Fatalf("Failed to write _player.if: %v", err)
	}

	mockIO := NewTestMockIO("")
	e, err := NewEngine(mockIO, tmpDir, false, false, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmpDir
	e.GameDir = "."

	e.initNewGame()
	currentRoom, _ := e.readKeyValue(e.getCurrentFilePath(), "$_room")
	if currentRoom != "#intro" {
		t.Errorf("Expected starting room '#intro', got %q", currentRoom)
	}
}
