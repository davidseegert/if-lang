package phpgen

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidseegert/if-lang/pkg/tagreg"
)

// RunCLI runs the standalone / --php compiler CLI.
func RunCLI(args []string) int {
	flags := flag.NewFlagSet("php", flag.ContinueOnError)
	gameDir := flags.String("game", "data", "Game data directory")
	outPath := flags.String("out", "game.php", "Output PHP backend file")
	htmlPath := flags.String("html", "", "Output HTML player file (default: index.html next to -out; use 'none' to skip)")
	saveDir := flags.String("save-dir", "save", "Relative save directory next to game.php")
	mudMode := flags.Bool("mud", false, "Compile in multiplayer MUD mode (accounts, flock world state, live polling)")
	tagsFlag := flags.String("tags", "", "Enable/disable <#...#> output tags (true/false; default from config)")

	if err := flags.Parse(args); err != nil {
		return 1
	}

	if flags.NArg() > 0 && *gameDir == "data" {
		*gameDir = flags.Arg(0)
	}

	var tagsOverride *bool
	if v := strings.TrimSpace(*tagsFlag); v != "" {
		if _, ok := tagreg.ParseBoolStrict(v); !ok {
			fmt.Fprintf(os.Stderr, "Error: invalid --tags value %q (use true or false)\n", v)
			return 1
		}
		b := tagreg.BoolValue(v, true)
		tagsOverride = &b
	}

	effectiveHTML := strings.TrimSpace(*htmlPath)
	if effectiveHTML == "" {
		effectiveHTML = filepath.Join(filepath.Dir(*outPath), "index.html")
	} else if strings.EqualFold(effectiveHTML, "none") {
		effectiveHTML = ""
	}

	res, err := Compile(CompileOptions{
		GameDir:    *gameDir,
		OutputPath: *outPath,
		HTMLPath:   effectiveHTML,
		SaveDir:    *saveDir,
		MudMode:    *mudMode,
		WarnWriter: os.Stderr,
		Tags:       tagsOverride,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	modeLabel := "PHP solo"
	if res.MudMode {
		modeLabel = "PHP MUD"
	}
	fmt.Printf("Compiled %s -> %s (%s, %d bytes, %d rooms, %d objects)\n",
		*gameDir, res.OutputPath, modeLabel, len(res.PHPSource), res.NumRooms, res.NumObjects)
	if res.HTMLPath != "" {
		fmt.Printf("Generated HTML player -> %s (%d bytes)\n", res.HTMLPath, len(res.HTMLSource))
	}
	return 0
}
