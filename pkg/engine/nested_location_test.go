package engine

import (
	"strings"
	"testing"
)

func TestNestedLocationScopeAndWords(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": `Main room.
@ chest
    $ open false
    A chest.
    ! open
        : set $open true
        Chest opened.
    ! close
        : set $open false
        Chest closed.
@ drawer
    $ _location @chest
    $ open false
    A drawer.
    ! open
        : set $open true
        Drawer opened.
@ silver_key
    $ _location @drawer
    A silver key.
    ! take
        : player_take @silver_key
        Taken key.
@ coin
    $ _location @drawer
    A coin.
@ backpack
    A backpack.
`})
	e.initNewGame()
	room, _ := e.loadRoomAbstraction("#_main", true)
	run := func(input string) string {
		mockIO.Output = nil
		e.parseInputAbstraction(input, room)
		return strings.Join(mockIO.Output, "")
	}

	// Closed chest + closed drawer: the key is out of scope.
	if out := run("take silver key"); strings.Contains(out, "Taken key") {
		t.Errorf("key should be hidden in closed chest/drawer, got: %s", out)
	}
	// Open chest only: drawer still seals the key.
	if out := run("open chest"); !strings.Contains(out, "Chest opened") {
		t.Fatalf("open chest failed: %s", out)
	}
	if out := run("take silver key"); strings.Contains(out, "Taken key") {
		t.Errorf("key should be hidden in closed drawer, got: %s", out)
	}
	// Open drawer: now the whole chain is passable.
	if out := run("open drawer"); !strings.Contains(out, "Drawer opened") {
		t.Fatalf("open drawer failed: %s", out)
	}

	// Query words see the authored nesting.
	mockIO.Output = nil
	e.interpret(`
? = @drawer object_parent @silver_key
    PARENT_DRAWER
? object_inside @silver_key @chest
    INSIDE_CHEST
? = 2 object_count @drawer
    COUNT_TWO
: object_children_print @drawer
`)
	out := strings.Join(mockIO.Output, "")
	for _, want := range []string{"PARENT_DRAWER", "INSIDE_CHEST", "COUNT_TWO", "silver key", "coin"} {
		if !strings.Contains(out, want) {
			t.Errorf("query words missing %q in: %s", want, out)
		}
	}
	if strings.Contains(out, "silver_key") {
		t.Errorf("children print should display underscores as spaces, got: %s", out)
	}

	// Take everything out of the drawer: object_children pushes the
	// refs and %var pops the whole stack into its loop snapshot.
	e.interpret(`
%item object_children @drawer
    : player_take $item
`)
	if !e.playerHas("@coin") || !e.playerHas("@silver_key") {
		t.Fatal("take-all via %item object_children should collect coin and key")
	}

	// Drop-all: player_inventory pushes direct inventory refs for %var.
	e.interpret(`
%item player_inventory
    : player_drop $item
`)
	if e.playerHas("@coin") || e.playerHas("@silver_key") {
		t.Fatal("drop-all via %item player_inventory should drop coin and key")
	}

	// Take the key out of the drawer.
	if out := run("take silver key"); !strings.Contains(out, "Taken key") {
		t.Fatalf("take key failed: %s", out)
	}
	if !e.playerHas("@silver_key") {
		t.Fatal("player should have key after taking it")
	}

	// Put it back in the drawer (state now overrides the default).
	e.interpret(": object_move @silver_key @drawer")
	if got := e.effectiveParent(e.getObjectStateKey("@silver_key"), e.loadLocationState()); got != "#_main@drawer" {
		t.Errorf("key parent after object_move = %q, want #_main@drawer", got)
	}
	if e.playerHas("@silver_key") {
		t.Error("key in drawer in room should not count as possessed")
	}

	// Closing the chest seals the drawer (and the key) again.
	run("close chest")
	if out := run("take silver key"); strings.Contains(out, "Taken key") {
		t.Errorf("key should be hidden after closing chest, got: %s", out)
	}
	run("open chest")

	// Carried-container possession is transitive; the inventory
	// listing still shows top-level items only.
	e.interpret(": player_take @backpack")
	e.interpret(": object_move @silver_key @backpack")
	if !e.playerHas("@silver_key") {
		t.Error("key inside carried backpack should count as possessed")
	}
	mockIO.Output = nil
	e.interpret(": player_inventory_print")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "backpack") || strings.Contains(out, "silver_key") {
		t.Errorf("inventory should list backpack only, got: %s", out)
	}

	// Cycles are rejected: the backpack cannot go inside its own content.
	e.interpret(": object_move @backpack @silver_key")
	if got := e.effectiveParent(e.getObjectStateKey("@backpack"), e.loadLocationState()); got != "_inventory" {
		t.Errorf("cyclic object_move should be rejected, backpack parent = %q", got)
	}

	// Print format: amounts > 1 render as "name (xN)", singletons bare.
	e.interpret(": player_take @coin")
	e.interpret(": player_take @coin")
	e.interpret(": player_take @coin")
	mockIO.Output = nil
	e.interpret(": player_inventory_print")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "coin (x3)") {
		t.Errorf("expected 'coin (x3)' in inventory print, got: %s", out)
	}
	if strings.Contains(out, "backpack: 1") || strings.Contains(out, "coin: 3") {
		t.Errorf("print format should not use colon amounts, got: %s", out)
	}

	// Inventory display also renders underscores as spaces.
	e.interpret(": object_move @silver_key #_main")
	if out := run("take silver key"); !strings.Contains(out, "Taken key") {
		t.Fatalf("re-take key failed: %s", out)
	}
	mockIO.Output = nil
	e.interpret(": player_inventory_print")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "silver key") || strings.Contains(out, "silver_key") {
		t.Errorf("inventory should display 'silver key' with a space, got: %s", out)
	}
}
