package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/davidseegert/if-lang/pkg/cgen"
	"github.com/davidseegert/if-lang/pkg/cli"
	"github.com/davidseegert/if-lang/pkg/encrypt"
	"github.com/davidseegert/if-lang/pkg/engine"
	"github.com/davidseegert/if-lang/pkg/glulx"
	"github.com/davidseegert/if-lang/pkg/jsgen"
	"github.com/davidseegert/if-lang/pkg/lint"
	"github.com/davidseegert/if-lang/pkg/lsp"
	"github.com/davidseegert/if-lang/pkg/mudclient"
	"github.com/davidseegert/if-lang/pkg/mudserver"
	"github.com/davidseegert/if-lang/pkg/phpgen"
	"github.com/davidseegert/if-lang/pkg/scaffold"
	"github.com/davidseegert/if-lang/pkg/server"
	"github.com/davidseegert/if-lang/pkg/version"
	"github.com/davidseegert/if-lang/pkg/zcode"
)

func printUsage() {
	fmt.Printf("Interactive Fiction Engine (%s)\n", version.Current())
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  if-lang [options]                 Run single-player CLI adventure (default)")
	fmt.Println("  if-lang --server [options]        Start single-player Web server")
	fmt.Println("  if-lang --mud-server [options]    Start multiplayer MUD server")
	fmt.Println("  if-lang --mud-client [options]    Start terminal MUD client")
	fmt.Println("  if-lang --encrypt [options]       Encrypt game data directory into an asset blob")
	fmt.Println("  if-lang --new [name]              Scaffold a new project (defaults to 'data')")
	fmt.Println("  if-lang --check [dir]             Run static story linter and validator")
	fmt.Println("  if-lang --test [options]          Run .iftest files from the test folder next to data")
	fmt.Println("  if-lang --lsp [options]           Start Language Server Protocol (LSP) over stdio")
	fmt.Println("  if-lang --zcode [options]         Compile .if project to Z-machine (.z5/.z8)")
	fmt.Println("  if-lang --glulx [options]         Compile .if project to Glulx 3.1.2 (.ulx)")
	fmt.Println("  if-lang --c [options]             Transpile .if project to portable ANSI C89 (.c)")
	fmt.Println("  if-lang --js [options]            Compile .if project to ES5 JavaScript (.js / HTML)")
	fmt.Println("  if-lang --php [options]           Compile .if project to PHP web backend (.php / HTML, solo or --mud)")
	fmt.Println()
	fmt.Println("General Options:")
	fmt.Println("  --session, -session <name>   Stateless turn-by-turn session (save/<game>/<name>.if; exits after each turn)")
	fmt.Println("  --cmd, -cmd <text>           Send one command turn and exit (omit on first call to print intro)")
	fmt.Println("  --reset, -reset              Reset session save before running")
	fmt.Println("  --debug, -debug              Enable debug/cheat commands (dev build only; unavailable for encrypted games)")
	fmt.Println("  --log, -log [mode]           Log session to log/: full (default), misses, inputs (dev build only)")
	fmt.Println("  --log-name <name>            Optional name prefix for session log filename (dev build only)")
	fmt.Println("  --log-dir <dir>              Optional directory for session logs (dev build only)")
	fmt.Println("  --game, -game <dir>          Game directory (default: data)")
	fmt.Println("  --test-dir <dir>             Test folder for --test (default: test next to data)")
	fmt.Println("  --port, -port <port>         Server port (default: 8080)")
	fmt.Println("  --lang, -lang <lang>         Language setting (default: EN)")
	fmt.Println("  --tags[=true|false]          Enable/disable <#...#> output commands (default from $_tags)")
	fmt.Println("  --version, -version, -V      Show version and exit")
	fmt.Println("  --help, -help, -h            Show this help text")
}

