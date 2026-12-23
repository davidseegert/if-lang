package lint

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLintChoiceAutoKeyValidation(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	if err := os.MkdirAll(roomsDir, 0755); err != nil {
		t.Fatal(err)
	}

	valid := `Hall.
! menu
    > Pick:
      0.open_door Open door
        OK
      0.go-away Go away
        BYE
      0.5 Half
        HALF
      0 Plain
        PLAIN
`
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(valid), 0644)
	idx := NewIndex(tmpDir)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid choice keys, got %+v", diags)
	}

	invalid := `Hall.
! menu
    > Pick:
      0. Empty id
        A
      0.bad.id Dotted id
        B
      0.1abc Digit start
        C
`
	_ = os.WriteFile(filepath.Join(roomsDir, "_main.if"), []byte(invalid), 0644)
	idx2 := NewIndex(tmpDir)
	diags2, err := idx2.ValidateWorkspace()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	count := 0
	for _, d := range diags2 {
		if d.Code == "invalid-choice-key" {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("expected 3 invalid-choice-key diagnostics, got %d: %+v", count, diags2)
	}
}
