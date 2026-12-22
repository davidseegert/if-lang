package cli

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ai"
	"github.com/davidseegert/if-lang/pkg/engine"
)

type StdIO struct {
	reader *bufio.Reader
	prompt string
	style  *styleRenderer
}

func (s *StdIO) styleRenderer() *styleRenderer {
	if s.style == nil {
		s.style = newStyleRenderer()
	}
	return s.style
}

func (s *StdIO) Print(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		return
	}
	if out, _ := s.styleRenderer().render(raw); out != "" {
		fmt.Print(out)
	}
}

func (s *StdIO) Printf(format string, args ...interface{}) {
	raw := fmt.Sprintf(format, args...)
	if raw == "" {
		return
	}
	if out, _ := s.styleRenderer().render(raw); out != "" {
		fmt.Print(out)
	}
}

func (s *StdIO) Println(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		fmt.Println()
		return
	}
	out, visible := s.styleRenderer().render(raw)
	if out != "" {
		fmt.Print(out)
	}
	if visible {
		fmt.Print("\n")
	}
}

func (s *StdIO) ReadInput() (string, error) {
	return s.reader.ReadString('\n')
}

func (s *StdIO) ReadPassword() (string, error) {
	return s.reader.ReadString('\n')
}

func (s *StdIO) SetPrompt(prompt string) {
	s.prompt = prompt
}

func (s *StdIO) SetChoices(options []engine.ChoiceOption) {}

// OneShotIO is used by --cmd mode: prints rendered output to stdout without
// blocking on stdin (ReadInput/ReadPassword return io.EOF immediately).
type OneShotIO struct {
	style *styleRenderer
}

func (o *OneShotIO) styleRenderer() *styleRenderer {
	if o.style == nil {
		o.style = newStyleRenderer()
	}
	return o.style
}

func (o *OneShotIO) Print(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		return
	}
	if out, _ := o.styleRenderer().render(raw); out != "" {
		fmt.Print(out)
	}
}

func (o *OneShotIO) Printf(format string, args ...interface{}) {
	raw := fmt.Sprintf(format, args...)
	if raw == "" {
		return
	}
	if out, _ := o.styleRenderer().render(raw); out != "" {
		fmt.Print(out)
	}
}

func (o *OneShotIO) Println(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		fmt.Println()
		return
	}
	out, visible := o.styleRenderer().render(raw)
	if out != "" {
		fmt.Print(out)
	}
	if visible {
		fmt.Print("\n")
	}
}

func (o *OneShotIO) ReadInput() (string, error)    { return "", io.EOF }
func (o *OneShotIO) ReadPassword() (string, error) { return "", io.EOF }
func (o *OneShotIO) SetPrompt(prompt string)       {}
func (o *OneShotIO) SetChoices(options []engine.ChoiceOption) {
}

// usePersistentActiveState reports whether the active session state file
// (_current.if or a named session file) should be stored on disk rather than
// kept in RAM. Debug mode and persistent session commands opt into disk mode;
// ordinary production play keeps active state in memory.
func usePersistentActiveState(debug, cmdSet bool, session string, reset bool) bool {
	return debug || cmdSet || session != "" || reset
}

func Run(args []string) {
	flags := flag.NewFlagSet("cli", flag.ExitOnError)
	lang := flags.String("lang", "EN", "Language setting for the game.")
	gameDir := flags.String("game", "data", "Setup the game directory.")
	cmdFlag := flags.String("cmd", "", "Execute a single command turn and exit (auto-resumes session)")
	sessionFlag := flags.String("session", "", "Named save session file (save/<game>/<session>.if)")
	resetFlag := flags.Bool("reset", false, "Reset the session save file before running")
	tagsFlag := flags.String("tags", "", "Enable/disable <#...#> output tags (true/false; default from config)")
	var debug bool
	var logModeStr, logName, logDir string
	if engine.DevMode {
		args = engine.NormalizeLogArgs(args)
		flags.BoolVar(&debug, "debug", false, "Enable debug features (dev build only; unavailable for encrypted games)")
		flags.StringVar(&logModeStr, "log", "", "Enable session logging: full, misses, inputs (dev build only)")
		flags.StringVar(&logName, "log-name", "", "Optional name prefix for session log filename (dev build only)")
		flags.StringVar(&logDir, "log-dir", "", "Optional directory for session logs (dev build only)")
	}
	flags.Parse(args)

	cmdSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "cmd" {
			cmdSet = true
		}
	})

	var logMode engine.LogMode
	if engine.DevMode {
		var err error
		logMode, err = engine.ParseLogMode(logModeStr)
		if err != nil {
			log.Fatalf("%v", err)
		}
	}

	tagsOverride := strings.TrimSpace(*tagsFlag)
	if tagsOverride != "" {
		b, err := strconv.ParseBool(tagsOverride)
		if err != nil {
			log.Fatalf("Invalid --tags value %q (use true or false)", tagsOverride)
		}
		tagsOverride = strconv.FormatBool(b)
	}

	// Active session state (_current.if / session file) stays on disk in debug
	// mode and for persistent session commands. Normal play keeps only the
	// active state in RAM; explicit save/load slots still persist via the
	// backing storage.
	persistentActiveState := usePersistentActiveState(debug, cmdSet, *sessionFlag, *resetFlag)

	if cmdSet || *sessionFlag != "" {
		e, err := engine.NewEngine(&OneShotIO{}, *gameDir, false, false, nil)
		if err != nil {
			log.Fatalf("Initialization failed: %v", err)
		}
		if debug && !e.DebugAllowed() {
			log.Fatalf("--debug is unavailable for encrypted games (debug the plain data/ source instead)")
		}
		if tagsOverride != "" {
			e.OverrideConfig("_tags", tagsOverride)
		}
		e.SessionID = *sessionFlag
		e.SetDebug(debug)
		ai.AttachIfConfigured(e)
		if *resetFlag {
			_ = e.ResetSession()
		}
		if engine.DevMode && logMode != engine.LogModeOff {
			if err := e.SetLogConfig(engine.LogConfig{
				Mode:   logMode,
				Name:   logName,
				Dir:    logDir,
				Append: true,
				Reset:  *resetFlag,
			}); err != nil {
				log.Fatalf("Failed to initialize session logger: %v", err)
			}
			defer e.CloseLogger()
		}
		resumed := e.ResumeSession(*lang)
		if *cmdFlag != "" {
			e.RunTurn(*cmdFlag)
		} else if resumed {
			e.ShowPendingChoice()
		}
		return
	}

	stdIO := &StdIO{
		reader: bufio.NewReader(os.Stdin),
	}

	e, err := engine.NewEngine(stdIO, *gameDir, false, false, nil)
	if err != nil {
		log.Fatalf("Initialization failed: %v", err)
	}
	if debug && !e.DebugAllowed() {
		log.Fatalf("--debug is unavailable for encrypted games (debug the plain data/ source instead)")
	}
	if !persistentActiveState {
		e.UseEphemeralCurrentState()
	}
	if tagsOverride != "" {
		e.OverrideConfig("_tags", tagsOverride)
	}
	e.SetDebug(debug)
	ai.AttachIfConfigured(e)
	if *resetFlag {
		_ = e.ResetSession()
	}
	if engine.DevMode && logMode != engine.LogModeOff {
		if err := e.SetLogConfig(engine.LogConfig{Mode: logMode, Name: logName, Dir: logDir}); err != nil {
			log.Fatalf("Failed to initialize session logger: %v", err)
		}
	}
	e.Run(*lang)
}
