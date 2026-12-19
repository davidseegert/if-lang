//go:build !js

package engine

import (
	"strings"
	"testing"
)

func TestTagsSwitchStripsOutputCommands(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"config.if":      "$ _tags false\n",
		"rooms/_main.if": "Hello <#red#>red<#/red#> <#bold#>bold<#/bold#>.\n<#image foo.png#>\n",
	})
	e.initNewGame()
	out := strings.Join(mockIO.Output, "")
	if strings.Contains(out, "<#") {
		t.Fatalf("expected all tags stripped when _tags=false, got %q", out)
	}
	if out != "Hello red bold.\n" {
		t.Fatalf("unexpected stripped output %q", out)
	}
}

func TestTagsDefaultOnPassesPresentationCommands(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"rooms/_main.if": "Hello <#red#>red<#/red#>!\n",
	})
	e.initNewGame()
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "<#red#>red<#/red#>") {
		t.Fatalf("expected style tags in output, got %q", out)
	}
	if filtered := FilterProtocol(out); filtered != "Hello red!\n" {
		t.Fatalf("FilterProtocol = %q", filtered)
	}
}
