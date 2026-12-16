package cgen

import (
	"flag"
	"fmt"
	"os"
)

// RunCLI runs the standalone / --c transpiler CLI.
func RunCLI(args []string) int {
	flags := flag.NewFlagSet("c", flag.ContinueOnError)
	gameDir := flags.String("game", "data", "Game data directory")
	outPath := flags.String("out", "game.c", "Output ANSI C89 source file")

	if err := flags.Parse(args); err != nil {
		return 1
	}

	if flags.NArg() > 0 && *gameDir == "data" {
		*gameDir = flags.Arg(0)
	}

	res, err := Compile(CompileOptions{
		GameDir:    *gameDir,
		OutputPath: *outPath,
		WarnWriter: os.Stderr,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	fmt.Printf("Compiled %s -> %s (ANSI C89, %d bytes, %d rooms, %d objects)\n",
		*gameDir, res.OutputPath, len(res.CSource), res.NumRooms, res.NumObjects)
	return 0
}
