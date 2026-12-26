package lint

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/davidseegert/if-lang/pkg/ir"
)

// Reference represents a single symbol occurrence (definition or usage) in a .if file.
// Location spans ONLY the bare identifier name (without leading sigils like #, @, $, &, ^, ~),
// making it directly usable for LSP references and rename edits.
type Reference struct {
	Kind         SymbolKind `json:"kind"`
	Name         string     `json:"name"`
	NormName     string     `json:"normName"`
	Location     Location   `json:"location"`
	Raw          string     `json:"raw"`
	IsDefinition bool       `json:"isDefinition"`
	Scope        string     `json:"scope"`
}

// RoomEdge represents a directed transition from one room to another (e.g. `: goto #kitchen`).
type RoomEdge struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Command  string   `json:"command,omitempty"`
	Location Location `json:"location"`
}

// RoomNode represents a room in the project's room connectivity graph.
type RoomNode struct {
	Name         string     `json:"name"`
	File         string     `json:"file"`
	Preview      string     `json:"preview,omitempty"`
	Start        bool       `json:"start"`
	Reachable    bool       `json:"reachable"`
	HasExit      bool       `json:"hasExit"` // true if room has outgoing goto, quit, or reset
	ObjectCount  int        `json:"objectCount"`
	CommandCount int        `json:"commandCount"`
	Incoming     []RoomEdge `json:"incoming,omitempty"`
	Outgoing     []RoomEdge `json:"outgoing,omitempty"`
}

// RoomGraph holds the room connectivity graph for the indexed workspace.
type RoomGraph struct {
	StartRoom string     `json:"startRoom"`
	Nodes     []RoomNode `json:"nodes"`
	Edges     []RoomEdge `json:"edges"`
}

// WorkspaceFiles returns all .if files in GameDir merged with any open overlays, sorted.
func (idx *Index) WorkspaceFiles() []string {
	seen := make(map[string]bool)
	var files []string
	if idx.GameDir != "" {
		_ = filepath.WalkDir(idx.GameDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") || !strings.HasSuffix(d.Name(), ".if") {
				return nil
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				abs = path
			}
			if !seen[abs] {
				seen[abs] = true
				files = append(files, abs)
			}
			return nil
		})
	}
	for path := range idx.Overlays {
		if !seen[path] && strings.HasSuffix(path, ".if") {
			seen[path] = true
			files = append(files, path)
		}
	}
	sort.Strings(files)
	return files
}

// RoomNameForFile returns the room name (without '#') if filePath is inside rooms/, else "".
func (idx *Index) RoomNameForFile(filePath string) string {
	if idx.GameDir == "" {
		return ""
	}
	roomsDir := filepath.Join(idx.GameDir, "rooms")
	absFile, err1 := filepath.Abs(filePath)
	absRooms, err2 := filepath.Abs(roomsDir)
	if err1 != nil || err2 != nil {
		return ""
	}
	rel, err := filepath.Rel(absRooms, absFile)
	if err != nil || strings.HasPrefix(rel, "..") || !strings.HasSuffix(rel, ".if") {
		return ""
	}
	return filepath.ToSlash(strings.TrimSuffix(rel, ".if"))
}

// FileScope returns "#<room>" for room files or "global" otherwise.
func (idx *Index) FileScope(filePath string) string {
	if rn := idx.RoomNameForFile(filePath); rn != "" {
		return "#" + rn
	}
	return "global"
}

// CollectAllReferences scans every .if file in the workspace and collects all symbol references.
func (idx *Index) CollectAllReferences() []Reference {
	var refs []Reference
	for _, f := range idx.WorkspaceFiles() {
		base := strings.ToLower(filepath.Base(f))
		slash := filepath.ToSlash(f)
		if base == "aliases.if" || strings.Contains(slash, "/aliases/") ||
			base == "ignore.if" || strings.Contains(slash, "/ignore/") {
			continue
		}
		content, err := idx.ReadFile(f)
		if err != nil {
			continue
		}
		refs = append(refs, idx.CollectFileReferences(f, content)...)
	}
	return refs
}

