package engine

import (
	"os"
	"strconv"
	"testing"
)

func TestInventoryCommands(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	// Ensure cleanup of state
	currentSavePath := e.getCurrentFilePath()
	defer os.Remove(currentSavePath)

	// Helper to check inventory value via _current.if
	checkInventory := func(item string, expected int) {
		key := item + "$_amount"
		val, ok := e.readKeyValue(currentSavePath, key)

		if !ok && expected == 0 {
			return // Not present is equivalent to 0
		}
		if !ok {
			t.Errorf("Item %s not found in state (key: %s), expected %d", item, key, expected)
			return
		}
		num, err := strconv.Atoi(val)
		if err != nil {
			t.Errorf("Failed to parse inventory value for %s: %v", item, err)
			return
		}
		if num != expected {
			t.Errorf("Expected inventory count for %s to be %d, got %d", item, expected, num)
		}
	}

	// Test 1: Take item (starts at 0)
	e.clearStack()
	e.stackPush("@apple")
	e.executeScriptWord(NewToken("player_take", 1, 12))
	checkInventory("@apple", 1)

	// Test 2: Take item again (increment)
	e.clearStack()
	e.stackPush("@apple")
	e.executeScriptWord(NewToken("player_take", 1, 12))
	checkInventory("@apple", 2)

	// Test 3: Use item (decrement)
	e.clearStack()
	e.stackPush("@apple")
	e.executeScriptWord(NewToken("player_use", 1, 11))
	checkInventory("@apple", 1)

	// Test 4: Use item to zero
	e.clearStack()
	e.stackPush("@apple")
	e.executeScriptWord(NewToken("player_use", 1, 11))
	checkInventory("@apple", 0)

	// Test 5: Use item below zero (stay at zero)
	e.clearStack()
	e.stackPush("@apple")
	e.executeScriptWord(NewToken("player_use", 1, 11))
	checkInventory("@apple", 0)
}
