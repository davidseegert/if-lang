package cli

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	"seegert.org/interactive-fiction/pkg/ai"
	"seegert.org/interactive-fiction/pkg/engine"
)

type StdIO struct {
	reader *bufio.Reader
	prompt string
}

func (s *StdIO) Print(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		return
	}
	filtered := engine.FilterProtocol(raw)
	if filtered != "" {
		fmt.Print(filtered)
	}
}

func (s *StdIO) Printf(format string, args ...interface{}) {
	raw := fmt.Sprintf(format, args...)
	if raw == "" {
		return
	}
	filtered := engine.FilterProtocol(raw)
	if filtered != "" {
		fmt.Print(filtered)
	}
}

func (s *StdIO) Println(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		fmt.Println()
		return
	}
	filtered := engine.FilterProtocol(raw)
	if filtered != "" {
		fmt.Println(filtered)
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

// OneShotIO is used by --cmd mode: prints filtered output to stdout without
// blocking on stdin (ReadInput/ReadPassword return io.EOF immediately).
type OneShotIO struct{}

func (o *OneShotIO) Print(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		return
	}
	if filtered := engine.FilterProtocol(raw); filtered != "" {
		fmt.Print(filtered)
	}
}

func (o *OneShotIO) Printf(format string, args ...interface{}) {
	raw := fmt.Sprintf(format, args...)
	if raw == "" {
		return
	}
	if filtered := engine.FilterProtocol(raw); filtered != "" {
		fmt.Print(filtered)
	}
}

func (o *OneShotIO) Println(args ...interface{}) {
	raw := fmt.Sprint(args...)
	if raw == "" {
		fmt.Println()
		return
	}
	if filtered := engine.FilterProtocol(raw); filtered != "" {
		fmt.Println(filtered)
	}
}

func (o *OneShotIO) ReadInput() (string, error)    { return "", io.EOF }
func (o *OneShotIO) ReadPassword() (string, error) { return "", io.EOF }
func (o *OneShotIO) SetPrompt(prompt string)       {}
func (o *OneShotIO) SetChoices(options []engine.ChoiceOption) {
}

func Run(args []string) {
	flags := flag.NewFlagSet("cli", flag.ExitOnError)
	lang := flags.String("lang", "EN", "Language setting for the game.")
	gameDir := flags.String("game", "data", "Setup the game directory.")
	cmdFlag := flags.String("cmd", "", "Execute a single command turn and exit (auto-resumes session)")
	sessionFlag := flags.String("session", "", "Named save session file (save/<game>/<session>.if)")
	resetFlag := flags.Bool("reset", false, "Reset the session save file before running")
	var debug bool
	var logModeStr, logName, logDir string
	if engine.DevMode {
		args = engine.NormalizeLogArgs(args)
		flags.BoolVar(&debug, "debug", false, "Enable debug features (dev build only)")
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

	if cmdSet || *sessionFlag != "" {
		e, err := engine.NewEngine(&OneShotIO{}, *gameDir, false, false, nil)
		if err != nil {
			log.Fatalf("Initialization failed: %v", err)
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