// CollectFileReferences scans a single .if document for all symbol definitions and usages.
func (idx *Index) CollectFileReferences(filePath, content string) []Reference {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	scope := idx.FileScope(filePath)
	var refs []Reference

	addRef := func(kind SymbolKind, name string, line, startCol, endCol int, raw string, isDef bool) {
		if name == "" || startCol < 0 || endCol <= startCol {
			return
		}
		refs = append(refs, Reference{
			Kind:         kind,
			Name:         name,
			NormName:     NormalizeKey(name),
			Location:     Location{File: filePath, Line: line, StartCol: startCol, EndCol: endCol},
			Raw:          raw,
			IsDefinition: isDef,
			Scope:        scope,
		})
	}

	// Scan a single token for room/object/variable/word references.
	scanToken := func(lineIdx int, tok Token, inScript bool) {
		raw := tok.Value
		colOffset := 0
		if strings.HasPrefix(raw, "..") {
			raw = raw[2:]
			colOffset = 2
		}
		if raw == "" || strings.HasPrefix(raw, "\"") {
			return
		}
		baseCol := tok.StartCol + colOffset

		// 1. Word reference (~word, ~@obj^word, ~#room^word) or explicit call (^word, @obj^word, #room^word)
		if pt, ok := ir.ParseWordRefTarget(raw); ok {
			emitWordTargetRefs(raw, baseCol, lineIdx, pt, addRef)
			return
		}
		if pt, ok := ir.ParseWordCallTarget(raw); ok {
			emitWordTargetRefs(raw, baseCol, lineIdx, pt, addRef)
			return
		}

		// 2. Compound room+object+var (#room@obj$var, #room@obj, #room$var)
		if strings.HasPrefix(raw, "#") {
			rest := raw[1:]
			atIdx := strings.Index(rest, "@")
			dolIdx := strings.Index(rest, "$")
			roomEnd := len(rest)
			if atIdx != -1 && atIdx < roomEnd {
				roomEnd = atIdx
			}
			if dolIdx != -1 && dolIdx < roomEnd {
				roomEnd = dolIdx
			}
			roomName := rest[:roomEnd]
			if roomName != "" && !strings.EqualFold(roomName, "_hidden") {
				addRef(SymbolRoom, roomName, lineIdx, baseCol+1, baseCol+1+len(roomName), raw, false)
			}
			if atIdx != -1 {
				objStart := atIdx + 1
				if objStart < len(rest) && rest[objStart] == '@' {
					objStart++
				}
				objEnd := len(rest)
				if dolIdx != -1 && dolIdx > objStart {
					objEnd = dolIdx
				}
				objName := rest[objStart:objEnd]
				if objName != "" {
					addRef(SymbolObject, objName, lineIdx, baseCol+1+objStart, baseCol+1+objEnd, raw, false)
				}
			}
			if dolIdx != -1 && dolIdx+1 < len(rest) {
				varName := rest[dolIdx+1:]
				addRef(SymbolVariable, varName, lineIdx, baseCol+1+dolIdx+1, baseCol+1+len(rest), raw, false)
			}
			return
		}

		// 3. Object or object$var (@obj, @@obj, @obj$var, @@obj$var)
		if strings.HasPrefix(raw, "@") {
			prefixLen := 1
			if strings.HasPrefix(raw, "@@") {
				prefixLen = 2
			}
			rest := raw[prefixLen:]
			if dolIdx := strings.Index(rest, "$"); dolIdx != -1 {
				objName := rest[:dolIdx]
				varName := rest[dolIdx+1:]
				if objName != "" {
					addRef(SymbolObject, objName, lineIdx, baseCol+prefixLen, baseCol+prefixLen+len(objName), raw, false)
				}
				if varName != "" {
					addRef(SymbolVariable, varName, lineIdx, baseCol+prefixLen+dolIdx+1, baseCol+len(raw), raw, false)
				}
				return
			}
			if rest != "" {
				addRef(SymbolObject, rest, lineIdx, baseCol+prefixLen, baseCol+len(raw), raw, false)
			}
			return
		}

		// 4. Variables ($var, $$var, &var)
		if strings.HasPrefix(raw, "$$") && len(raw) > 2 {
			varName := raw[2:]
			addRef(SymbolVariable, varName, lineIdx, baseCol+2, baseCol+len(raw), raw, false)
			return
		}
		if (strings.HasPrefix(raw, "$") || strings.HasPrefix(raw, "&")) && len(raw) > 1 {
			varName := raw[1:]
			addRef(SymbolVariable, varName, lineIdx, baseCol+1, baseCol+len(raw), raw, false)
			return
		}

		// 5. Bare custom word invocation on script/condition lines
		if inScript {
			if _, isBuiltIn := BuiltInWords[raw]; !isBuiltIn {
				norm := NormalizeKey(raw)
				if _, ok := idx.Words[norm]; ok || len(idx.ScopedWords[norm]) > 0 {
					addRef(SymbolWord, raw, lineIdx, baseCol, baseCol+len(raw), raw, false)
				}
			}
		}
	}

	for lineIdx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}
		tokens := TokenizeLine(line)
		if len(tokens) == 0 {
			continue
		}
		prefix := tokens[0].Value

		// Custom word header: `^ name [params...]` or `^name`
		if strings.HasPrefix(prefix, "^") {
			tokVals := make([]string, len(tokens))
			for i, t := range tokens {
				tokVals[i] = t.Value
			}
			wName, params, _, _, _ := ir.ParseWordHeader(tokVals)
			if wName != "" {
				if prefix == "^" && len(tokens) >= 2 {
					addRef(SymbolWord, wName, lineIdx, tokens[1].StartCol, tokens[1].EndCol, tokens[1].Value, true)
				} else if len(prefix) > 1 {
					addRef(SymbolWord, wName, lineIdx, tokens[0].StartCol+1, tokens[0].EndCol, tokens[0].Value, true)
				}
			}
			// Index typed/temp param declarations like &amount or <number&amount>
			paramStart := 2
			if prefix != "^" {
				paramStart = 1
			}
			for i := paramStart; i < len(tokens) && i-paramStart < len(params); i++ {
				p := params[i-paramStart]
				if p.VarName != "" {
					if idxInTok := strings.LastIndex(tokens[i].Value, p.VarName); idxInTok >= 0 {
						sc := tokens[i].StartCol + idxInTok
						addRef(SymbolVariable, p.VarName, lineIdx, sc, sc+len(p.VarName), tokens[i].Value, true)
					}
				}
			}
			continue
		}

		switch prefix {
		case "@", "@*":
			if len(tokens) >= 2 {
				name, _, parent := parseObjectHeaderNames(tokens)
				if name != "" {
					addRef(SymbolObject, name, lineIdx, tokens[1].StartCol, tokens[1].StartCol+len(name), tokens[1].Value, true)
				}
				if parent != "" {
					for i := 1; i < len(tokens)-1; i++ {
						if tokens[i].Value == "<" {
							ptok := tokens[i+1]
							addRef(SymbolObject, ptok.Value, lineIdx, ptok.StartCol, ptok.EndCol, ptok.Value, false)
							break
						}
					}
				}
			}

		case "$", "$*", "&":
			if len(tokens) >= 2 {
				rawName := tokens[1].Value
				clean := strings.TrimLeft(rawName, "$&")
				offset := len(rawName) - len(clean)
				addRef(SymbolVariable, clean, lineIdx, tokens[1].StartCol+offset, tokens[1].EndCol, rawName, true)
				// Value expression on same line may reference a room/object/var (e.g. `$ start #hall`)
				for _, tok := range tokens[2:] {
					scanToken(lineIdx, tok, false)
				}
			}

		case "!":
			for _, tok := range tokens[1:] {
				for _, part := range commandTokenParts(tok) {
					if spec, ok := ir.ParsePlaceholderSpec(part.Value); ok && spec.VarName != "" {
						if idxInPart := strings.Index(part.Value, spec.VarName); idxInPart >= 0 {
							sc := part.StartCol + idxInPart
							addRef(SymbolVariable, spec.VarName, lineIdx, sc, sc+len(spec.VarName), part.Value, true)
						}
					}
				}
			}

		case ":", ";", "?", "~", "%":
			scriptToks := TokenizeScriptLine(line)
			for i := 1; i < len(scriptToks); i++ {
				scanToken(lineIdx, scriptToks[i], true)
			}

		case ">":
			// Choice prompt or typed input prompt (`> <text$name>`)
			if len(tokens) >= 2 {
				if spec, ok := ir.ParsePlaceholderSpec(tokens[1].Value); ok && spec.VarName != "" {
					if idxInTok := strings.Index(tokens[1].Value, spec.VarName); idxInTok >= 0 {
						sc := tokens[1].StartCol + idxInTok
						addRef(SymbolVariable, spec.VarName, lineIdx, sc, sc+len(spec.VarName), tokens[1].Value, true)
					}
					continue
				}
			}
			for _, tok := range tokens[1:] {
				scanToken(lineIdx, tok, false)
			}

		default:
			if strings.HasPrefix(prefix, "%") && len(prefix) > 1 {
				loopVar := prefix[1:]
				addRef(SymbolVariable, loopVar, lineIdx, tokens[0].StartCol+1, tokens[0].EndCol, prefix, true)
				for _, tok := range tokens[1:] {
					scanToken(lineIdx, tok, false)
				}
				continue
			}
			if strings.HasPrefix(prefix, "&") && len(prefix) > 1 {
				varName := prefix[1:]
				addRef(SymbolVariable, varName, lineIdx, tokens[0].StartCol+1, tokens[0].EndCol, prefix, true)
				for _, tok := range tokens[1:] {
					scanToken(lineIdx, tok, false)
				}
				continue
			}
			// Check for inline choice condition `0 Label ? <cond>`
			condIdx := -1
			for i := 1; i < len(tokens); i++ {
				if tokens[i].Value == "?" {
					condIdx = i
					break
				}
			}
			if condIdx != -1 {
				for i := 0; i < condIdx; i++ {
					scanToken(lineIdx, tokens[i], false)
				}
				condToks := NormalizeScriptTokens(tokens[condIdx+1:])
				for _, tok := range condToks {
					scanToken(lineIdx, tok, true)
				}
			} else {
				// Plain prose line (interpolated variables / refs)
				for _, tok := range tokens {
					scanToken(lineIdx, tok, false)
				}
			}
		}
	}

	return refs
}

