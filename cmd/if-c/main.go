package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/cgen"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-c"))
		return
	}
	os.Exit(cgen.RunCLI(os.Args[1:]))
}
