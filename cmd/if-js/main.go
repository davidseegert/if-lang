package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/jsgen"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-js"))
		return
	}
	os.Exit(jsgen.RunCLI(os.Args[1:]))
}
