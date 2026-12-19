package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/davidseegert/if-lang/pkg/engine"
)

func TestEncodeRequestAndParseResponse(t *testing.T) {
	req := engine.AIRequest{
		Room:    "bank",
		Reason:  "unknown_command",
		Input:   "grab lantern",
		Catalog: "!look\n\n@lamp!take",
		Context: "Focus: @lamp",
		Prompt:  "Keep it canonical.",
	}
	encoded, err := EncodeRequest(req)
	if err != nil {
		t.Fatalf("EncodeRequest error: %v", err)
	}
	for _, want := range []string{
		"room: bank\n",
		"reason: unknown_command\n",
		"input:\n    grab lantern\n",
		"catalog:\n    !look\n    \n    @lamp!take\n",
		"context:\n    Focus: @lamp\n",
		"prompt:\n    Keep it canonical.\n",
	} {
		if !strings.Contains(encoded, want) {
			t.Errorf("encoded request missing %q:\n%s", want, encoded)
		}
	}

	if cmd, ok := ParseResponse("@lamp!take\n"); !ok || cmd != "@lamp!take" {
		t.Errorf("ParseResponse ok case: cmd=%q ok=%v", cmd, ok)
	}
	if cmd, ok := ParseResponse("NONE\n"); !ok || cmd != "" {
		t.Errorf("ParseResponse NONE: cmd=%q ok=%v", cmd, ok)
	}
	if cmd, ok := ParseResponse("  \n"); !ok || cmd != "" {
		t.Errorf("ParseResponse empty: cmd=%q ok=%v", cmd, ok)
	}
	if _, ok := ParseResponse("line1\nline2"); ok {
		t.Errorf("expected multi-line response to be rejected")
	}
	if _, ok := ParseResponse(strings.Repeat("a", MaxCommandLength+1)); ok {
		t.Errorf("expected oversized response to be rejected")
	}
}

func TestDiscoverHostConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "ai.if")
	fakeBin := filepath.Join(dir, "if-ai")
	if runtime.GOOS == "windows" {
		fakeBin += ".exe"
	}
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	cfgContent := strings.Join([]string{
		`' Host config`,
		`$ _mode "fallback"`,
		`$ _timeout 7500`,
		`$ provider "openai"`,
		`$ api_key "secret-ignored-by-host"`,
		`$ system_prompt`,
		`    | Custom multi-line prompt`,
		`    | Line 2`,
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("IF_AI_CONFIG", cfgPath)
	t.Setenv("IF_AI_BIN", "")
	t.Setenv("IF_AI_MODE", "")
	t.Setenv("IF_AI_TIMEOUT", "")

	cfg := DiscoverHostConfig()
	if cfg.Mode != engine.AIModeFallback {
		t.Errorf("Mode = %q, want fallback", cfg.Mode)
	}
	if cfg.TimeoutMs != 7500 {
		t.Errorf("TimeoutMs = %d, want 7500", cfg.TimeoutMs)
	}
	if cfg.BinPath != fakeBin {
		t.Errorf("BinPath = %q, want %q", cfg.BinPath, fakeBin)
	}

	// Env override
	t.Setenv("IF_AI_MODE", "always")
	cfg = DiscoverHostConfig()
	if cfg.Mode != engine.AIModeAlways {
		t.Errorf("env override Mode = %q, want always", cfg.Mode)
	}
}

func TestClientSubprocessExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test skipped on windows")
	}

	dir := t.TempDir()
	writeScript := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. Echoes valid command & verifies flags passed
	okBin := writeScript("ok-ai", `
cat >/dev/null
echo "@lamp!take"
`)
	client := NewClient(HostConfig{BinPath: okBin, Mode: engine.AIModeFallback, TimeoutMs: 2000})
	res, err := client.Resolve(context.Background(), engine.AIRequest{
		Input:   "grab lantern",
		Catalog: "@lamp!take",
	})
	if err != nil {
		t.Fatalf("Resolve ok failed: %v", err)
	}
	if res.Command != "@lamp!take" {
		t.Errorf("Command = %q, want @lamp!take", res.Command)
	}

	// 2. Non-zero exit captures human-readable stderr
	errBin := writeScript("err-ai", `
cat >/dev/null
echo "Wrong version: expected 1" >&2
exit 2
`)
	errClient := NewClient(HostConfig{BinPath: errBin, Mode: engine.AIModeFallback, TimeoutMs: 2000})
	res, err = errClient.Resolve(context.Background(), engine.AIRequest{
		Input:   "grab lantern",
		Catalog: "@lamp!take",
	})
	if err == nil {
		t.Fatalf("expected error on non-zero exit")
	}
	if !strings.Contains(res.Stderr, "Wrong version") {
		t.Errorf("Stderr = %q, want diagnostic message", res.Stderr)
	}

	// 3. Multi-line output rejected
	badBin := writeScript("bad-ai", `
cat >/dev/null
printf "@lamp!take\n@door!open\n"
`)
	badClient := NewClient(HostConfig{BinPath: badBin, Mode: engine.AIModeFallback, TimeoutMs: 2000})
	if _, err := badClient.Resolve(context.Background(), engine.AIRequest{
		Input:   "grab lantern",
		Catalog: "@lamp!take",
	}); err == nil {
		t.Fatalf("expected error on multi-line stdout")
	}

	// 4. Timeout kills hung sidecar
	slowBin := writeScript("slow-ai", `
exec sleep 5
`)
	slowClient := NewClient(HostConfig{BinPath: slowBin, Mode: engine.AIModeFallback, TimeoutMs: 100})
	if _, err := slowClient.Resolve(context.Background(), engine.AIRequest{
		Input:     "grab lantern",
		Catalog:   "@lamp!take",
		TimeoutMs: 100,
	}); err == nil {
		t.Fatalf("expected timeout error")
	}
}

func TestEndToEndWithRealIfAIBinary(t *testing.T) {
	ifAIDir, err := filepath.Abs(filepath.Join("..", "..", "..", "if-ai"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ifAIDir, "go.mod")); err != nil {
		t.Skipf("if-ai module not found at %s", ifAIDir)
	}

	dir := t.TempDir()
	binPath := filepath.Join(dir, "if-ai")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}

	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	buildCmd.Dir = ifAIDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build if-ai: %v\n%s", err, string(out))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"@merchant!sell 3 apple for 50"}}]}`))
	}))
	defer srv.Close()

	cfgPath := filepath.Join(dir, "ai.if")
	cfgContent := strings.Join([]string{
		`$ _mode "fallback"`,
		`$ _timeout 3000`,
		`$ provider "openai"`,
		`$ url "` + srv.URL + `"`,
		`$ model "local-test"`,
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	client := NewClient(HostConfig{
		BinPath:    binPath,
		ConfigPath: cfgPath,
		Mode:       engine.AIModeFallback,
		TimeoutMs:  3000,
	})
	res, err := client.Resolve(context.Background(), engine.AIRequest{
		Room:    "shop",
		Reason:  "unknown_command",
		Input:   "offer the merchant 3 apples for 50 gold",
		Catalog: "!look\n@merchant!sell <number$amount:1..99> <object$item> for <number$price>",
	})
	if err != nil {
		t.Fatalf("end-to-end Resolve failed: %v (stderr=%q)", err, res.Stderr)
	}
	if res.Command != "@merchant!sell 3 apple for 50" {
		t.Errorf("Command = %q, want %q", res.Command, "@merchant!sell 3 apple for 50")
	}
}
