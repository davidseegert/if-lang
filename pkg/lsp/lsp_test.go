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

func TestLSPAdvancedFeatures(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	objectsDir := filepath.Join(tmpDir, "objects")
	wordsDir := filepath.Join(tmpDir, "words")
	for _, d := range []string{roomsDir, objectsDir, wordsDir} {
		_ = os.MkdirAll(d, 0755)
	}

	varsPath := filepath.Join(tmpDir, "variables.if")
	_ = os.WriteFile(varsPath, []byte("$ gold 10\n$ unused_var 5\n"), 0644)
	_ = os.WriteFile(filepath.Join(objectsDir, "Furniture.if"), []byte("@ Furniture\n    Solid.\n"), 0644)
	_ = os.WriteFile(filepath.Join(wordsDir, "heal.if"), []byte("^ heal <number&amount>\n    : print &amount\n^ unused_word\n    : print 1\n"), 0644)

	mainPath := filepath.Join(roomsDir, "_main.if")
	mainText := strings.Join([]string{
		"Main hall <# bold #>.",
		"$ local_flag 1",
		"@ Chair < Furniture",
		"    $ hp 5",
		"    A chair.",
		"! north",
		"    : goto #kitchen",
		"    : set $gold - 1 $gold",
		"    : heal 3",
		"    : print $local_flag",
		"    : print $gold_typo",
		"    : goto #kitchne",
	}, "\n")
	_ = os.WriteFile(mainPath, []byte(mainText), 0644)

	kitchenPath := filepath.Join(roomsDir, "kitchen.if")
	kitchenText := "The kitchen.\n$ stove_on 0\n@ Kettle\n    A kettle.\n! south\n    : goto #_main\n"
	_ = os.WriteFile(kitchenPath, []byte(kitchenText), 0644)

	orphanPath := filepath.Join(roomsDir, "secret.if")
	_ = os.WriteFile(orphanPath, []byte("A secret dead end.\n"), 0644)

	testPath := filepath.Join(tmpDir, "smoke.iftest")
	testText := "TEST basic\n    INPUT north\n    EXPECT kitchen\n"
	_ = os.WriteFile(testPath, []byte(testText), 0644)

	var inBuf bytes.Buffer
	var outBuf bytes.Buffer

	mainURI := PathToURI(mainPath)
	varsURI := PathToURI(varsPath)
	orphanURI := PathToURI(orphanPath)
	testURI := PathToURI(testPath)

	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"rootUri": PathToURI(tmpDir)}})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": mainURI, "languageId": "if", "version": 1, "text": mainText}}})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": varsURI, "languageId": "if", "version": 1, "text": "$ gold 10\n$ unused_var 5\n"}}})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": orphanURI, "languageId": "if", "version": 1, "text": "A secret dead end.\n"}}})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": testURI, "languageId": "iftest", "version": 1, "text": testText}}})

	// 2. references on $gold at line 7 ("    : set $gold - 1 $gold")
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "textDocument/references",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"position":     map[string]any{"line": 7, "character": 12},
			"context":      map[string]any{"includeDeclaration": true},
		},
	})
	// 3. prepareRename & 4. rename on #kitchen at line 6
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "textDocument/prepareRename",
		"params": map[string]any{"textDocument": map[string]any{"uri": mainURI}, "position": map[string]any{"line": 6, "character": 14}},
	})
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "textDocument/rename",
		"params": map[string]any{"textDocument": map[string]any{"uri": mainURI}, "position": map[string]any{"line": 6, "character": 14}, "newName": "pantry"},
	})
	// 5. codeAction for missing room #kitchne (should offer Create room + Replace with #kitchen)
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "textDocument/codeAction",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"range":        map[string]any{"start": map[string]any{"line": 11, "character": 11}, "end": map[string]any{"line": 11, "character": 19}},
			"context": map[string]any{
				"diagnostics": []map[string]any{{
					"range":   map[string]any{"start": map[string]any{"line": 11, "character": 11}, "end": map[string]any{"line": 11, "character": 19}},
					"code":    "missing-room",
					"message": "Room '#kitchne' does not exist",
				}},
			},
		},
	})
	// 6. signatureHelp on `: heal 3` at line 8
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 6, "method": "textDocument/signatureHelp",
		"params": map[string]any{"textDocument": map[string]any{"uri": mainURI}, "position": map[string]any{"line": 8, "character": 11}},
	})
	// 7. inlayHint on main.if
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "textDocument/inlayHint",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"range":        map[string]any{"start": map[string]any{"line": 0, "character": 0}, "end": map[string]any{"line": 11, "character": 0}},
		},
	})
	// 8. semanticTokens/full
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 8, "method": "textDocument/semanticTokens/full",
		"params": map[string]any{"textDocument": map[string]any{"uri": mainURI}},
	})
	// 9. workspace/symbol
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 9, "method": "workspace/symbol",
		"params": map[string]any{"query": "kit"},
	})
	// 10. formatting
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "textDocument/formatting",
		"params": map[string]any{"textDocument": map[string]any{"uri": mainURI}, "options": map[string]any{"tabSize": 2, "insertSpaces": true}},
	})
	// 11. foldingRange
	sendRPC(t, &inBuf, map[string]any{
		"jsonrpc": "2.0", "id": 11, "method": "textDocument/foldingRange",
		"params": map[string]any{"textDocument": map[string]any{"uri": mainURI}},
	})
	// 12. codeLens on main.if & 13. codeLens on .iftest
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "id": 12, "method": "textDocument/codeLens", "params": map[string]any{"textDocument": map[string]any{"uri": mainURI}}})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "id": 13, "method": "textDocument/codeLens", "params": map[string]any{"textDocument": map[string]any{"uri": testURI}}})
	// 14. custom if/roomGraph
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "id": 14, "method": "if/roomGraph"})
	// 15. compound completion `#kitchen$`
	compLine := mainText + "\n: print #kitchen$\n"
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "method": "textDocument/didChange", "params": map[string]any{"textDocument": map[string]any{"uri": mainURI, "version": 2}, "contentChanges": []map[string]any{{"text": compLine}}}})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "id": 15, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": mainURI}, "position": map[string]any{"line": 12, "character": 17}}})
	// 16. tag completion `<# `
	tagLine := mainText + "\n<# \n"
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "method": "textDocument/didChange", "params": map[string]any{"textDocument": map[string]any{"uri": mainURI, "version": 3}, "contentChanges": []map[string]any{{"text": tagLine}}}})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "id": 16, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": mainURI}, "position": map[string]any{"line": 12, "character": 3}}})

	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "id": 99, "method": "shutdown"})
	sendRPC(t, &inBuf, map[string]any{"jsonrpc": "2.0", "method": "exit"})

	srv := NewServer(&inBuf, &outBuf, tmpDir)
	if err := srv.Serve(); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}

	outTransport := NewTransport(&outBuf, nil)
	checks := map[string]bool{}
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
		_ = json.Unmarshal(raw, &env)

		if env.Method == "textDocument/publishDiagnostics" {
			var p PublishDiagnosticsParams
			_ = json.Unmarshal(env.Params, &p)
			for _, d := range p.Diagnostics {
				if d.Code == "unused-variable" && len(d.Tags) > 0 && d.Tags[0] == DiagnosticTagUnnecessary {
					checks["unused-var-diag"] = true
				}
				if d.Code == "unreachable-room" {
					checks["unreachable-room-diag"] = true
				}
				if d.Code == "dead-end-room" {
					checks["dead-end-room-diag"] = true
				}
			}
		}

		switch env.ID {
		case 2:
			var locs []Location
			_ = json.Unmarshal(env.Result, &locs)
			if len(locs) == 3 { // declaration in variables.if + 2 usages on line 7
				checks["references"] = true
			}
		case 3:
			var pr PrepareRenameResult
			_ = json.Unmarshal(env.Result, &pr)
			if pr.Placeholder == "kitchen" {
				checks["prepareRename"] = true
			}
		case 4:
			if strings.Contains(string(env.Result), `"kind":"rename"`) && strings.Contains(string(env.Result), "pantry") {
				checks["rename-room"] = true
			}
		case 5:
			var actions []CodeAction
			_ = json.Unmarshal(env.Result, &actions)
			hasCreate, hasFuzzy := false, false
			for _, a := range actions {
				if strings.Contains(a.Title, "Create room") {
					hasCreate = true
				}
				if strings.Contains(a.Title, "#kitchen") {
					hasFuzzy = true
				}
			}
			if hasCreate && hasFuzzy {
				checks["codeAction"] = true
			}
		case 6:
			var sh SignatureHelp
			_ = json.Unmarshal(env.Result, &sh)
			if len(sh.Signatures) == 1 && strings.Contains(sh.Signatures[0].Label, "heal") {
				checks["signatureHelp"] = true
			}
		case 7:
			var hints []InlayHint
			_ = json.Unmarshal(env.Result, &hints)
			hasSub, hasAmount := false, false
			for _, h := range hints {
				if h.Label == "sub:" {
					hasSub = true
				}
				if h.Label == "amount:" {
					hasAmount = true
				}
			}
			if hasSub && hasAmount {
				checks["inlayHint"] = true
			}
		case 8:
			var st SemanticTokens
			_ = json.Unmarshal(env.Result, &st)
			if len(st.Data) >= 20 {
				checks["semanticTokens"] = true
			}
		case 9:
			var syms []SymbolInformation
			_ = json.Unmarshal(env.Result, &syms)
			for _, s := range syms {
				if s.Name == "#kitchen" {
					checks["workspaceSymbol"] = true
				}
			}
		case 10:
			var edits []TextEdit
			_ = json.Unmarshal(env.Result, &edits)
			if len(edits) == 1 && strings.Contains(edits[0].NewText, "\n  A chair.") {
				checks["formatting"] = true
			}
		case 11:
			var fr []FoldingRange
			_ = json.Unmarshal(env.Result, &fr)
			if len(fr) >= 2 {
				checks["foldingRange"] = true
			}
		case 12:
			var lenses []CodeLens
			_ = json.Unmarshal(env.Result, &lenses)
			if len(lenses) >= 2 && strings.Contains(lenses[0].Command.Title, "Start room") {
				checks["codeLens-room"] = true
			}
		case 13:
			var lenses []CodeLens
			_ = json.Unmarshal(env.Result, &lenses)
			if len(lenses) == 1 && lenses[0].Command.Command == "if.runTestFile" {
				checks["codeLens-test"] = true
			}
		case 14:
			var rg RoomGraphResult
			_ = json.Unmarshal(env.Result, &rg)
			if rg.StartRoom == "_main" && len(rg.Nodes) == 3 && len(rg.Edges) == 2 {
				checks["roomGraph"] = true
			}
		case 15:
			var items []CompletionItem
			_ = json.Unmarshal(env.Result, &items)
			for _, it := range items {
				if it.Label == "$stove_on" {
					checks["compound-completion"] = true
				}
			}
		case 16:
			var items []CompletionItem
			_ = json.Unmarshal(env.Result, &items)
			for _, it := range items {
				if it.Label == "<# bold #>" {
					checks["tag-completion"] = true
				}
			}
		}
	}

	required := []string{
		"unused-var-diag", "unreachable-room-diag", "dead-end-room-diag",
		"references", "prepareRename", "rename-room", "codeAction",
		"signatureHelp", "inlayHint", "semanticTokens", "workspaceSymbol",
		"formatting", "foldingRange", "codeLens-room", "codeLens-test",
		"roomGraph", "compound-completion", "tag-completion",
	}
	for _, k := range required {
		if !checks[k] {
			t.Errorf("expected check %q to pass", k)
		}
	}
}

