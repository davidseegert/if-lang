package lsp

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/davidseegert/if-lang/pkg/lint"
	"github.com/davidseegert/if-lang/pkg/version"
)

// Server implements the Language Server Protocol for .if and .iftest files.
type Server struct {
	transport *Transport
	index     *lint.Index
	mu        sync.Mutex
	shutdown  bool
}

// NewServer creates a new LSP Server instance.
func NewServer(in io.Reader, out io.Writer, initialGameDir string) *Server {
	resolved := ""
	if initialGameDir != "" {
		resolved = lint.ResolveGameDir(initialGameDir)
	}
	idx := lint.NewIndex(resolved)
	if resolved != "" {
		_ = idx.Rebuild()
	}
	return &Server{
		transport: NewTransport(in, out),
		index:     idx,
	}
}

// Run starts the LSP server over os.Stdin and os.Stdout.
func Run(args []string) {
	gameDir := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if (arg == "--game" || arg == "-game") && i+1 < len(args) {
			gameDir = args[i+1]
			i++
		} else if strings.HasPrefix(arg, "--game=") || strings.HasPrefix(arg, "-game=") {
			parts := strings.SplitN(arg, "=", 2)
			gameDir = parts[1]
		}
	}

	srv := NewServer(os.Stdin, os.Stdout, gameDir)
	_ = srv.Serve()
}

// Serve runs the main JSON-RPC message loop until EOF or `exit`.
func (s *Server) Serve() error {
	for {
		payload, err := s.transport.ReadMessage()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		var msg IncomingMessage
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}

		if msg.Method == "exit" {
			return nil
		}

		s.handleMessage(msg)
	}
}

func (s *Server) handleMessage(msg IncomingMessage) {
	switch msg.Method {
	case "initialize":
		var params InitializeParams
		_ = json.Unmarshal(msg.Params, &params)
		s.onInitialize(msg.ID, params)

	case "initialized":
		// No response needed for notification

	case "shutdown":
		s.mu.Lock()
		s.shutdown = true
		s.mu.Unlock()
		s.reply(msg.ID, nil)

	case "textDocument/didOpen":
		var params DidOpenTextDocumentParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			s.onDidOpen(params)
		}

	case "textDocument/didChange":
		var params DidChangeTextDocumentParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			s.onDidChange(params)
		}

	case "textDocument/didSave":
		var params DidSaveTextDocumentParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			s.onDidSave(params)
		}

	case "textDocument/didClose":
		var params DidCloseTextDocumentParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			s.onDidClose(params)
		}

	case "textDocument/completion":
		var params TextDocumentPositionParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			items := s.onCompletion(params)
			s.reply(msg.ID, items)
		}

	case "textDocument/hover":
		var params TextDocumentPositionParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			hover := s.onHover(params)
			s.reply(msg.ID, hover)
		}

	case "textDocument/signatureHelp":
		var params SignatureHelpParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			sig := s.onSignatureHelp(params)
			s.reply(msg.ID, sig)
		}

	case "textDocument/definition":
		var params TextDocumentPositionParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			locs := s.onDefinition(params)
			s.reply(msg.ID, locs)
		}

	case "textDocument/references":
		var params ReferenceParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			locs := s.onReferences(params)
			s.reply(msg.ID, locs)
		}

	case "textDocument/prepareRename":
		var params TextDocumentPositionParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			res := s.onPrepareRename(params)
			s.reply(msg.ID, res)
		}

	case "textDocument/rename":
		var params RenameParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			edit := s.onRename(params)
			s.reply(msg.ID, edit)
		}

	case "textDocument/codeAction":
		var params CodeActionParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			actions := s.onCodeAction(params)
			s.reply(msg.ID, actions)
		}

	case "textDocument/codeLens":
		var params CodeLensParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			lenses := s.onCodeLens(params)
			s.reply(msg.ID, lenses)
		}

	case "textDocument/documentSymbol":
		var params DocumentSymbolParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			syms := s.onDocumentSymbol(params)
			s.reply(msg.ID, syms)
		}

	case "workspace/symbol":
		var params WorkspaceSymbolParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			syms := s.onWorkspaceSymbol(params)
			s.reply(msg.ID, syms)
		}

	case "textDocument/formatting":
		var params DocumentFormattingParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			edits := s.onFormatting(params)
			s.reply(msg.ID, edits)
		}

	case "textDocument/foldingRange":
		var params FoldingRangeParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			ranges := s.onFoldingRange(params)
			s.reply(msg.ID, ranges)
		}

	case "textDocument/inlayHint":
		var params InlayHintParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			hints := s.onInlayHint(params)
			s.reply(msg.ID, hints)
		}

	case "textDocument/semanticTokens/full":
		var params SemanticTokensParams
		if err := json.Unmarshal(msg.Params, &params); err == nil {
			tokens := s.onSemanticTokensFull(params)
			s.reply(msg.ID, tokens)
		}

	case "if/roomGraph":
		res := s.onRoomGraph()
		s.reply(msg.ID, res)

	default:
		// If it's a request (has an ID), respond with nil result so client doesn't hang
		if len(msg.ID) > 0 && string(msg.ID) != "null" {
			s.reply(msg.ID, nil)
		}
	}
}

