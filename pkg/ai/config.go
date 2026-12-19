package ai

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/engine"
)

const (
	DefaultTimeoutMs     = 5000
	DefaultMaxConcurrent = 8
)

// HostConfig holds host-side AI settings loaded from ai.if and environment variables.
// Provider-specific settings (URL, model, API keys) are ignored by the host and
// read directly by the if-ai executable.
type HostConfig struct {
	ConfigPath    string
	BinPath       string
	Mode          engine.AIMode
	TimeoutMs     int
	MaxConcurrent int
}

// DiscoverHostConfig locates ai.if and the if-ai executable using user/host
// configuration only (never game data).
func DiscoverHostConfig() HostConfig {
	cfg := HostConfig{
		Mode:          engine.AIModeOff,
		TimeoutMs:     DefaultTimeoutMs,
		MaxConcurrent: DefaultMaxConcurrent,
	}

	exeDir := executableDir()

	// 1. Locate ai.if
	cfgPath := findConfigPath(exeDir)
	cfg.ConfigPath = cfgPath

	kv := make(map[string]string)
	if cfgPath != "" {
		if data, err := os.ReadFile(cfgPath); err == nil {
			kv = parseIFHostConfig(string(data))
		}
	}

	if v := kv["_mode"]; v != "" {
		if m, ok := engine.ParseAIMode(v); ok {
			cfg.Mode = m
		}
	}
	if v := kv["_timeout"]; v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			cfg.TimeoutMs = n
		}
	}
	if v := kv["_max_concurrent"]; v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			cfg.MaxConcurrent = n
		}
	}

	binSetting := strings.TrimSpace(kv["_bin"])

	// 2. Environment overrides
	if v := strings.TrimSpace(os.Getenv("IF_AI_MODE")); v != "" {
		if m, ok := engine.ParseAIMode(v); ok {
			cfg.Mode = m
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_AI_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.TimeoutMs = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_AI_MAX_CONCURRENT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxConcurrent = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("IF_AI_BIN")); v != "" {
		binSetting = v
	}

	// 3. Locate if-ai executable
	cfg.BinPath = findBinaryPath(binSetting, exeDir, cfgPath)
	return cfg
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func findConfigPath(exeDir string) string {
	if envPath := strings.TrimSpace(os.Getenv("IF_AI_CONFIG")); envPath != "" {
		if fileExists(envPath) {
			return envPath
		}
		return envPath
	}
	if exeDir != "" {
		cand := filepath.Join(exeDir, "ai.if")
		if fileExists(cand) {
			return cand
		}
	}
	if fileExists("ai.if") {
		if abs, err := filepath.Abs("ai.if"); err == nil {
			return abs
		}
		return "ai.if"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cand := filepath.Join(home, ".config", "if", "ai.if")
		if fileExists(cand) {
			return cand
		}
	}
	return ""
}

func findBinaryPath(configured string, exeDir string, cfgPath string) string {
	if configured != "" {
		// Relative paths resolve against config dir first, then exe dir, then PATH.
		if !filepath.IsAbs(configured) {
			if cfgPath != "" {
				cand := filepath.Join(filepath.Dir(cfgPath), configured)
				if fileExists(cand) {
					return cand
				}
			}
			if exeDir != "" {
				cand := filepath.Join(exeDir, configured)
				if fileExists(cand) {
					return cand
				}
			}
		}
		if fileExists(configured) {
			return configured
		}
		if found, err := exec.LookPath(configured); err == nil {
			return found
		}
		return ""
	}

	binName := "if-ai"
	if runtime.GOOS == "windows" {
		binName = "if-ai.exe"
	}

	if exeDir != "" {
		cand := filepath.Join(exeDir, binName)
		if fileExists(cand) {
			return cand
		}
	}
	if cfgPath != "" {
		cand := filepath.Join(filepath.Dir(cfgPath), binName)
		if fileExists(cand) {
			return cand
		}
	}
	if found, err := exec.LookPath(binName); err == nil {
		return found
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func parseIFHostConfig(content string) map[string]string {
	out := make(map[string]string)
	raw := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(raw, "\n")

	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			i++
			continue
		}
		declIndent := leadingHostIndent(line)
		tokens := tokenizeIFConfigLine(trimmed)
		if len(tokens) < 2 || tokens[0] != "$" {
			i++
			continue
		}
		key := strings.TrimPrefix(tokens[1], "$")
		i++

		if len(tokens) >= 3 {
			val := strings.Join(tokens[2:], " ")
			if unquoted, err := strconv.Unquote(val); err == nil {
				val = unquoted
			}
			out[key] = val
			continue
		}

		// Multi-line block (skip/collect cleanly so sidecar multi-line keys like `$ system_prompt` parse cleanly)
		var blockLines []string
		for i < len(lines) {
			bl := lines[i]
			blTrim := strings.TrimSpace(bl)
			if blTrim == "" {
				if hasMoreIndentedHostLines(lines, i+1, declIndent) {
					blockLines = append(blockLines, "")
					i++
					continue
				}
				i++
				break
			}
			if leadingHostIndent(bl) <= declIndent {
				break
			}
			if strings.HasPrefix(blTrim, "|") {
				rest := blTrim[1:]
				if strings.HasPrefix(rest, " ") {
					rest = rest[1:]
				} else if strings.HasPrefix(rest, "\u00a0") {
					rest = strings.TrimPrefix(rest, "\u00a0")
				}
				blockLines = append(blockLines, rest)
			} else if !strings.HasPrefix(blTrim, "'") {
				blockLines = append(blockLines, blTrim)
			}
			i++
		}
		out[key] = strings.Join(blockLines, "\n")
	}
	return out
}

func leadingHostIndent(line string) int {
	n := 0
	for i := 0; i < len(line); i++ {
		if line[i] == ' ' {
			n++
		} else if line[i] == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func hasMoreIndentedHostLines(lines []string, start int, declIndent int) bool {
	for j := start; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == "" {
			continue
		}
		return leadingHostIndent(lines[j]) > declIndent
	}
	return false
}

func tokenizeIFConfigLine(line string) []string {
	var tokens []string
	var cur strings.Builder
	inQuote := false
	escaped := false

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			cur.WriteByte(ch)
			continue
		}
		if !inQuote && ch == '\'' {
			break
		}
		if !inQuote && (ch == ' ' || ch == '\t') {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}
