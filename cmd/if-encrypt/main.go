package main

import (
	"fmt"
	"os"

	"github.com/davidseegert/if-lang/pkg/encrypt"
	"github.com/davidseegert/if-lang/pkg/version"
)

func main() {
	if version.HasFlag(os.Args[1:]) {
		fmt.Println(version.Format("if-encrypt"))
		return
	}
	encrypt.Run(os.Args[1:])
}
