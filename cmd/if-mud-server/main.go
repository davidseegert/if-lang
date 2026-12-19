package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/mudserver"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-mud-server"))
		return
	}
	mudserver.Run(os.Args[1:])
}
