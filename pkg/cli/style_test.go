package cli

import (
	"strings"
	"testing"
)

func TestStyleRendererANSI(t *testing.T) {
	t.Setenv("IF_COLOR", "1")
	t.Setenv("NO_COLOR", "")
	r := newStyleRenderer()
	out, ok := r.render("Hello <#red#>red<#/red#>!")
	if !ok {
		t.Fatal("expected output")
	}
	if !strings.Contains(out, "Hello ") || !strings.Contains(out, "\x1b[0;31;49mred") || !strings.Contains(out, "\x1b[0;39;49m!") {
		t.Fatalf("unexpected ANSI rendering: %q", out)
	}

	out, ok = r.render("<#bg_blue#><#bold#>X<#/bold#><#/bg_blue#>")
	if !ok || !strings.Contains(out, "\x1b[0;1;39;44m") || !strings.Contains(out, "\x1b[0;39;49m") {
		t.Fatalf("unexpected combined ANSI rendering: %q", out)
	}

	// Protocol-only chunk changes state but produces no visible text/newline.
	out, visible := r.render("<#style_reset#>")
	if visible || out != "\x1b[0;39;49m" {
		t.Fatalf("style_reset-only chunk should only emit SGR: %q %v", out, visible)
	}

	// Media/custom tags are dropped; surrounding text is retained.
	out, ok = r.render("A <#image foo.png#> B")
	if !ok || out != "A  B" {
		t.Fatalf("media tag should be dropped: %q %v", out, ok)
	}
}

func TestStyleRendererNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	r := newStyleRenderer()
	out, visible := r.render("Hello <#red#>red<#/red#>!")
	if !visible || out != "Hello red!" {
		t.Fatalf("NO_COLOR should strip tags/ANSI, got %q %v", out, visible)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("unexpected ANSI escape: %q", out)
	}
}
