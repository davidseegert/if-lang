package ai

import (
	"fmt"
	"strings"

	"seegert.org/interactive-fiction/pkg/engine"
)

const (
	ProtocolVersion  = 1
	MaxRequestBytes  = 256 * 1024
	MaxCommandLength = 200
)

// EncodeRequest encodes an engine.AIRequest into IF Sidecar Protocol v1 plain text.
func EncodeRequest(req engine.AIRequest) (string, error) {
	if strings.TrimSpace(req.Input) == "" {
		return "", fmt.Errorf("missing input")
	}
	if strings.TrimSpace(req.Catalog) == "" {
		return "", fmt.Errorf("missing catalog")
	}

	var b strings.Builder
	if r := sanitizeScalar(req.Room); r != "" {
		b.WriteString("room: ")
		b.WriteString(r)
		b.WriteByte('\n')
	}
	if r := sanitizeScalar(req.Reason); r != "" {
		b.WriteString("reason: ")
		b.WriteString(r)
		b.WriteByte('\n')
	}
	writeBlock(&b, "input", req.Input)
	writeBlock(&b, "catalog", req.Catalog)
	if strings.TrimSpace(req.Context) != "" {
		writeBlock(&b, "context", req.Context)
	}
	if strings.TrimSpace(req.Prompt) != "" {
		writeBlock(&b, "prompt", req.Prompt)
	}

	out := b.String()
	if len(out) > MaxRequestBytes {
		return "", fmt.Errorf("encoded request exceeds max size (%d bytes)", MaxRequestBytes)
	}
	return out, nil
}

// ParseResponse validates stdout from if-ai. Empty output or "NONE" returns ("", true).
// Multi-line or overly long responses return ("", false).
func ParseResponse(raw string) (string, bool) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if s == "" || strings.EqualFold(s, "NONE") {
		return "", true
	}
	if strings.ContainsAny(s, "\n\r") {
		return "", false
	}
	if len(s) > MaxCommandLength {
		return "", false
	}
	return s, true
}

func writeBlock(b *strings.Builder, key, content string) {
	b.WriteString(key)
	b.WriteString(":\n")
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	if norm == "" {
		return
	}
	for _, line := range strings.Split(norm, "\n") {
		b.WriteString("    ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
}

func sanitizeScalar(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
	return strings.TrimSpace(s)
}
