package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatUnderlineSpacesAndTabs(t *testing.T) {
	got := FormatUnderline("  : unknown_word 1", 5, 17)
	want := "\t  : unknown_word 1\n\t    ~~~~~~~~~~~~\n"
	if got != want {
		t.Fatalf("mismatch:\nwant:\n%q\ngot:\n%q", want, got)
	}

	gotTab := FormatUnderline("\t: bad", 4, 7)
	wantTab := "\t\t: bad\n\t\t  ~~~\n"
	if gotTab != wantTab {
		t.Fatalf("tab mismatch:\nwant:\n%q\ngot:\n%q", wantTab, gotTab)
	}
}

func TestFormatDiagnosticWithFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "room.if")
	if err := os.WriteFile(p, []byte("Intro\n  : mud_say \"hi\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out := FormatDiagnostic("warning", "unsupported-mud", "MUD word unsupported", Span{
		File:     p,
		Line:     2,
		StartCol: 5,
		EndCol:   12,
	}, "rooms/room.if", nil)

	if !strings.Contains(out, "[warning] rooms/room.if:2:5 (unsupported-mud): MUD word unsupported\n") {
		t.Errorf("bad header:\n%s", out)
	}
	if !strings.Contains(out, "\t  : mud_say \"hi\"\n\t    ~~~~~~~\n") {
		t.Errorf("missing underline:\n%s", out)
	}
}
