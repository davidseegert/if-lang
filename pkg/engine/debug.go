package engine

import (
	"strings"
)

const (
	ProtocolStart = "<#"
	ProtocolEnd   = "#>"
)

// FilterProtocol removes text between ProtocolStart and ProtocolEnd (inclusive)
func FilterProtocol(s string) string {
	if !strings.Contains(s, ProtocolStart) {
		return s
	}

	var b strings.Builder
	b.Grow(len(s))
	for {
		startIdx := strings.Index(s, ProtocolStart)
		if startIdx == -1 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:startIdx])
		s = s[startIdx+len(ProtocolStart):]
		endIdx := strings.Index(s, ProtocolEnd)
		if endIdx == -1 {
			break
		}
		s = s[endIdx+len(ProtocolEnd):]
	}
	return b.String()
}