func isModeFlag(arg string) bool {
	return arg == "--mud-server" || arg == "-mud-server" ||
		arg == "--mud-client" || arg == "-mud-client" ||
		arg == "--server" || arg == "-server" ||
		arg == "--encrypt" || arg == "-encrypt" ||
		arg == "--check" || arg == "-check" ||
		arg == "--test" || arg == "-test" ||
		arg == "--lsp" || arg == "-lsp" ||
		arg == "--zcode" || arg == "-zcode" ||
		arg == "--glulx" || arg == "-glulx" ||
		arg == "--c" || arg == "-c" ||
		arg == "--js" || arg == "-js" ||
		arg == "--php" || arg == "-php" ||
		arg == "--new" || arg == "-new" ||
		strings.HasPrefix(arg, "--new=") || strings.HasPrefix(arg, "-new=")
}

func main() {
	args := os.Args[1:]

	// Check if --new or -new is specified
	for i, arg := range args {
		if arg == "--new" || arg == "-new" {
			name := "data"
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				name = args[i+1]
			}
			if err := scaffold.Run(name); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
			return
		}
		if strings.HasPrefix(arg, "--new=") || strings.HasPrefix(arg, "-new=") {
			parts := strings.SplitN(arg, "=", 2)
			name := parts[1]
			if name == "" {
				name = "data"
			}
			if err := scaffold.Run(name); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
			return
		}
	}

	hasMode := false
	for _, arg := range args {
		if isModeFlag(arg) {
			hasMode = true
			break
		}
	}

	if !hasMode {
		if version.HasFlag(args) {
			fmt.Println(version.Format("if-lang"))
			return
		}
		for _, arg := range args {
			if arg == "--help" || arg == "-help" || arg == "-h" {
				printUsage()
				return
			}
		}
	}

	var remainingArgs []string
	mode := "cli"

	for _, arg := range args {
		switch {
		case arg == "--mud-server" || arg == "-mud-server":
			mode = "mud-server"
		case arg == "--mud-client" || arg == "-mud-client":
			mode = "mud-client"
		case arg == "--server" || arg == "-server":
			mode = "server"
		case arg == "--encrypt" || arg == "-encrypt":
			mode = "encrypt"
		case arg == "--check" || arg == "-check":
			mode = "check"
		case arg == "--test" || arg == "-test":
			mode = "test"
		case arg == "--lsp" || arg == "-lsp":
			mode = "lsp"
		case arg == "--zcode" || arg == "-zcode":
			mode = "zcode"
		case arg == "--glulx" || arg == "-glulx":
			mode = "glulx"
		case arg == "--c" || arg == "-c":
			mode = "c"
		case arg == "--js" || arg == "-js":
			mode = "js"
		case arg == "--php" || arg == "-php":
			mode = "php"
		default:
			remainingArgs = append(remainingArgs, arg)
		}
	}

	switch mode {
	case "mud-server":
		mudserver.Run(remainingArgs)
	case "mud-client":
		mudclient.Run(remainingArgs)
	case "server":
		server.Run(remainingArgs)
	case "encrypt":
		encrypt.Run(remainingArgs)
	case "check":
		if errs := lint.RunCLI(remainingArgs, os.Stdout); errs > 0 {
			os.Exit(1)
		}
	case "test":
		if code := engine.RunTestCLI(remainingArgs, os.Stdout); code != 0 {
			os.Exit(code)
		}
	case "lsp":
		lsp.Run(remainingArgs)
	case "zcode":
		if code := zcode.RunCLI(remainingArgs); code != 0 {
			os.Exit(code)
		}
	case "glulx":
		if code := glulx.RunCLI(remainingArgs); code != 0 {
			os.Exit(code)
		}
	case "c":
		if code := cgen.RunCLI(remainingArgs); code != 0 {
			os.Exit(code)
		}
	case "js":
		if code := jsgen.RunCLI(remainingArgs); code != 0 {
			os.Exit(code)
		}
	case "php":
		if code := phpgen.RunCLI(remainingArgs); code != 0 {
			os.Exit(code)
		}
	default:
		cli.Run(remainingArgs)
	}
}
