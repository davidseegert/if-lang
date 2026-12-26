package ir

import (
	"fmt"
	"hash/fnv"
	"path/filepath"
	"strings"
)

// SanitizeGameID normalizes a game identifier for safe use in storage keys and
// generated file names. It keeps letters, digits, underscores, hyphens, and
// dots; other characters become a single hyphen. Returns "" if nothing remains.
func SanitizeGameID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// FallbackGameID returns a stable 8-character hash derived from seed parts.
// Used when a project does not set $ _id in config.if.
func FallbackGameID(seed ...string) string {
	h := fnv.New32a()
	for i, part := range seed {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte(part))
	}
	return fmt.Sprintf("%08x", h.Sum32())
}

// EffectiveGameID returns the project's configured $ _id (sanitized), or a
// stable short hash fallback when it is unset/empty.
func EffectiveGameID(proj *GameProject) string {
	if proj == nil {
		return FallbackGameID("if")
	}
	if id := SanitizeGameID(proj.Config["_id"]); id != "" {
		return id
	}
	title := strings.TrimSpace(proj.Config["_title"])
	if title == "" && proj.GameDir != "" {
		title = filepath.Base(filepath.Clean(proj.GameDir))
	}
	return FallbackGameID(title, proj.Config["_language"], "#"+proj.ResolveStartRoom(false))
}
