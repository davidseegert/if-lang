//go:build js && wasm

package main

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall/js"

	"github.com/davidseegert/if-lang/pkg/engine"
)

var errSessionStopped = errors.New("game session stopped")

// WasmIO implements engine.IO using JavaScript callbacks.
// Output is sent to a JS function; input is received via a channel.
type WasmIO struct {
	outputCallback js.Value
	choiceCallback js.Value
	clearCallback  js.Value
	inputChan      chan string
	stopChan       chan struct{}
	finished       chan struct{}
	stopped        atomic.Bool
	prompt         string
}

func (w *WasmIO) SetPrompt(prompt string) {
	if w.stopped.Load() {
		return
	}
	w.prompt = prompt
}

func (w *WasmIO) Print(args ...interface{}) {
	if w.stopped.Load() {
		return
	}
	text := fmt.Sprint(args...)
	if !w.outputCallback.IsUndefined() && !w.outputCallback.IsNull() {
		w.outputCallback.Invoke(text)
	}
}

func (w *WasmIO) Printf(format string, args ...interface{}) {
	if w.stopped.Load() {
		return
	}
	text := fmt.Sprintf(format, args...)
	if !w.outputCallback.IsUndefined() && !w.outputCallback.IsNull() {
		w.outputCallback.Invoke(text)
	}
}

func (w *WasmIO) Println(args ...interface{}) {
	if w.stopped.Load() {
		return
	}
	text := fmt.Sprint(args...) + "\n"
	if !w.outputCallback.IsUndefined() && !w.outputCallback.IsNull() {
		w.outputCallback.Invoke(text)
	}
}

func (w *WasmIO) ReadInput() (string, error) {
	select {
	case input := <-w.inputChan:
		return strings.TrimSpace(input), nil
	case <-w.stopChan:
		return "", errSessionStopped
	}
}

func (w *WasmIO) ReadPassword() (string, error) {
	// Signal JS to switch to password mode
	w.Print("<# password_mode #>")
	return w.ReadInput()
}

func (w *WasmIO) SetChoices(options []engine.ChoiceOption) {
	if w.stopped.Load() {
		return
	}
	if len(options) == 0 {
		clearFn := w.clearCallback
		if clearFn.IsUndefined() || clearFn.IsNull() {
			clearFn = js.Global().Get("clearChoices")
		}
		if !clearFn.IsUndefined() && !clearFn.IsNull() {
			clearFn.Invoke()
		}
		return
	}

	choiceFn := w.choiceCallback
	if choiceFn.IsUndefined() || choiceFn.IsNull() {
		choiceFn = js.Global().Get("renderChoices")
	}
	if !choiceFn.IsUndefined() && !choiceFn.IsNull() {
		jsOpts := make([]interface{}, len(options))
		for i, opt := range options {
			jsOpts[i] = map[string]interface{}{
				"key":         opt.Key,
				"value":       opt.Value,
				"label":       opt.Text,
				"text":        opt.Text,
				"description": opt.Description,
			}
		}
		choiceFn.Invoke(js.ValueOf(jsOpts))
	}
}

func (w *WasmIO) stop() {
	if w.stopped.CompareAndSwap(false, true) {
		close(w.stopChan)
	}
}

func (w *WasmIO) sendInput(text string) {
	if w.stopped.Load() {
		return
	}
	select {
	case <-w.finished:
		return
	default:
	}
	select {
	case w.inputChan <- text:
	case <-w.stopChan:
	case <-w.finished:
	}
}

func newWasmIO(args []js.Value, offset int) *WasmIO {
	io := &WasmIO{
		inputChan: make(chan string, 16),
		stopChan:  make(chan struct{}),
		finished:  make(chan struct{}),
	}
	if len(args) > offset {
		io.outputCallback = args[offset]
	}
	if len(args) > offset+1 {
		io.choiceCallback = args[offset+1]
	}
	if len(args) > offset+2 {
		io.clearCallback = args[offset+2]
	}
	return io
}

