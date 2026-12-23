package engine

// ChoiceOption represents an interactive choice option.
type ChoiceOption struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Text        string `json:"text"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// IO defines the interface for Input/Output operations.
// This allows the engine to be agnostic of whether it's running in a CLI or a Web Server.
type IO interface {
	Print(args ...interface{})
	Printf(format string, args ...interface{})
	Println(args ...interface{})
	ReadInput() (string, error)
	ReadPassword() (string, error)
	SetChoices(options []ChoiceOption)
	SetPrompt(prompt string)
}
