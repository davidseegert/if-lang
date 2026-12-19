package glulx

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"seegert.org/interactive-fiction/pkg/tagreg"
)

// RunCLI runs the standalone / --glulx compiler CLI.
func RunCLI(args []string) int {
	flags := flag.NewFlagSet("glulx", flag.ContinueOnError)
	gameDir := flags.String("game", "data", "Game data directory")
	outPath := flags.String("out", "story.ulx", "Output Glulx story file (.ulx)")
	tagsFlag := flags.String("tags", "", "Enable/disable <#...#> output tags (true/false; default from config)")

	if err := flags.Parse(args); err != nil {
		return 1
	}

	if flags.NArg() > 0 && *gameDir == "data" {
		*gameDir = flags.Arg(0)
	}

	var tagsOverride *bool
	if v := strings.TrimSpace(*tagsFlag); v != "" {
		b, ok := tagreg.ParseBoolStrict(v)
		if !ok {
			fmt.Fprintf(os.Stderr, "Error: invalid --tags value %q (use true or false)\n", v)
			return 1
		}
		tagsOverride = &b
	}
	res, err := Compile(CompileOptions{
		GameDir:    *gameDir,
		OutputPath: *outPath,
		WarnWriter: os.Stderr,
		Tags:       tagsOverride,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	fmt.Printf("Compiled %s -> %s (Glulx 3.1.2, %d bytes, %d rooms, %d objects, %d dict words)\n",
		*gameDir, res.OutputPath, len(res.StoryBytes), res.NumRooms, res.NumObjects, res.NumDict)
	return 0
}
