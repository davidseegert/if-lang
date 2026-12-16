//go:build js && wasm

package main

import (
	"fmt"
	"strings"
	"syscall/js"

	"seegert.org/interactive-fiction/pkg/engine"
)

// WasmIO implements engine.IO using JavaScript callbacks.
// Output is sent to a JS function; input is received via a channel.
type WasmIO struct {
	outputCallback js.Value
	choiceCallback js.Value
	clearCallback  js.Value
	inputChan      chan string
	passwordMode   bool
	prompt         string
}

func (w *WasmIO) SetPrompt(prompt string) {
	w.prompt = prompt
}

func (w *WasmIO) Print(args ...interface{}) {
	text := fmt.Sprint(args...)
	if !w.outputCallback.IsUndefined() && !w.outputCallback.IsNull() {
		w.outputCallback.Invoke(text)
	}
}

func (w *WasmIO) Printf(format string, args ...interface{}) {
	text := fmt.Sprintf(format, args...)
	if !w.outputCallback.IsUndefined() && !w.outputCallback.IsNull() {
		w.outputCallback.Invoke(text)
	}
}

func (w *WasmIO) Println(args ...interface{}) {
	text := fmt.Sprint(args...) + "\n"
	if !w.outputCallback.IsUndefined() && !w.outputCallback.IsNull() {
		w.outputCallback.Invoke(text)
	}
}

func (w *WasmIO) ReadInput() (string, error) {
	// Block until JavaScript sends input via wasmSendInput
	input := <-w.inputChan
	return strings.TrimSpace(input), nil
}

func (w *WasmIO) ReadPassword() (string, error) {
	// Signal JS to switch to password mode
	w.Print("[[PASSWORD_MODE]]")
	return w.ReadInput()
}

func (w *WasmIO) SetChoices(options []engine.ChoiceOption) {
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
				"label":       opt.Text,
				"text":        opt.Text,
				"description": opt.Description,
			}
		}
		choiceFn.Invoke(js.ValueOf(jsOpts))
	}
}

func main() {
	done := make(chan struct{})
	wasmIO := &WasmIO{
		inputChan: make(chan string),
	}

	// wasmSendInput(text) — called by JavaScript to send player input
	js.Global().Set("wasmSendInput", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if len(args) > 0 {
			wasmIO.inputChan <- args[0].String()
		}
		return nil
	}))

	// wasmInit(outputCallback, [choiceCallback], [clearCallback]) — called by JavaScript to start the game engine
	js.Global().Set("wasmInit", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		if len(args) > 0 {
			wasmIO.outputCallback = args[0]
		}
		if len(args) > 1 {
			wasmIO.choiceCallback = args[1]
		}
		if len(args) > 2 {
			wasmIO.clearCallback = args[2]
		}

		go func() {
			// Create engine with WASM storage (localStorage) and embedded game data.
			// BasePath is set to "/" since all paths are virtual in WASM.
			storage := engine.NewWasmStorage()
			e, err := engine.NewEngineWithStorage(wasmIO, "data", false, false, nil, storage)
			if err != nil {
				if !wasmIO.outputCallback.IsUndefined() && !wasmIO.outputCallback.IsNull() {
					wasmIO.outputCallback.Invoke("Error initializing engine: " + err.Error() + "\n")
				}
				return
			}
			e.BasePath = "/"
			e.Run("EN")

			// Game loop ended (quit command)
			if !wasmIO.outputCallback.IsUndefined() && !wasmIO.outputCallback.IsNull() {
				wasmIO.outputCallback.Invoke("\n[Game Over]\n")
			}
		}()

		return nil
	}))

	// Block forever — WASM must not return from main
	<-done
}