func emitWordTargetRefs(
	raw string,
	baseCol, lineIdx int,
	pt ir.ParsedWordTarget,
	addRef func(kind SymbolKind, name string, line, startCol, endCol int, raw string, isDef bool),
) {
	if pt.Room != "" {
		if pos := strings.Index(raw, "#"+pt.Room); pos >= 0 {
			sc := baseCol + pos + 1
			addRef(SymbolRoom, pt.Room, lineIdx, sc, sc+len(pt.Room), raw, false)
		}
	}
	if pt.Obj != "" {
		if pos := strings.Index(raw, "@"+pt.Obj); pos >= 0 {
			sc := baseCol + pos + 1
			addRef(SymbolObject, pt.Obj, lineIdx, sc, sc+len(pt.Obj), raw, false)
		}
	}
	if pt.WordName != "" {
		if pos := strings.LastIndex(raw, pt.WordName); pos >= 0 {
			sc := baseCol + pos
			addRef(SymbolWord, pt.WordName, lineIdx, sc, sc+len(pt.WordName), raw, false)
		}
	}
}

// FindReferences returns all references to (kind, name) across the workspace.
func (idx *Index) FindReferences(kind SymbolKind, name string, includeDecl bool) []Reference {
	norm := NormalizeKey(name)
	all := idx.CollectAllReferences()
	var out []Reference
	for _, r := range all {
		if r.Kind != kind || r.NormName != norm {
			continue
		}
		if !includeDecl && r.IsDefinition {
			continue
		}
		out = append(out, r)
	}
	return out
}

