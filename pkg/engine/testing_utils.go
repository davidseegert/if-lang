//go:build !js

package engine

import (
	"bufio"
	"fmt"
	"path/filepath"
	"strings"
)

type TestMockIO struct {
	Reader      *bufio.Reader
	Output      []string
	LastOptions []ChoiceOption
	Prompt      string
}

func NewTestMockIO(input string) *TestMockIO {
	return &TestMockIO{
		Reader: bufio.NewReader(strings.NewReader(input)),
		Output: []string{},
	}
}

func (m *TestMockIO) Print(args ...interface{}) {
	m.Output = append(m.Output, fmt.Sprint(args...))
}

func (m *TestMockIO) Printf(format string, args ...interface{}) {
	m.Output = append(m.Output, fmt.Sprintf(format, args...))
}

func (m *TestMockIO) Println(args ...interface{}) {
	m.Output = append(m.Output, fmt.Sprint(args...)+"\n")
}

func (m *TestMockIO) ReadInput() (string, error) {
	return m.Reader.ReadString('\n')
}

func (m *TestMockIO) ReadPassword() (string, error) {
	return m.ReadInput()
}

func (m *TestMockIO) SetPrompt(prompt string) {
	m.Prompt = prompt
}

func (m *TestMockIO) SetChoices(options []ChoiceOption) {
	if len(options) == 0 {
		m.LastOptions = nil
		return
	}
	m.LastOptions = make([]ChoiceOption, len(options))
	copy(m.LastOptions, options)
}

// NewTestEngine creates an engine instance with mocked IO for testing
func NewTestEngine(input string) *Engine {
	mockIO := NewTestMockIO(input)
	// Use the dedicated test game directory: ../../data_test
	gameDir := "../../data_test"
	e, err := NewEngine(mockIO, gameDir, false, false, nil)
	if err != nil {
		panic(err)
	}

	// Set correct BasePath for tests running in pkg/engine
	absGameDir, _ := filepath.Abs(gameDir)
	e.BasePath = filepath.Dir(absGameDir)
	e.GameDir = "data_test"
	e.GameFS, _ = NewDataFS(e.getGameFolderPath())

	e.RegisterWords() // Register words so tests can use them
	// e.RegisterInputCommands() // If needed
	return e
}
