package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/lint"
	"seegert.org/interactive-fiction/pkg/lsp"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	args := os.Args[1:]
	if version.HasFlag(args) {
		fmt.Println(version.Format("if-lsp"))
		return
	}
	for _, arg := range args {
		if arg == "--help" || arg == "-help" || arg == "-h" {
			fmt.Printf("Interactive Fiction Language Server (%s)\n", version.Format("if-lsp"))
			fmt.Println("Usage:")
			fmt.Println("  if-lsp [--game <dir>]        Start LSP server over stdio")
			fmt.Println("  if-lsp --check [<dir>]       Run static project linter and exit")
			fmt.Println("  if-lsp --version             Show version and exit")
			return
		}
		if arg == "--check" || arg == "-check" {
			var filtered []string
			for _, a := range args {
				if a != "--check" && a != "-check" {
					filtered = append(filtered, a)
				}
			}
			if errs := lint.RunCLI(filtered, os.Stdout); errs > 0 {
				os.Exit(1)
			}
			return
		}
	}
	lsp.Run(args)
}
