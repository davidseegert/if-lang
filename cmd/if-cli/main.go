package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/cli"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-cli"))
		return
	}
	cli.Run(os.Args[1:])
}
