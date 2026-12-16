package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/jsgen"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-js"))
		return
	}
	os.Exit(jsgen.RunCLI(os.Args[1:]))
}
