package jsgen

import (
	"flag"
	"fmt"
	"os"
)

// RunCLI runs the standalone / --js compiler CLI.
func RunCLI(args []string) int {
	flags := flag.NewFlagSet("js", flag.ContinueOnError)
	gameDir := flags.String("game", "data", "Game data directory")
	outPath := flags.String("out", "game.js", "Output ES5 JavaScript file")
	htmlPath := flags.String("html", "", "Optional output HTML player file")
	bundleHTML := flags.Bool("bundle", false, "Inline compiled game.js inside the -html file")

	if err := flags.Parse(args); err != nil {
		return 1
	}

	if flags.NArg() > 0 && *gameDir == "data" {
		*gameDir = flags.Arg(0)
	}

	res, err := Compile(CompileOptions{
		GameDir:    *gameDir,
		OutputPath: *outPath,
		HTMLPath:   *htmlPath,
		BundleHTML: *bundleHTML,
		WarnWriter: os.Stderr,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	fmt.Printf("Compiled %s -> %s (ES5 JS, %d bytes, %d rooms, %d objects)\n",
		*gameDir, res.OutputPath, len(res.JSSource), res.NumRooms, res.NumObjects)
	if res.HTMLPath != "" {
		fmt.Printf("Generated HTML player -> %s (%d bytes)\n", res.HTMLPath, len(res.HTMLSource))
	}
	return 0
}
