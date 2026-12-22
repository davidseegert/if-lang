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

func TestProtocolTokenExpandsEmbeddedVariables(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"variables.if":   "$ cash 500\n$ day 3\n$ city \"aldenmark\"\n",
		"rooms/_main.if": "<# state $cash $day $city #>\nvisible\n",
	})
	e.initNewGame()
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, "<# state 500 3 aldenmark #>") {
		t.Fatalf("expected embedded variables expanded inside protocol token, got %q", out)
	}
	if filtered := FilterProtocol(out); filtered != "\nvisible\n" {
		t.Fatalf("FilterProtocol = %q, want payload fully inside tag", filtered)
	}
}

func TestProtocolTokenPreservesLiteralQuotesAndUnquotesVariables(t *testing.T) {
	e, mockIO := setupTempGame(t, map[string]string{
		"variables.if":   "$ msg \"hello world\"\n",
		"rooms/_main.if": "<# image \"hero portrait.png\" #>\n<# say $msg #>\n",
	})
	e.initNewGame()
	out := strings.Join(mockIO.Output, "")
	if !strings.Contains(out, `<# image "hero portrait.png" #>`) {
		t.Fatalf("expected literal quotes preserved inside protocol token, got %q", out)
	}
	if !strings.Contains(out, `<# say hello world #>`) {
		t.Fatalf("expected variable string value unquoted inside protocol token, got %q", out)
	}
}
