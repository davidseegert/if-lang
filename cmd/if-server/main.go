package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/server"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-server"))
		return
	}
	server.Run(os.Args[1:])
}
