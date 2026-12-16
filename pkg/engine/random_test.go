package engine

import (
	"testing"
)

func TestRandomCommand(t *testing.T) {
	e := NewTestEngine("")
	// Ensure stack is clear (new engine starts clear, but good for form)
	e.clearStack()

	// Check if random word exists
	if _, ok := e.Words["random"]; !ok {
		t.Fatal("random word not found")
	}

	// Test 1: Random 1 1 -> should be 1
	e.stackPushInteger(1)
	e.stackPushInteger(1)
	e.Words["random"](e)
	if len(e.Stack) != 1 {
		t.Fatalf("Expected stack size 1, got %d", len(e.Stack))
	}
	val := e.stackPopInteger()
	if val != 1 {
		t.Errorf("Random 1 1 should be 1, got %d", val)
	}

	// Test 2: Random 1 10 -> in range [1, 10]
	for i := 0; i < 100; i++ {
		e.stackPushInteger(1)
		e.stackPushInteger(10)
		e.Words["random"](e)
		val = e.stackPopInteger()
		if val < 1 || val > 10 {
			t.Errorf("Random 1 10 produced out of range value: %d", val)
		}
	}

	// Test 3: Random 10 1 -> in range [1, 10] (swap check)
	for i := 0; i < 100; i++ {
		e.stackPushInteger(10)
		e.stackPushInteger(1)
		e.Words["random"](e)
		val = e.stackPopInteger()
		if val < 1 || val > 10 {
			t.Errorf("Random 10 1 produced out of range value: %d", val)
		}
	}

	// Test 4: Random -5 5 -> in range [-5, 5]
	for i := 0; i < 100; i++ {
		e.stackPushInteger(-5)
		e.stackPushInteger(5)
		e.Words["random"](e)
		val = e.stackPopInteger()
		if val < -5 || val > 5 {
			t.Errorf("Random -5 5 produced out of range value: %d", val)
		}
	}
}
