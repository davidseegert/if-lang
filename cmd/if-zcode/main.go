package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/version"
	"github.com/davidseegert/if-lang/pkg/zcode"
)

func main() {
	if version.IsBareVersionFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-zcode"))
		return
	}
	os.Exit(zcode.RunCLI(os.Args[1:]))
}
