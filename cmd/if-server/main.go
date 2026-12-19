package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/server"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-server"))
		return
	}
	server.Run(os.Args[1:])
}
