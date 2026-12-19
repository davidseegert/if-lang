package lint

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidseegert/if-lang/pkg/diag"
)

// RunCLI executes the static linter from command-line arguments and writes human-readable output.
// Returns the number of errors found.
func RunCLI(args []string, out io.Writer) int {
	targetDir := "data"
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--game" || arg == "-game" {
			if i+1 < len(args) {
				targetDir = args[i+1]
				i++
			}
		} else if strings.HasPrefix(arg, "--game=") || strings.HasPrefix(arg, "-game=") {
			parts := strings.SplitN(arg, "=", 2)
			targetDir = parts[1]
		} else if !strings.HasPrefix(arg, "-") {
			targetDir = arg
		}
	}

	resolved := ResolveGameDir(targetDir)
	if st, err := os.Stat(resolved); err != nil || !st.IsDir() {
		fmt.Fprintf(out, "Error: game directory '%s' not found.\n", targetDir)
		return 1
	}

	idx := NewIndex(resolved)
	diags, err := idx.ValidateWorkspace()
	if err != nil {
		fmt.Fprintf(out, "Error validating workspace: %v\n", err)
		return 1
	}

	cwd, _ := os.Getwd()
	errCount := 0
	warnCount := 0

	for _, d := range diags {
		if d.Severity == SeverityError {
			errCount++
		} else if d.Severity == SeverityWarning {
			warnCount++
		}

		relPath := d.File
		if cwd != "" {
			if rel, err := filepath.Rel(cwd, d.File); err == nil && !strings.HasPrefix(rel, "..") {
				relPath = rel
			}
		}

		endCol := d.EndCol + 1
		if endCol <= d.StartCol+1 {
			endCol = d.StartCol + 2
		}
		fmt.Fprint(out, diag.FormatDiagnostic(
			d.Severity.String(),
			d.Code,
			d.Message,
			diag.Span{
				File:     d.File,
				Line:     d.Line + 1,
				StartCol: d.StartCol + 1,
				EndCol:   endCol,
			},
			relPath,
			nil,
		))
	}

	if len(diags) == 0 {
		fmt.Fprintf(out, "✓ Checked %s (%d rooms, %d objects, %d custom words): no issues found.\n",
			resolved, len(idx.Rooms), len(idx.Objects), len(idx.Words))
		return 0
	}

	fmt.Fprintf(out, "\nFound %d error(s) and %d warning(s) in %s.\n", errCount, warnCount, resolved)
	return errCount
}
