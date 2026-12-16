package engine

import (
	"os"
	"testing"
)

func TestConditionalParsing(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords() // Required for ? = ... evaluation

	// Setup shared state path
	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	// Test Case 1: Variable is TRUE (1)
	t.Run("Condition True", func(t *testing.T) {
		roomName := "cond_room_true"
		// Set state
		e.writeKeyValue(statePath, "$_room", "#"+roomName)
		e.SetScriptContext("#"+roomName, "")

		// Load room
		room, ok := e.loadRoomAbstraction("#"+roomName, true)
		if !ok {
			t.Fatalf("Failed to parse room")
		}

		found := false
		for _, obj := range room.Objects {
			if obj.Name == "visible_obj" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected 'visible_obj' to be present when condition is true")
		}
	})

	// Test Case 2: Variable is FALSE (0)
	t.Run("Condition False", func(t *testing.T) {
		roomName := "cond_room_false"
		e.writeKeyValue(statePath, "$_room", "#"+roomName)
		e.SetScriptContext("#"+roomName, "")

		room, ok := e.loadRoomAbstraction("#"+roomName, true)
		if !ok {
			t.Fatalf("Failed to parse room")
		}

		found := false
		for _, obj := range room.Objects {
			if obj.Name == "hidden_obj" {
				found = true
				break
			}
		}
		if found {
			t.Errorf("Expected 'hidden_obj' to be ABSENT when condition is false")
		}
	})

	// Test Case 3: Nested indentations
	t.Run("Nested Skipping", func(t *testing.T) {
		roomName := "cond_room_nested"
		e.writeKeyValue(statePath, "$_room", "#"+roomName)
		e.SetScriptContext("#"+roomName, "")

		room, ok := e.loadRoomAbstraction("#"+roomName, true)
		if !ok {
			t.Fatalf("Failed to parse room")
		}

		foundOuter := false
		foundNested := false
		for _, obj := range room.Objects {
			if obj.Name == "outer_obj" {
				foundOuter = true
			}
			if obj.Name == "nested_obj" {
				foundNested = true
			}
		}

		if !foundOuter {
			t.Errorf("Expected 'outer_obj' to be present")
		}
		if foundNested {
			t.Errorf("Expected 'nested_obj' to be skipped")
		}
	})

	// Test Case 4: Not-defined variable (should default to 0 and skip)
	t.Run("Undefined Variable", func(t *testing.T) {
		roomName := "cond_room_undefined"
		e.writeKeyValue(statePath, "$_room", "#"+roomName)
		e.SetScriptContext("#"+roomName, "")

		room, ok := e.loadRoomAbstraction("#"+roomName, true)
		if !ok {
			t.Fatalf("Failed to parse room")
		}

		for _, obj := range room.Objects {
			if obj.Name == "hidden_obj" {
				t.Errorf("Expected 'hidden_obj' to be skipped")
			}
		}
	})

	// Test Case 5: State Override (Saved variable overrides file default)
	t.Run("State Override", func(t *testing.T) {
		roomName := "cond_room_override"

		// Write state with test=1 (using qualified key format #room$test)
		e.writeKeyValue(statePath, "#"+roomName+"$test", "1")
		e.writeKeyValue(statePath, "$_room", "#"+roomName)
		e.SetScriptContext("#"+roomName, "")

		room, ok := e.loadRoomAbstraction("#"+roomName, true)
		if !ok {
			t.Fatalf("Failed to parse room")
		}

		found := false
		for _, obj := range room.Objects {
			if obj.Name == "override_obj" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected 'override_obj' to be present (state should override file default)")
		}
	})

	// Test Case 6: Room Object Variable Override (@obj$var)
	t.Run("Room Object Variable Override", func(t *testing.T) {
		roomName := "cond_room_obj_override"

		// Write state override: #room@box$status open
		key := "#" + roomName + "@box$status"
		e.writeKeyValue(statePath, key, "\"open\"")
		e.writeKeyValue(statePath, "$_room", "#"+roomName)
		e.SetScriptContext("#"+roomName, "")

		room, ok := e.loadRoomAbstraction("#"+roomName, true)
		if !ok {
			t.Fatalf("Failed to parse room")
		}

		found := false
		for _, obj := range room.Objects {
			if obj.Name == "content" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected 'content' to be present (state should override object variable)")
		}
	})
}

func TestRecursionHandling(t *testing.T) {
	e := NewTestEngine("")
	e.RegisterWords()

	statePath := e.getCurrentFilePath()
	defer os.Remove(statePath)

	roomName := "recursion"
	e.writeKeyValue(statePath, "$_room", "#"+roomName)
	e.SetScriptContext("#"+roomName, "")

	room, ok := e.loadRoomAbstraction("#"+roomName, true)
	if !ok {
		t.Fatalf("Failed to load recursion room")
	}

	if len(room.Objects) != 2 {
		t.Errorf("Expected 2 objects, got %d", len(room.Objects))
	}
}

func TestStackedObjectAliases(t *testing.T) {
	e := NewTestEngine("")

	content := "Room.\n\n" +
		"@ regenschirm, black < takeable\n" +
		"@ umbrella, black\n" +
		"@ brolly, black\n" +
		"    A black umbrella.\n" +
		"    $ shiny 0\n\n" +
		"    ! take\n" +
		"        Taken.\n"
	room, ok := e.loadFileAbstraction(content, "_main", false)
	if !ok {
		t.Fatalf("Failed to parse abstraction")
	}
	if len(room.Objects) != 1 {
		t.Fatalf("Expected stacked @ lines to form 1 object, got %d", len(room.Objects))
	}
	obj := room.Objects[0]
	// Canonical = the first header line.
	if obj.Name != "regenschirm" {
		t.Errorf("Expected canonical name regenschirm, got %q", obj.Name)
	}
	if obj.Parent != "takeable" {
		t.Errorf("Expected parent takeable, got %q", obj.Parent)
	}
	if len(obj.Alts) != 3 {
		t.Fatalf("Expected 3 alternatives, got %d", len(obj.Alts))
	}
	wantPrimaries := []string{"regenschirm", "umbrella", "brolly"}
	for i, want := range wantPrimaries {
		if obj.Alts[i].Primary != want {
			t.Errorf("Alt %d: expected primary %q, got %q", i, want, obj.Alts[i].Primary)
		}
	}
	if len(obj.Commands) != 1 {
		t.Errorf("Expected shared ! take command on the merged object, got %d commands", len(obj.Commands))
	}
	if obj.Variables["shiny"] != "0" {
		t.Errorf("Expected shared $shiny variable, got %q", obj.Variables["shiny"])
	}
	for _, ref := range []string{"brolly", "umbrella", "regenschirm"} {
		if !objectMatchesRef(obj, ref) {
			t.Errorf("Expected objectMatchesRef true for %q", ref)
		}
	}
	if objectMatchesRef(obj, "nope") {
		t.Error("Expected objectMatchesRef false for unknown name")
	}

	// Without a < parent header, the first stacked header is canonical.
	content2 := "@ firsty\n@ secondy\n    Body.\n"
	room2, ok := e.loadFileAbstraction(content2, "_main", false)
	if !ok || len(room2.Objects) != 1 {
		t.Fatalf("Expected 1 merged object (ok=%v, objects=%d)", ok, len(room2.Objects))
	}
	if room2.Objects[0].Name != "firsty" {
		t.Errorf("Expected first header canonical without parent, got %q", room2.Objects[0].Name)
	}
}
