package main

import (
	"fmt"
	"os"

	"seegert.org/interactive-fiction/pkg/version"
	"seegert.org/interactive-fiction/pkg/zcode"
)

func main() {
	if version.IsBareVersionFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-zcode"))
		return
	}
	os.Exit(zcode.RunCLI(os.Args[1:]))
}
