package engine

import (
	"os"
	"reflect"
	"testing"
)

func TestMatchCommandWithPlaceholders(t *testing.T) {
	// matchCommand is now a method of Engine
	e := NewTestEngine("")

	tests := []struct {
		name         string
		inputWords   []string
		commandNames []string
		wantMatch    bool
		wantVars     map[string]string
	}{
		{
			name:         "Exact match no placeholders",
			inputWords:   []string{"buy", "potion"},
			commandNames: []string{"buy", "potion"},
			wantMatch:    true,
			wantVars:     map[string]string{},
		},
		{
			name:         "Number placeholder match",
			inputWords:   []string{"buy", "3", "potions"},
			commandNames: []string{"buy", "<number$amount>", "potions"},
			wantMatch:    true,
			wantVars:     map[string]string{"amount": "3"},
		},
		{
			name:         "Word placeholder match",
			inputWords:   []string{"buy", "red", "potion"},
			commandNames: []string{"buy", "<word$color>", "potion"},
			wantMatch:    true,
			wantVars:     map[string]string{"color": "red"},
		},
		{
			name:         "Mixed placeholders",
			inputWords:   []string{"buy", "3", "red", "potions"},
			commandNames: []string{"buy", "<number$amount>", "<word$color>", "potions"},
			wantMatch:    true,
			wantVars:     map[string]string{"amount": "3", "color": "red"},
		},
		{
			name:         "Number placeholder mismatch (text)",
			inputWords:   []string{"buy", "three", "potions"},
			commandNames: []string{"buy", "<number$amount>", "potions"},
			wantMatch:    false,
			wantVars:     nil,
		},
		{
			name:         "Bag of words order independence",
			inputWords:   []string{"potions", "3", "buy"},
			commandNames: []string{"buy", "<number$amount>", "potions"},
			wantMatch:    true,
			wantVars:     map[string]string{"amount": "3"},
		},
		{
			name:         "Temp variable placeholder &amount",
			inputWords:   []string{"bet", "15"},
			commandNames: []string{"bet", "<number&amount:10..20>"},
			wantMatch:    true,
			wantVars:     map[string]string{"&amount": "15"},
		},
		{
			name:         "Bounded number out of range",
			inputWords:   []string{"bet", "25"},
			commandNames: []string{"bet", "<number&amount:10..20>"},
			wantMatch:    false,
			wantVars:     nil,
		},
		{
			name:         "Bounded float in range",
			inputWords:   []string{"tune", "1.5"},
			commandNames: []string{"tune", "<float&freq:1.0..2.5>"},
			wantMatch:    true,
			wantVars:     map[string]string{"&freq": "1.5"},
		},
		{
			name:         "One-sided lower bound",
			inputWords:   []string{"pay", "5"},
			commandNames: []string{"pay", "<number$coins:1..>"},
			wantMatch:    true,
			wantVars:     map[string]string{"coins": "5"},
		},
		{
			name:         "One-sided lower bound fails",
			inputWords:   []string{"pay", "0"},
			commandNames: []string{"pay", "<number$coins:1..>"},
			wantMatch:    false,
			wantVars:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotMatch, gotVars := e.matchCommand(tt.inputWords, tt.commandNames)
			if gotMatch != tt.wantMatch {
				t.Errorf("matchCommand() match = %v, want %v", gotMatch, tt.wantMatch)
			}
			if !reflect.DeepEqual(gotVars, tt.wantVars) {
				t.Errorf("matchCommand() vars = %v, want %v", gotVars, tt.wantVars)
			}
		})
	}
}

func TestCommandVariableResolution(t *testing.T) {
	e := NewTestEngine("")

	// Create _current.if
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	e.writeKeyValue(statePath, "$_room", "#placeholder_testroom")

	vars := map[string]string{
		"amount": "10",
		"item":   "sword",
	}
	e.SetCommandVariables(vars)
	defer e.SetCommandVariables(nil)

	// Test getVariable with command variables
	// We need to set context so getVariable works?
	// e.getVariable uses e.CurrentCommandVariables first.
	// So context might not matter for command variables match.
	val, ok := e.getVariable("$amount")
	if !ok || val != "10" {
		t.Errorf("getVariable($amount) = %v, %v; want 10, true", val, ok)
	}

	val, ok = e.getVariable("$item")
	if !ok || val != "sword" {
		t.Errorf("getVariable($item) = %v, %v; want sword, true", val, ok)
	}

	// Test that it doesn't find non-existent variables
	_, ok = e.getVariable("$nonexistent")
	if ok {
		t.Errorf("getVariable($nonexistent) found value, want false")
	}
}
