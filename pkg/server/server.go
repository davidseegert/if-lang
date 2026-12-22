package server

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidseegert/if-lang/pkg/ai"
	"github.com/davidseegert/if-lang/pkg/engine"
	"github.com/davidseegert/if-lang/pkg/web"
)

type WebIO struct {
	inputChan chan string
	output    []string
	choices   []engine.ChoiceOption
	mu        sync.Mutex
}

func NewWebIO() *WebIO {
	return &WebIO{
		inputChan: make(chan string),
		output:    []string{},
		choices:   nil,
	}
}

func (w *WebIO) bufferRaw(s string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.output = append(w.output, s)
}

func (w *WebIO) Print(args ...interface{}) {
	w.bufferRaw(fmt.Sprint(args...))
}

func (w *WebIO) Printf(format string, args ...interface{}) {
	w.bufferRaw(fmt.Sprintf(format, args...))
}

func (w *WebIO) Println(args ...interface{}) {
	w.bufferRaw(fmt.Sprint(args...) + "\n")
}

func (w *WebIO) ReadInput() (string, error) {
	input := <-w.inputChan
	return strings.TrimSpace(input) + "\n", nil
}

func (w *WebIO) ReadPassword() (string, error) {
	return w.ReadInput()
}

func (w *WebIO) SetPrompt(prompt string) {}

func (w *WebIO) SetChoices(options []engine.ChoiceOption) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(options) == 0 {
		w.choices = nil
		return
	}
	w.choices = make([]engine.ChoiceOption, len(options))
	copy(w.choices, options)
}

func (w *WebIO) GetChoices() []engine.ChoiceOption {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.choices == nil {
		return []engine.ChoiceOption{}
	}
	res := make([]engine.ChoiceOption, len(w.choices))
	copy(res, w.choices)
	return res
}

func (w *WebIO) FlushOutput() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	res := w.output
	w.output = []string{}
	return res
}

func Run(args []string) {
	flags := flag.NewFlagSet("server", flag.ExitOnError)
	lang := flags.String("lang", "EN", "Language setting for the game.")
	gameDir := flags.String("game", "data", "Setup the game directory.")
	port := flags.String("port", "8080", "Port to serve on")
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
	tagsOverride := strings.TrimSpace(*tagsFlag)
	if tagsOverride != "" {
		b, err := strconv.ParseBool(tagsOverride)
		if err != nil {
			log.Fatalf("Invalid --tags value %q (use true or false)", tagsOverride)
		}
		tagsOverride = strconv.FormatBool(b)
	}

	var logMode engine.LogMode
	if engine.DevMode {
		var err error
		logMode, err = engine.ParseLogMode(logModeStr)
		if err != nil {
			log.Fatalf("%v", err)
		}
	}

	if debug {
		probe, err := engine.NewEngine(nil, *gameDir, false, false, nil)
		if err != nil {
			log.Fatalf("Initialization failed: %v", err)
		}
		if !probe.DebugAllowed() {
			log.Fatalf("--debug is unavailable for encrypted games (debug the plain data/ source instead)")
		}
	}

	cleanPort := strings.TrimPrefix(*port, ":")

	webIO := NewWebIO()
	var metaMu sync.RWMutex
	var metaID, metaTitle string
	metaReady := make(chan struct{})

	go func() {
		time.Sleep(100 * time.Millisecond)
		e, err := engine.NewEngine(webIO, *gameDir, false, false, nil)
		if err != nil {
			log.Fatalf("Initialization failed: %v", err)
		}
		metaMu.Lock()
		metaID = e.GameID()
		metaTitle = e.GetConfig("_title", "")
		metaMu.Unlock()
		close(metaReady)
		if tagsOverride != "" {
			e.OverrideConfig("_tags", tagsOverride)
		}
		e.SetDebug(debug)
		ai.AttachIfConfigured(e)
		if engine.DevMode && logMode != engine.LogModeOff {
			if err := e.SetLogConfig(engine.LogConfig{Mode: logMode, Name: logName, Dir: logDir}); err != nil {
				log.Fatalf("Failed to initialize session logger: %v", err)
			}
		}
		e.Run(*lang)
	}()

	mux := http.NewServeMux()
	mux.Handle("/", web.NewFileServer(*gameDir))

	mux.HandleFunc("/api/meta", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-metaReady:
		case <-time.After(3 * time.Second):
		}
		metaMu.RLock()
		id, title := metaID, metaTitle
		metaMu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"id":    id,
			"title": title,
		})
	})

	mux.HandleFunc("/api/output", func(w http.ResponseWriter, r *http.Request) {
		out := webIO.FlushOutput()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})

	mux.HandleFunc("/api/choices", func(w http.ResponseWriter, r *http.Request) {
		choices := webIO.GetChoices()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(choices)
	})

	mux.HandleFunc("/api/input", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Input string `json:"input"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(req.Input) > 16<<10 {
			http.Error(w, "input too large", http.StatusRequestEntityTooLarge)
			return
		}

		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case webIO.inputChan <- req.Input:
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		case <-timer.C:
			http.Error(w, "input queue full", http.StatusServiceUnavailable)
		}
	})

	srv := &http.Server{
		Addr:              ":" + cleanPort,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	log.Printf("Starting server on http://localhost:%s", cleanPort)
	log.Fatal(srv.ListenAndServe())
}
