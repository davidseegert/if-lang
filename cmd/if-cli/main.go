package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/cli"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-cli"))
		return
	}
	cli.Run(os.Args[1:])
}
