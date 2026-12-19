package zcode

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/tagreg"
)

// RunCLI runs the standalone / --zcode compiler CLI.
func RunCLI(args []string) int {
	flags := flag.NewFlagSet("zcode", flag.ContinueOnError)
	gameDir := flags.String("game", "data", "Game data directory")
	outPath := flags.String("out", "", "Output Z-code story file (.z5 or .z8)")
	verStr := flags.String("version", "auto", "Z-machine target version: auto, 5, or 8")
	tagsFlag := flags.String("tags", "", "Enable/disable <#...#> output tags (true/false; default from config)")

	if err := flags.Parse(args); err != nil {
		return 1
	}

	version := 0
	switch strings.ToLower(strings.TrimSpace(*verStr)) {
	case "", "auto":
		version = 0
	case "5", "z5", "v5":
		version = 5
	case "8", "z8", "v8":
		version = 8
	default:
		if v, err := strconv.Atoi(*verStr); err == nil && (v == 5 || v == 8) {
			version = v
		} else {
			fmt.Fprintf(os.Stderr, "Error: unsupported Z-machine version %q (expected auto, 5, or 8)\n", *verStr)
			return 1
		}
	}

	// Allow positional gameDir if provided after flags
	if flags.NArg() > 0 && *gameDir == "data" {
		*gameDir = flags.Arg(0)
	}

	output := *outPath
	if output == "" {
		if version == 8 {
			output = "story.z8"
		} else {
			output = "story.z5"
		}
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
		OutputPath: output,
		Version:    version,
		WarnWriter: os.Stderr,
		Tags:       tagsOverride,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	fmt.Printf("Compiled %s -> %s (Z-machine v%d, %d bytes, %d rooms, %d objects, %d dict words)\n",
		*gameDir, res.OutputPath, res.Version, len(res.StoryBytes), res.NumRooms, res.NumObjects, res.NumDict)
	return 0
}