var (
	sessionMu      sync.Mutex
	activeIO       *WasmIO
	activeMemoryFS *engine.MemoryFS
	activeEngine   *engine.Engine
	activeStorage  *memoryStorage
)

func startSession(io *WasmIO, memFS *engine.MemoryFS, eng *engine.Engine, storage *memoryStorage, run func(*WasmIO)) {
	sessionMu.Lock()
	old := activeIO
	activeIO = io
	activeMemoryFS = memFS
	activeEngine = eng
	activeStorage = storage
	sessionMu.Unlock()
	if old != nil {
		old.stop()
	}
	go func() {
		defer close(io.finished)
		run(io)
	}()
}

func runEngine(io *WasmIO, e *engine.Engine, err error) {
	if err != nil {
		if !io.stopped.Load() {
			io.Print("Error initializing engine: " + err.Error() + "\n")
		}
		return
	}
	e.BasePath = "/"
	e.Run("EN")
	if !io.stopped.Load() {
		io.Print("\n[Game Over]\n")
	}
}

// memoryStorage is a fresh per-run in-memory engine.Storage for the playground.
type memoryStorage struct {
	mu    sync.Mutex
	files map[string][]byte
}

func newMemoryStorage() *memoryStorage {
	return &memoryStorage{files: make(map[string][]byte)}
}

func (s *memoryStorage) Read(path string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.files[path]
	if !ok {
		return nil, errors.New("file not found: " + path)
	}
	return append([]byte(nil), data...), nil
}

func (s *memoryStorage) Write(path string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[path] = append([]byte(nil), data...)
	return nil
}

func (s *memoryStorage) Delete(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, path)
	return nil
}

func (s *memoryStorage) Exists(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.files[path]
	return ok
}

func (s *memoryStorage) Rename(oldPath, newPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.files[oldPath]
	if !ok {
		return errors.New("file not found: " + oldPath)
	}
	s.files[newPath] = data
	delete(s.files, oldPath)
	return nil
}

func (s *memoryStorage) Snapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.files))
	for filePath, data := range s.files {
		out[filePath] = string(data)
	}
	return out
}

func jsFilesFromObject(obj js.Value) map[string]string {
	files := make(map[string]string)
	if obj.IsUndefined() || obj.IsNull() || obj.Type() != js.TypeObject {
		return files
	}
	keys := js.Global().Get("Object").Call("keys", obj)
	for i := 0; i < keys.Length(); i++ {
		key := keys.Index(i).String()
		value := obj.Get(key)
		if value.IsUndefined() || value.IsNull() {
			files[key] = ""
			continue
		}
		files[key] = value.String()
	}
	return files
}