// BuildRoomGraph analyzes all rooms and `goto` transitions to produce a connectivity graph.
func (idx *Index) BuildRoomGraph() RoomGraph {
	graph := RoomGraph{
		StartRoom: idx.StartRoom,
	}
	if len(idx.Rooms) == 0 {
		return graph
	}

	// Pick start room: configured StartRoom if present, else _main, else first sorted room
	startNorm := NormalizeKey(idx.StartRoom)
	if _, ok := idx.Rooms[startNorm]; !ok {
		if _, ok := idx.Rooms["_main"]; ok {
			startNorm = "_main"
			graph.StartRoom = "_main"
		} else {
			var names []string
			for k := range idx.Rooms {
				names = append(names, k)
			}
			sort.Strings(names)
			startNorm = names[0]
			graph.StartRoom = idx.Rooms[startNorm].Name
		}
	} else {
		graph.StartRoom = idx.Rooms[startNorm].Name
	}

	nodeMap := make(map[string]*RoomNode, len(idx.Rooms))
	for norm, r := range idx.Rooms {
		nodeMap[norm] = &RoomNode{
			Name:    r.Name,
			File:    r.Location.File,
			Preview: r.Documentation,
			Start:   norm == startNorm,
		}
	}

	// Scan each room file for outgoing goto edges, quit/reset, object & command counts.
	for norm, r := range idx.Rooms {
		content, err := idx.ReadFile(r.Location.File)
		if err != nil {
			continue
		}
		node := nodeMap[norm]
		lines := strings.Split(content, "\n")
		currentCmd := ""
		currentCmdIndent := -1

		for lineIdx, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "'") {
				continue
			}
			indent := countLeadingWhitespace(line)
			tokens := TokenizeLine(line)
			if len(tokens) == 0 {
				continue
			}
			if currentCmd != "" && indent <= currentCmdIndent && tokens[0].Value != "!" {
				currentCmd = ""
				currentCmdIndent = -1
			}
			switch tokens[0].Value {
			case "@", "@*":
				node.ObjectCount++
			case "!":
				node.CommandCount++
				if len(tokens) >= 2 {
					parts := make([]string, 0, len(tokens)-1)
					for _, t := range tokens[1:] {
						parts = append(parts, t.Value)
					}
					currentCmd = strings.Join(parts, " ")
					currentCmdIndent = indent
				}
			case ":", ";":
				stoks := TokenizeScriptLine(line)
				for i := 1; i < len(stoks); i++ {
					val := stoks[i].Value
					if val == "quit" || val == "reset" {
						node.HasExit = true
					}
					if val == "mud_login" {
						if targetNode, ok := nodeMap["_main"]; ok && norm != "_main" {
							cmdLabel := currentCmd
							if cmdLabel == "" {
								cmdLabel = "mud_login"
							}
							edge := RoomEdge{
								From:    r.Name,
								To:      targetNode.Name,
								Command: cmdLabel,
								Location: Location{
									File:     r.Location.File,
									Line:     lineIdx,
									StartCol: stoks[i].StartCol,
									EndCol:   stoks[i].EndCol,
								},
							}
							node.Outgoing = append(node.Outgoing, edge)
							node.HasExit = true
							targetNode.Incoming = append(targetNode.Incoming, edge)
							graph.Edges = append(graph.Edges, edge)
						} else {
							node.HasExit = true
						}
					}
					if val == "goto" && i+1 < len(stoks) {
						targetTok := stoks[i+1]
						if isRoomRef(targetTok.Value) {
							targetName := strings.TrimPrefix(targetTok.Value, "#")
							targetNorm := NormalizeKey(targetName)
							if targetNode, ok := nodeMap[targetNorm]; ok {
								edge := RoomEdge{
									From:    r.Name,
									To:      targetNode.Name,
									Command: currentCmd,
									Location: Location{
										File:     r.Location.File,
										Line:     lineIdx,
										StartCol: targetTok.StartCol,
										EndCol:   targetTok.EndCol,
									},
								}
								node.Outgoing = append(node.Outgoing, edge)
								node.HasExit = true
								targetNode.Incoming = append(targetNode.Incoming, edge)
								graph.Edges = append(graph.Edges, edge)
							}
						}
					}
				}
			}
		}
	}

	// Also check global commands/words for `goto #room` (marks target rooms as globally reachable)
	globalReachable := make(map[string]bool)
	for _, f := range idx.WorkspaceFiles() {
		if idx.RoomNameForFile(f) != "" {
			continue
		}
		content, err := idx.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(content, "\n") {
			trimmed := strings.TrimSpace(line)
			if len(trimmed) == 0 || (trimmed[0] != ':' && trimmed[0] != ';') {
				continue
			}
			stoks := TokenizeScriptLine(line)
			for i := 1; i < len(stoks); i++ {
				if stoks[i].Value == "mud_login" {
					if _, ok := nodeMap["_main"]; ok {
						globalReachable["_main"] = true
					}
				}
				if stoks[i].Value == "goto" && i+1 < len(stoks) && isRoomRef(stoks[i+1].Value) {
					targetNorm := NormalizeKey(strings.TrimPrefix(stoks[i+1].Value, "#"))
					if _, ok := nodeMap[targetNorm]; ok {
						globalReachable[targetNorm] = true
					}
				}
			}
		}
	}

	// BFS from start room (+ globally jumped-to rooms)
	queue := []string{startNorm}
	visited := map[string]bool{startNorm: true}
	for gn := range globalReachable {
		if !visited[gn] {
			visited[gn] = true
			queue = append(queue, gn)
		}
	}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		if n, ok := nodeMap[curr]; ok {
			n.Reachable = true
			for _, e := range n.Outgoing {
				tn := NormalizeKey(e.To)
				if !visited[tn] {
					visited[tn] = true
					queue = append(queue, tn)
				}
			}
		}
	}

	var keys []string
	for k := range nodeMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		graph.Nodes = append(graph.Nodes, *nodeMap[k])
	}
	return graph
}

