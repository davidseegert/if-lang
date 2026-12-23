// Package version holds build-time version metadata for if-lang binaries.
//
// Version is injected via ldflags during release builds:
//
//	go build -ldflags="-X github.com/davidseegert/if-lang/pkg/version.Version=0.1.0" ...
package version

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// DefaultVersion is the fallback semver when no Git tag or ldflags override is set.
const DefaultVersion = "0.1.1"

// Version is overridden at link time via -ldflags.
var Version = DefaultVersion

// Current returns the normalized version string (without a leading "v").
func Current() string {
	v := strings.TrimSpace(Version)
	if v == "" || v == DefaultVersion {
		if info, ok := debug.ReadBuildInfo(); ok {
			mv := strings.TrimSpace(info.Main.Version)
			if mv != "" && mv != "(devel)" {
				v = mv
			}
		}
	}
	if v == "" {
		v = DefaultVersion
	}
	return normalize(v)
}

// MajorMinor returns the shared "major.minor" language-spec prefix (e.g. "0.1").
func MajorMinor() string {
	return majorMinorOf(Current())
}

// Format returns "<binary> <version>" for --version CLI output.
func Format(binary string) string {
	return fmt.Sprintf("%s %s", binary, Current())
}

// HasFlag reports whether args asks for the binary's version (--version, -version, -V).
// Scanning stops at "--".
func HasFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--version" || arg == "-version" || arg == "-V" {
			return true
		}
	}
	return false
}

// IsBareVersionFlag reports whether args is solely a version flag (safe for
// tools like if-zcode where --version <5|8> also selects a target version).
func IsBareVersionFlag(args []string) bool {
	return len(args) == 1 && (args[0] == "--version" || args[0] == "-version" || args[0] == "-V")
}

func normalize(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "v") && len(v) > 1 && v[1] >= '0' && v[1] <= '9' {
		return v[1:]
	}
	return v
}

func majorMinorOf(v string) string {
	v = normalize(v)
	// Strip pre-release or git describe suffix (e.g. "0.1.0-3-gabc1234").
	if idx := strings.IndexAny(v, "-+"); idx != -1 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return v
}