func main() {
	done := make(chan struct{})

	// wasmSendInput(text) — called by JavaScript to send player input
	js.Global().Set("wasmSendInput", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if len(args) > 0 {
			sessionMu.Lock()
			io := activeIO
			sessionMu.Unlock()
			if io != nil {
				io.sendInput(args[0].String())
			}
		}
		return nil
	}))

	// wasmInit(outputCallback, [choiceCallback], [clearCallback]) — starts the
	// embedded game (used by the standalone WASM player build).
	js.Global().Set("wasmInit", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		io := newWasmIO(args, 0)
		startSession(io, nil, nil, nil, func(io *WasmIO) {
			storage := engine.NewWasmStorage()
			e, err := engine.NewEngineWithStorage(io, "data", false, false, nil, storage)
			runEngine(io, e, err)
		})
		return nil
	}))

	// wasmPlaygroundRun(files, outputCallback, [choiceCallback], [clearCallback]) —
	// starts a fresh game from an in-memory map of { "rooms/_main.if": "..." }.
	// Calling it again stops the previous session and starts a new one.
	js.Global().Set("wasmPlaygroundRun", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if len(args) < 2 {
			return nil
		}
		files := jsFilesFromObject(args[0])
		gameFS := engine.NewMemoryFS(files)
		storage := newMemoryStorage()
		io := newWasmIO(args, 1)
		e, err := engine.NewEngineWithFS(io, "data", gameFS, false, false, nil, storage)
		startSession(io, gameFS, e, storage, func(io *WasmIO) {
			runEngine(io, e, err)
		})
		return nil
	}))

	// wasmPlaygroundUpdateFiles(files) — atomically replaces the active
	// playground's in-memory game files without restarting the engine or
	// clearing game state. Changes take effect on the next turn/command.
	js.Global().Set("wasmPlaygroundUpdateFiles", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if len(args) < 1 {
			return js.ValueOf(false)
		}
		files := jsFilesFromObject(args[0])
		sessionMu.Lock()
		gameFS := activeMemoryFS
		sessionMu.Unlock()
		if gameFS == nil {
			return js.ValueOf(false)
		}
		gameFS.Replace(files)
		return js.ValueOf(true)
	}))

	// wasmPlaygroundGetState() — returns the playground's in-memory saved
	// state files (the active state file plus any save slots) for inspection.
	js.Global().Set("wasmPlaygroundGetState", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		sessionMu.Lock()
		e := activeEngine
		storage := activeStorage
		sessionMu.Unlock()

		result := map[string]interface{}{
			"currentPath": "",
			"files":       []interface{}{},
		}
		if e == nil || storage == nil {
			return js.ValueOf(result)
		}
		// Flush any pending in-memory state so the snapshot reflects the latest turn.
		_ = e.FlushState()
		currentPath := e.CurrentStatePath()
		snapshot := storage.Snapshot()
		paths := make([]string, 0, len(snapshot))
		for filePath := range snapshot {
			paths = append(paths, filePath)
		}
		sort.Strings(paths)
		files := make([]interface{}, 0, len(paths))
		for _, filePath := range paths {
			files = append(files, map[string]interface{}{
				"path":      filePath,
				"name":      path.Base(filePath),
				"isCurrent": filePath == currentPath,
				"content":   snapshot[filePath],
			})
		}
		result["currentPath"] = currentPath
		result["files"] = files
		return js.ValueOf(result)
	}))

	// wasmPlaygroundSetStateValue(filePath, key, value) — edits one stored
	// value in the active state file or a save slot. Returns true on success.
	js.Global().Set("wasmPlaygroundSetStateValue", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if len(args) < 3 {
			return js.ValueOf(false)
		}
		filePath := args[0].String()
		key := strings.TrimSpace(args[1].String())
		value := args[2].String()
		if key == "" || filePath == "" {
			return js.ValueOf(false)
		}
		sessionMu.Lock()
		e := activeEngine
		storage := activeStorage
		sessionMu.Unlock()
		if storage == nil {
			return js.ValueOf(false)
		}

		if e != nil && filePath == e.CurrentStatePath() {
			e.WriteKeyValueDirect(key, value)
			if err := e.FlushState(); err != nil {
				return js.ValueOf(false)
			}
			return js.ValueOf(true)
		}

		snapshot := storage.Snapshot()
		content, ok := snapshot[filePath]
		if !ok {
			return js.ValueOf(false)
		}
		values := parseStateContent(content)
		values[key] = value
		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var builder strings.Builder
		for _, k := range keys {
			builder.WriteString(k)
			builder.WriteString(" ")
			builder.WriteString(values[k])
			builder.WriteString("\n")
		}
		if err := storage.Write(filePath, []byte(builder.String())); err != nil {
			return js.ValueOf(false)
		}
		return js.ValueOf(true)
	}))

	// Block forever — WASM must not return from main
	<-done
}

func parseStateContent(content string) map[string]string {
	values := make(map[string]string)
	content = strings.ReplaceAll(content, "\r\n", "\n")
	for _, line := range strings.Split(content, "\n") {
		if line == "" || strings.HasPrefix(line, "'") {
			continue
		}
		parts := strings.SplitN(line, " ", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		if key == "" {
			continue
		}
		values[key] = strings.TrimSpace(parts[1])
	}
	return values
}
