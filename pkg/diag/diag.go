// Package diag provides shared source-span and underline (~~~~) diagnostic formatting
// for the reference Go interpreter, static linter, and ahead-of-time compilers.
package diag

import (
	"fmt"
	"os"
	"strings"
)

// Span identifies a 1-indexed source range in a .if file.
type Span struct {
	File     string
	Line     int // 1-indexed line number (0 = unknown)
	StartCol int // 1-indexed inclusive column (0 = unknown)
	EndCol   int // 1-indexed exclusive column (<= StartCol underlines 1 char or trimmed line)
}

// Valid reports whether the span has a file and positive line number.
func (s Span) Valid() bool {
	return s.File != "" && s.Line > 0
}

// FormatUnderline formats a single source line with a matching tilde (~~~~) underline.
// startCol and endCol are 1-indexed (endCol exclusive). Tabs before startCol are preserved
// so underlines align cleanly on tab-indented files.
func FormatUnderline(sourceLine string, startCol, endCol int) string {
	sourceLine = strings.TrimRight(sourceLine, "\r")
	var b strings.Builder
	b.WriteString("\t")
	b.WriteString(sourceLine)
	b.WriteString("\n")

	if startCol > 0 && endCol > startCol {
		underlineLength := endCol - startCol
		if underlineLength < 1 {
			underlineLength = 1
		}
		var prefix strings.Builder
		col := 1
		for _, r := range sourceLine {
			if col >= startCol {
				break
			}
			if r == '\t' {
				prefix.WriteByte('\t')
			} else {
				prefix.WriteByte(' ')
			}
			col++
		}
		for col < startCol {
			prefix.WriteByte(' ')
			col++
		}
		b.WriteString("\t")
		b.WriteString(prefix.String())
		b.WriteString(strings.Repeat("~", underlineLength))
		b.WriteString("\n")
	}
	return b.String()
}

// FormatSnippet extracts the 1-indexed line from source and renders it with a ~~~~ underline.
// Returns "" if lineNum is out of bounds.
func FormatSnippet(source []byte, lineNum, startCol, endCol int) string {
	if len(source) == 0 || lineNum < 1 {
		return ""
	}
	lines := strings.Split(string(source), "\n")
	if lineNum > len(lines) {
		return ""
	}
	return FormatUnderline(lines[lineNum-1], startCol, endCol)
}

// FormatFileSnippet reads filePath from disk and formats the 1-indexed line with a ~~~~ underline.
// Returns "" if the file cannot be read or lineNum is out of bounds.
func FormatFileSnippet(filePath string, lineNum, startCol, endCol int) string {
	if filePath == "" || lineNum < 1 {
		return ""
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	return FormatSnippet(data, lineNum, startCol, endCol)
}

// FormatDiagnostic renders a single diagnostic header followed by its ~~~~ source snippet
// when span points to a readable source line. If displayFile is non-empty, it is shown in
// the header while span.File is used to read the file when source is nil.
func FormatDiagnostic(severity, code, msg string, span Span, displayFile string, source []byte) string {
	var b strings.Builder

	file := displayFile
	if file == "" {
		file = span.File
	}

	if severity != "" {
		b.WriteString("[")
		b.WriteString(severity)
		b.WriteString("] ")
	}
	if file != "" && span.Line > 0 {
		if span.StartCol > 0 {
			fmt.Fprintf(&b, "%s:%d:%d", file, span.Line, span.StartCol)
		} else {
			fmt.Fprintf(&b, "%s:%d", file, span.Line)
		}
		if code != "" {
			fmt.Fprintf(&b, " (%s)", code)
		}
		b.WriteString(": ")
	} else if code != "" {
		fmt.Fprintf(&b, "(%s): ", code)
	}
	b.WriteString(msg)
	b.WriteString("\n")

	if span.Line > 0 {
		var snippet string
		if len(source) > 0 {
			snippet = FormatSnippet(source, span.Line, span.StartCol, span.EndCol)
		} else if span.File != "" {
			snippet = FormatFileSnippet(span.File, span.Line, span.StartCol, span.EndCol)
		}
		if snippet != "" {
			b.WriteString(snippet)
		}
	}
	return b.String()
}