func TestMudLoginReachability(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	_ = os.MkdirAll(roomsDir, 0755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "objects"), 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "objects", "_player.if"), []byte("@ _player\n    $ _location #_login\n"), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "_login.if"), []byte("Login screen.\n! login\n    : mud_login \"alice\" \"secret\"\n"), 0644)
	mainPath := filepath.Join(roomsDir, "_main.if")
	mainText := "Main plaza.\n! north\n    : goto #tavern\n"
	_ = os.WriteFile(mainPath, []byte(mainText), 0644)
	_ = os.WriteFile(filepath.Join(roomsDir, "tavern.if"), []byte("Tavern.\n! south\n    : goto #_main\n"), 0644)

	idx := NewServer(nil, nil, tmpDir).index
	diags := idx.StoryDiagnostics(mainPath, mainText)
	for _, d := range diags {
		if d.Code == "unreachable-room" {
			t.Fatalf("expected #_main to be reachable via mud_login, got: %+v", d)
		}
	}
	graph := idx.BuildRoomGraph()
	if graph.StartRoom != "_login" {
		t.Fatalf("expected start room '_login', got %q", graph.StartRoom)
	}
	for _, n := range graph.Nodes {
		if !n.Reachable {
			t.Errorf("expected room %q to be reachable", n.Name)
		}
	}
}