// StoryDiagnostics produces advisory authoring diagnostics (unreachable rooms, dead-end rooms,
// unused variables/words/global objects) for a single file. Kept separate from ValidateDocument
// so strict CLI error checks stay clean while editors show helpful hints/warnings.
func (idx *Index) StoryDiagnostics(filePath, content string) []Diagnostic {
	var diags []Diagnostic
	baseName := strings.ToLower(filepath.Base(filePath))
	slashPath := filepath.ToSlash(filePath)
	if baseName == "aliases.if" || strings.Contains(slashPath, "/aliases/") ||
		baseName == "ignore.if" || strings.Contains(slashPath, "/ignore/") ||
		baseName == "config.if" {
		return diags
	}

	absPath, err := filepath.Abs(filePath)
	if err == nil {
		filePath = absPath
	}

	// 1. Room graph diagnostics (unreachable room / dead-end room)
	if roomName := idx.RoomNameForFile(filePath); roomName != "" && len(idx.Rooms) > 1 {
		graph := idx.BuildRoomGraph()
		roomNorm := NormalizeKey(roomName)
		for _, node := range graph.Nodes {
			if NormalizeKey(node.Name) != roomNorm {
				continue
			}
			if !node.Start && !node.Reachable {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     0,
					StartCol: 0,
					EndCol:   firstLineEndCol(content),
					Severity: SeverityInformation,
					Code:     "unreachable-room",
					Message:  fmt.Sprintf("Room '#%s' is not reachable from start room '#%s' via any 'goto'.", node.Name, graph.StartRoom),
				})
			}
			if !node.HasExit && len(node.Outgoing) == 0 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     0,
					StartCol: 0,
					EndCol:   firstLineEndCol(content),
					Severity: SeverityHint,
					Code:     "dead-end-room",
					Message:  fmt.Sprintf("Room '#%s' has no outgoing 'goto', 'quit', or 'reset' (possible dead end).", node.Name),
				})
			}
			break
		}
	}

	// 2. Unused variable / custom word / global object diagnostics
	allRefs := idx.CollectAllReferences()
	usageCount := make(map[string]int) // "<kind>:<normName>" -> count of non-definition references
	for _, r := range allRefs {
		if !r.IsDefinition {
			usageCount[string(r.Kind)+":"+r.NormName]++
		}
	}

	isGlobalObjFile := baseName == "objects.if" || strings.Contains(slashPath, "/objects/")
	fileRefs := idx.CollectFileReferences(filePath, content)
	seenDef := make(map[string]bool)

	for _, r := range fileRefs {
		if !r.IsDefinition {
			continue
		}
		key := string(r.Kind) + ":" + r.NormName
		if seenDef[key] {
			continue
		}
		seenDef[key] = true

		switch r.Kind {
		case SymbolVariable:
			// Ignore system/config underscore variables (e.g. $_start_room, _prompt, _message_*)
			if strings.HasPrefix(r.NormName, "_") {
				continue
			}
			if usageCount[key] == 0 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     r.Location.Line,
					StartCol: r.Location.StartCol,
					EndCol:   r.Location.EndCol,
					Severity: SeverityHint,
					Code:     "unused-variable",
					Message:  fmt.Sprintf("Variable '%s' is declared but never referenced.", r.Name),
				})
			}
		case SymbolWord:
			if ir.ValidCallbackNames[r.NormName] || r.NormName == "_enter" || r.NormName == "_exit" {
				continue
			}
			if usageCount[key] == 0 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     r.Location.Line,
					StartCol: r.Location.StartCol,
					EndCol:   r.Location.EndCol,
					Severity: SeverityHint,
					Code:     "unused-word",
					Message:  fmt.Sprintf("Custom word '^ %s' is defined but never called.", r.Name),
				})
			}
		case SymbolObject:
			if isGlobalObjFile && usageCount[key] == 0 {
				diags = append(diags, Diagnostic{
					File:     filePath,
					Line:     r.Location.Line,
					StartCol: r.Location.StartCol,
					EndCol:   r.Location.EndCol,
					Severity: SeverityHint,
					Code:     "unused-object",
					Message:  fmt.Sprintf("Global object '@%s' is never referenced or inherited.", r.Name),
				})
			}
		}
	}

	return diags
}

func firstLineEndCol(content string) int {
	nl := strings.IndexByte(content, '\n')
	if nl == -1 {
		if len(content) == 0 {
			return 1
		}
		return len(content)
	}
	if nl == 0 {
		return 1
	}
	return nl
}

// SuggestSimilar returns up to 3 candidate names within maxDist Levenshtein edits of target.
func SuggestSimilar(target string, candidates []string, maxDist int) []string {
	tNorm := NormalizeKey(target)
	if tNorm == "" {
		return nil
	}
	type scored struct {
		name string
		dist int
	}
	seen := make(map[string]bool)
	var matches []scored
	for _, c := range candidates {
		cNorm := NormalizeKey(c)
		if cNorm == "" || seen[cNorm] {
			continue
		}
		seen[cNorm] = true
		d := levenshtein(tNorm, cNorm)
		if d > 0 && d <= maxDist {
			matches = append(matches, scored{name: c, dist: d})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].dist != matches[j].dist {
			return matches[i].dist < matches[j].dist
		}
		return matches[i].name < matches[j].name
	})
	limit := 3
	if len(matches) < limit {
		limit = len(matches)
	}
	out := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, matches[i].name)
	}
	return out
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

// FileExists reports whether path exists and is not a directory.
func FileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
