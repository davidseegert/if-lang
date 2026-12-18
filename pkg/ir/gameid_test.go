package ir

import "testing"

func TestSanitizeGameID(t *testing.T) {
	cases := map[string]string{
		"":             "",
		"  neon-rain ": "neon-rain",
		"Batavia":      "Batavia",
		"my game!":     "my-game",
		"  a@@b  ":     "a-b",
	}
	for in, want := range cases {
		if got := SanitizeGameID(in); got != want {
			t.Errorf("SanitizeGameID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEffectiveGameID(t *testing.T) {
	proj := &GameProject{Config: map[string]string{"_id": "neon-rain", "_title": "Neon Rain"}}
	if got := EffectiveGameID(proj); got != "neon-rain" {
		t.Fatalf("explicit id = %q, want neon-rain", got)
	}

	fallback := &GameProject{Config: map[string]string{"_title": "No ID Game", "_language": "EN", "_start_room": "#_main"}, GameDir: "data"}
	id1 := EffectiveGameID(fallback)
	id2 := EffectiveGameID(fallback)
	if len(id1) != 8 {
		t.Fatalf("fallback id length = %d (%q), want 8-char hash", len(id1), id1)
	}
	if id1 != id2 {
		t.Fatalf("fallback id not stable: %q vs %q", id1, id2)
	}
	if id1 == EffectiveGameID(&GameProject{Config: map[string]string{"_title": "Other Game", "_language": "EN", "_start_room": "#_main"}, GameDir: "data"}) {
		t.Fatalf("fallback hash collided for different titles")
	}
}