func TestHiddenRoomCompletionAndLint(t *testing.T) {
	tmpDir := t.TempDir()
	roomsDir := filepath.Join(tmpDir, "rooms")
	_ = os.MkdirAll(roomsDir, 0755)
	mainPath := filepath.Join(roomsDir, "_main.if")
	text := "@ Key\n    A key.\n! a\n    : goto #\n    : object_move @Key #\n    : goto #_hidden\n"
	_ = os.WriteFile(mainPath, []byte(text), 0644)

	srv := NewServer(nil, nil, tmpDir)
	uri := PathToURI(mainPath)

	// 1. goto # should NOT suggest #_hidden
	gotoItems := srv.onCompletion(TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: 3, Character: 12},
	})
	for _, it := range gotoItems {
		if it.Label == "#_hidden" {
			t.Errorf("did not expect #_hidden completion after 'goto'")
		}
	}

	// 2. object_move @Key # SHOULD suggest #_hidden
	moveItems := srv.onCompletion(TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: 4, Character: 24},
	})
	foundHidden := false
	for _, it := range moveItems {
		if it.Label == "#_hidden" {
			foundHidden = true
		}
	}
	if !foundHidden {
		t.Errorf("expected #_hidden completion after 'object_move @Key #'")
	}

	// 3. goto #_hidden should produce invalid-goto-hidden error
	diags := srv.index.ValidateDocument(mainPath, text)
	foundErr := false
	for _, d := range diags {
		if d.Code == "invalid-goto-hidden" {
			foundErr = true
		}
	}
	if !foundErr {
		t.Errorf("expected 'invalid-goto-hidden' diagnostic, got %+v", diags)
	}
}
