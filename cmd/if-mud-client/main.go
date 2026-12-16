package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/mudclient"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-mud-client"))
		return
	}
	mudclient.Run(os.Args[1:])
}