func (s *Server) onInitialize(id json.RawMessage, params InitializeParams) {
	s.mu.Lock()
	if s.index.GameDir == "" {
		rootCandidate := ""
		if len(params.WorkspaceFolders) > 0 {
			rootCandidate = URIToPath(params.WorkspaceFolders[0].URI)
		} else if params.RootURI != "" {
			rootCandidate = URIToPath(params.RootURI)
		} else if params.RootPath != "" {
			rootCandidate = params.RootPath
		}
		if rootCandidate != "" {
			s.index.GameDir = lint.ResolveGameDir(rootCandidate)
			_ = s.index.Rebuild()
		}
	}
	s.mu.Unlock()

	res := InitializeResult{
		Capabilities: ServerCapabilities{
			TextDocumentSync: 1, // Full document sync
			CompletionProvider: &CompletionOptions{
				TriggerCharacters: []string{"#", "@", "$", "&", ":", ";", "~", "^", "<", " "},
			},
			HoverProvider: true,
			SignatureHelpProvider: &SignatureHelpOptions{
				TriggerCharacters: []string{" ", "("},
			},
			DefinitionProvider:         true,
			ReferencesProvider:         true,
			DocumentSymbolProvider:     true,
			WorkspaceSymbolProvider:    true,
			CodeActionProvider:         true,
			CodeLensProvider:           &CodeLensOptions{},
			DocumentFormattingProvider: true,
			RenameProvider:             &RenameOptions{PrepareProvider: true},
			FoldingRangeProvider:       true,
			InlayHintProvider:          true,
			SemanticTokensProvider: &SemanticTokensOptions{
				Legend: SemanticTokensLegend{
					TokenTypes:     semanticTokenTypes,
					TokenModifiers: semanticTokenModifiers,
				},
				Full: true,
			},
		},
		ServerInfo: &ServerInfo{
			Name:    "if-lsp",
			Version: version.Current(),
		},
	}
	s.reply(id, res)
}

func (s *Server) ensureGameDirForFile(filePath string) {
	if s.index.GameDir == "" {
		s.index.GameDir = lint.ResolveGameDir(filePath)
	} else {
		// If the opened file belongs to a different game root (e.g. data_test vs data), resolve from file
		candidate := lint.ResolveGameDir(filePath)
		if candidate != "" && candidate != s.index.GameDir {
			s.index.GameDir = candidate
		}
	}
}

func isIfTestFile(filePath string) bool {
	return strings.HasSuffix(strings.ToLower(filePath), ".iftest")
}

func (s *Server) validateForEditor(filePath, text string) []lint.Diagnostic {
	if isIfTestFile(filePath) {
		return validateIfTest(filePath, text)
	}
	diags := s.index.ValidateDocument(filePath, text)
	story := s.index.StoryDiagnostics(filePath, text)
	return append(diags, story...)
}

func (s *Server) onDidOpen(params DidOpenTextDocumentParams) {
	filePath := URIToPath(params.TextDocument.URI)
	s.mu.Lock()
	s.ensureGameDirForFile(filePath)
	s.index.SetOverlay(filePath, params.TextDocument.Text)
	if !isIfTestFile(filePath) {
		_ = s.index.Rebuild()
	}
	diags := s.validateForEditor(filePath, params.TextDocument.Text)
	s.mu.Unlock()

	s.publishDiagnostics(params.TextDocument.URI, diags)
}

func (s *Server) onDidChange(params DidChangeTextDocumentParams) {
	if len(params.ContentChanges) == 0 {
		return
	}
	text := params.ContentChanges[len(params.ContentChanges)-1].Text
	filePath := URIToPath(params.TextDocument.URI)

	s.mu.Lock()
	s.ensureGameDirForFile(filePath)
	s.index.SetOverlay(filePath, text)
	if !isIfTestFile(filePath) {
		_ = s.index.Rebuild()
	}
	diags := s.validateForEditor(filePath, text)
	s.mu.Unlock()

	s.publishDiagnostics(params.TextDocument.URI, diags)
}

func (s *Server) onDidSave(params DidSaveTextDocumentParams) {
	filePath := URIToPath(params.TextDocument.URI)
	s.mu.Lock()
	s.ensureGameDirForFile(filePath)
	if params.Text != "" {
		s.index.SetOverlay(filePath, params.Text)
	} else {
		s.index.RemoveOverlay(filePath)
	}
	if !isIfTestFile(filePath) {
		_ = s.index.Rebuild()
	}
	content, _ := s.index.ReadFile(filePath)
	diags := s.validateForEditor(filePath, content)
	s.mu.Unlock()

	s.publishDiagnostics(params.TextDocument.URI, diags)
}

func (s *Server) onDidClose(params DidCloseTextDocumentParams) {
	filePath := URIToPath(params.TextDocument.URI)
	s.mu.Lock()
	s.index.RemoveOverlay(filePath)
	if !isIfTestFile(filePath) {
		_ = s.index.Rebuild()
	}
	s.mu.Unlock()
}

func (s *Server) publishDiagnostics(uri string, lintDiags []lint.Diagnostic) {
	lspDiags := make([]Diagnostic, 0, len(lintDiags))
	for _, d := range lintDiags {
		diag := Diagnostic{
			Range: Range{
				Start: Position{Line: d.Line, Character: d.StartCol},
				End:   Position{Line: d.Line, Character: d.EndCol},
			},
			Severity: int(d.Severity),
			Code:     d.Code,
			Source:   "if-lsp",
			Message:  d.Message,
		}
		if d.Code == "unused-variable" || d.Code == "unused-word" || d.Code == "unused-object" {
			diag.Tags = []int{DiagnosticTagUnnecessary}
		}
		lspDiags = append(lspDiags, diag)
	}
	_ = s.transport.WriteMessage(NotificationMessage{
		JSONRPC: "2.0",
		Method:  "textDocument/publishDiagnostics",
		Params: PublishDiagnosticsParams{
			URI:         uri,
			Diagnostics: lspDiags,
		},
	})
}

func (s *Server) reply(id json.RawMessage, result any) {
	if len(id) == 0 || string(id) == "null" {
		return
	}
	_ = s.transport.WriteMessage(ResponseMessage{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	})
}
