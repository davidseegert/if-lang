package engine

import (
	"fmt"
	"strings"
)

// LogMode selects what a session log records.
type LogMode string

const (
	LogModeOff    LogMode = ""
	LogModeFull   LogMode = "full"
	LogModeMisses LogMode = "misses"
	LogModeInputs LogMode = "inputs"
)

// LogConfig configures dev-build session logging.
type LogConfig struct {
	Mode   LogMode
	Name   string
	Dir    string
	Append bool
	Reset  bool
}

// ParseLogMode validates and normalizes a session log mode name.
func ParseLogMode(s string) (LogMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "off":
		return LogModeOff, nil
	case "full":
		return LogModeFull, nil
	case "misses":
		return LogModeMisses, nil
	case "inputs":
		return LogModeInputs, nil
	default:
		return LogModeOff, fmt.Errorf("invalid log mode %q (expected full, misses, inputs, or off)", s)
	}
}

// NormalizeLogArgs rewrites a bare -log or --log flag (with no following value)
// into --log=full so Go's flag.String parses both `--log` and `--log full`.
func NormalizeLogArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-log" || arg == "--log" {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				out = append(out, "--log=full")
				continue
			}
		}
		out = append(out, arg)
	}
	return out
}
