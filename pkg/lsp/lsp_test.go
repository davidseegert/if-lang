package lsp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sendRPC(t *testing.T, buf *bytes.Buffer, msg any) {
	t.Helper()
	tr := NewTransport(nil, buf)
	if err := tr.WriteMessage(msg); err != nil {
		t.Fatalf("failed to write RPC message: %v", err)
	}
}

func TestLSPWorkflow(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	objectsDir := filepath.Join(tmpDir, "objects")
	wordsDir := filepath.Join(tmpDir, "words")
	for _, d := range []string{roomsDir, objectsDir, wordsDir} {
		_ = os.MkdirAll(d, 0755)
	}

	kitchenPath := filepath.Join(roomsDir, "kitchen.if")
	_ = os.WriteFile(kitchenPath, []byte("A warm kitchen.\n@ Key\n    A brass key.\n"), 0644)

	wordsPath := filepath.Join(wordsDir, "heal.if")
	_ = os.WriteFile(wordsPath, []byte("^ heal <number&amount>\n    : print &amount\n^ sum_all &head ...\n    : print &head\n"), 0644)

	hallPath := filepath.Join(roomsDir, "hall.if")
	hallText := strings.Join([]string{
		"The grand hall.",
		"@ Lamp",
		"    A shiny lamp.",
		"    ! take",
		"        : player_take @Lamp",
		"! north",
		"    : goto #kitchen",
		"    : goto #missing_room",
		"! cast",
		"    : heal 5",
		"    : sum_all 1 2",
	}, "\n")
	_ = os.WriteFile(hallPath, []byte(hallText), 0644)

	var inBuf bytes.Buffer
	var outBuf bytes.Buffer

	// 1. initialize
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"rootUri": PathToURI(tmpDir),
		},
	})

	// 2. textDocument/didOpen (should trigger publishDiagnostics for #missing_room)
	hallURI := PathToURI(hallPath)
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didOpen",
		"params": map[string]any{
			"textDocument": map[string]any{
				"uri":        hallURI,
				"languageId": "if",
				"version":    1,
				"text":       hallText,
			},
		},
	})

	// 3. textDocument/completion on `#` at line 6 ("    : goto #kitchen")
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "textDocument/completion",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": hallURI},
			"position":     map[string]any{"line": 6, "character": 12},
		},
	})

	// 4. textDocument/hover on `goto` at line 6
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "textDocument/hover",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": hallURI},
			"position":     map[string]any{"line": 6, "character": 8},
		},
	})

	// 5. textDocument/definition on `#kitchen` at line 6
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "textDocument/definition",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": hallURI},
			"position":     map[string]any{"line": 6, "character": 14},
		},
	})

	// 6. textDocument/documentSymbol
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "textDocument/documentSymbol",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": hallURI},
		},
	})

	// 6.5 hover on custom word `heal`
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "textDocument/hover",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": hallURI},
			"position":     map[string]any{"line": 9, "character": 7},
		},
	})

	// 6.6 hover on variadic custom word `sum_all`
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      8,
		"method":  "textDocument/hover",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": hallURI},
			"position":     map[string]any{"line": 10, "character": 7},
		},
	})

	// 7. shutdown & exit
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "shutdown",
	})
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0",
		"method":  "exit",
	})

	srv := NewServer(&inBuf, &outBuf, tmpDir)
	if err := srv.Serve(); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}

	// Read all responses and notifications from outBuf
	outTransport := NewTransport(&outBuf, nil)
	gotDiagnostics := false
	gotCompletions := false
	gotHover := false
	gotDefinition := false
	gotSymbols := false
	gotCustomWordHover := false
	gotVariadicHover := false

	for {
		raw, err := outTransport.ReadMessage()
		if err != nil {
			break
		}
		var env struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("failed to unmarshal output message: %v", err)
		}

		if env.Method == "textDocument/publishDiagnostics" {
			var p PublishDiagnosticsParams
			_ = json.Unmarshal(env.Params, &p)
			if len(p.Diagnostics) == 1 && p.Diagnostics[0].Code == "missing-room" {
				gotDiagnostics = true
			}
		}

		switch env.ID {
		case 2: // completion
			var items []CompletionItem
			_ = json.Unmarshal(env.Result, &items)
			for _, it := range items {
				if it.Label == "#kitchen" {
					gotCompletions = true
				}
			}
		case 3: // hover
			var h Hover
			_ = json.Unmarshal(env.Result, &h)
			if strings.Contains(h.Contents.Value, "goto") && strings.Contains(h.Contents.Value, "Right-to-Left Evaluation Order") {
				gotHover = true
			}
		case 4: // definition
			var locs []Location
			_ = json.Unmarshal(env.Result, &locs)
			if len(locs) == 1 && strings.HasSuffix(locs[0].URI, "kitchen.if") {
				gotDefinition = true
			}
		case 5: // documentSymbol
			var syms []DocumentSymbol
			_ = json.Unmarshal(env.Result, &syms)
			if len(syms) >= 2 && syms[0].Name == "Lamp" && len(syms[0].Children) == 1 {
				gotSymbols = true
			}
		case 7: // custom word hover
			var h Hover
			_ = json.Unmarshal(env.Result, &h)
			if strings.Contains(h.Contents.Value, "^ heal <number&amount>") {
				gotCustomWordHover = true
			}
		case 8: // variadic custom word hover
			var h Hover
			_ = json.Unmarshal(env.Result, &h)
			if strings.Contains(h.Contents.Value, "^ sum_all &head ...") {
				gotVariadicHover = true
			}
		}
	}

	if !gotDiagnostics {
		t.Errorf("expected publishDiagnostics with 'missing-room'")
	}
	if !gotCompletions {
		t.Errorf("expected '#kitchen' in completion items")
	}
	if !gotHover {
		t.Errorf("expected hover markdown with stack effect and evaluation order")
	}
	if !gotDefinition {
		t.Errorf("expected definition location pointing to kitchen.if")
	}
	if !gotSymbols {
		t.Errorf("expected hierarchical document symbols")
	}
	if !gotCustomWordHover {
		t.Errorf("expected custom word hover with parameter signature")
	}
	if !gotVariadicHover {
		t.Errorf("expected variadic custom word hover with '...' signature")
	}
}
