package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/mudserver"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-mud-server"))
		return
	}
	mudserver.Run(os.Args[1:])
}
