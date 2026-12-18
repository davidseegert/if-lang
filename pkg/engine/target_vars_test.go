package engine

import "testing"

func TestTargetFlagSystemVars(t *testing.T) {
	e := NewTestEngine("")

	check := func(name, want string) {
		t.Helper()
		got, ok := e.getVariable(name)
		if !ok {
			t.Fatalf("%s not defined", name)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}

	// Go engine in single-player mode.
	check("$_go", "true")
	check("$_mud", "false")
	for _, name := range []string{"$_js", "$_c", "$_z", "$_glulx"} {
		check(name, "false")
	}

	// MUD mode reports $_mud, not $_go (one-hot target flags).
	e.MudMode = true
	check("$_go", "false")
	check("$_mud", "true")
	for _, name := range []string{"$_js", "$_c", "$_z", "$_glulx"} {
		check(name, "false")
	}
}
