package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/encrypt"
	"seegert.org/interactive-fiction/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-encrypt"))
		return
	}
	encrypt.Run(os.Args[1:])
}
