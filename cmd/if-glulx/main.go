package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/glulx"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-glulx"))
		return
	}
	os.Exit(glulx.RunCLI(os.Args[1:]))
}
