package engine

import (
	"strings"
	"testing"
)

func TestPlayerObjectAndActorSwapping(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"objects/_player.if": `@ _player
    $ _location #office
    $ _name "Detective"
    A sharp-eyed investigator.
`,
		"rooms/office.if": `Office.
@ alice
    $ _name "Alice"
    $ _open false
    Alice stands by the desk.
@ notebook
    $ _location @alice
    A leather notebook.
! check
    ROOM $_room PLAYER $_player NAME $_player_name HAS_NOTE ..
    : print player_has @notebook
    HAS_BAR ..
    : print player_has @crowbar
! swap_alice
    : player_set @alice
! swap_bob
    : player_set @bob
! take_self
    : player_take $_player
! hide_self
    : object_hide $_player
! move_self_hidden
    : object_move $_player #_hidden
! swap_hidden
    : player_set @ghost
`,
		"rooms/alley.if": `Alley.
@ bob
    $ _name "Bob"
    $ _open false
    Bob leans against the wall.
@ crowbar
    $ _location @bob
    A rusty crowbar.
! check
    ROOM $_room PLAYER $_player NAME $_player_name HAS_NOTE ..
    : print player_has @notebook
    HAS_BAR ..
    : print player_has @crowbar
! swap_alice
    : player_set @alice
! swap_default
    : player_set @_player
`,
		"objects/ghost.if": `@ ghost
    A hidden ghost.
`,
	})

	e.initNewGame()
	initOut := strings.Join(mockIO.Output, "")
	if !strings.Contains(initOut, "Office.") {
		t.Fatalf("expected @_player $_location #office to start in Office, got %q", initOut)
	}
	if strings.Contains(initOut, "A sharp-eyed investigator.") {
		t.Fatalf("active @_player should be skipped by _describe_room_objects, got %q", initOut)
	}

	// Default @_player state
	mockIO.Output = nil
	e.RunTurn("check")
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "ROOM #office PLAYER @_player NAME Detective HAS_NOTE false") {
		t.Fatalf("default player check unexpected: %q", out)
	}

	// Swap to @alice (same room, inherits @notebook)
	mockIO.Output = nil
	e.RunTurn("swap_alice")
	mockIO.Output = nil
	e.RunTurn("check")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "ROOM #office PLAYER @alice NAME Alice HAS_NOTE true") {
		t.Fatalf("alice check unexpected: %q", out)
	}

	// Swap to @bob (different room #alley -> transitions room, inherits @crowbar, leaves @notebook with @alice)
	mockIO.Output = nil
	e.RunTurn("swap_bob")
	swapOut := strings.Join(mockIO.Output, "")
	if !strings.Contains(swapOut, "Alley.") {
		t.Fatalf("expected room transition to Alley on player_set @bob, got %q", swapOut)
	}
	if strings.Contains(swapOut, "Bob leans against the wall.") {
		t.Fatalf("active player @bob should be excluded from room object descriptions, got %q", swapOut)
	}

	mockIO.Output = nil
	e.RunTurn("check")
	out = strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "ROOM #alley PLAYER @bob NAME Bob HAS_NOTE false") || !strings.Contains(out, "HAS_BAR true") {
		t.Fatalf("bob check unexpected: %q", out)
	}

	// Swap back to @alice and verify guardrails
	e.RunTurn("swap_alice")
	for _, cmd := range []string{"take_self", "hide_self", "move_self_hidden", "swap_hidden"} {
		mockIO.Output = nil
		e.RunTurn(cmd)
		if !strings.Contains(strings.Join(mockIO.Output, ""), "ERROR") {
			t.Errorf("command %q expected guardrail ERROR, got %q", cmd, strings.Join(mockIO.Output, ""))
		}
	}
}

func TestMudPlayersHereAndDescribeRoomPlayers(t *testing.T) {
	_, _, _, newPlayer := setupSharedMudGame(t, map[string]string{
		"config.if": "$ _mud_describe_room_players false\n",
		"rooms/_main.if": `Plaza.
! who
    HERE: ..
    %p mud_players_here
        $p ..
! look
    : look
`,
	})

	alice, aliceIO := newPlayer("Alice")
	_, _ = newPlayer("Bob")

	// _mud_describe_room_players false suppresses automatic "Bob is in the room."
	aliceIO.reset()
	alice.RunTurn("look")
	if strings.Contains(aliceIO.text(), "Bob") {
		t.Fatalf("expected _mud_describe_room_players false to suppress auto player listing, got %q", aliceIO.text())
	}

	// mud_players_here lists Bob (excluding Alice)
	aliceIO.reset()
	alice.RunTurn("who")
	if !strings.Contains(aliceIO.text(), "Bob") || strings.Contains(aliceIO.text(), "Alice") {
		t.Fatalf("mud_players_here unexpected output: %q", aliceIO.text())
	}
}
