package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/cgen"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-c"))
		return
	}
	os.Exit(cgen.RunCLI(os.Args[1:]))
}
