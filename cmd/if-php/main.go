package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/phpgen"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-php"))
		return
	}
	os.Exit(phpgen.RunCLI(os.Args[1:]))
}
