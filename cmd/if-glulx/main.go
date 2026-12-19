package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/glulx"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-glulx"))
		return
	}
	os.Exit(glulx.RunCLI(os.Args[1:]))
}
