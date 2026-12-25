package engine

import (
	"path/filepath"
	"sort"
	"strings"
)

// maxRefPatternVariants bounds the cartesian product when a command pattern
// contains several object references. Alias lists are normally tiny; the cap
// is only a safety net against pathological input.
const maxRefPatternVariants = 256

// expandParsedCommandRefs rewrites @name and #room@name tokens in the command
// patterns of a freshly parsed file into the referenced object's stacked-@
// names. The expansion happens before matching, so every command stays an
// ordinary literal-word pattern and the runtime matcher is unchanged.
func (e *Engine) expandParsedCommandRefs(r *room, roomName string) {
	if r == nil {
		return
	}
	r.Commands = e.expandCommandList(r.Commands, roomName, r)
	for i := range r.Objects {
		r.Objects[i].Commands = e.expandCommandList(r.Objects[i].Commands, roomName, r)
	}
}

func (e *Engine) expandCommandList(cmds []command, roomName string, r *room) []command {
	if len(cmds) == 0 {
		return cmds
	}
	out := make([]command, 0, len(cmds))
	for _, cmd := range cmds {
		variants := e.expandCommandPattern(cmd.Names, roomName, r)
		if len(variants) == 0 {
			out = append(out, cmd)
			continue
		}
		seen := make(map[string]bool, len(variants))
		added := false
		for _, v := range variants {
			key := strings.Join(v, "\x00")
			if seen[key] {
				continue
			}
			seen[key] = true
			expanded := cmd
			expanded.Names = v
			out = append(out, expanded)
			added = true
		}
		if !added {
			out = append(out, cmd)
		}
	}
	return out
}

func (e *Engine) expandCommandPattern(pattern []string, roomName string, r *room) [][]string {
	variants := [][]string{{}}
	for _, tok := range pattern {
		if !isObjectRefToken(tok) {
			for i := range variants {
				variants[i] = append(variants[i], tok)
			}
			continue
		}
		alts, ok := e.resolveCommandObjectRef(tok, roomName, r)
		if !ok || len(alts) == 0 {
			for i := range variants {
				variants[i] = append(variants[i], tok)
			}
			continue
		}
		next := make([][]string, 0, len(variants)*len(alts))
		for _, v := range variants {
			for _, alt := range alts {
				nv := make([]string, 0, len(v)+len(alt))
				nv = append(nv, v...)
				nv = append(nv, alt...)
				next = append(next, nv)
				if len(next) >= maxRefPatternVariants {
					break
				}
			}
			if len(next) >= maxRefPatternVariants {
				break
			}
		}
		variants = next
	}
	return variants
}

func isObjectRefToken(tok string) bool {
	if strings.HasPrefix(tok, "@") && len(tok) > 1 {
		return true
	}
	return strings.HasPrefix(tok, "#") && strings.Contains(tok, "@")
}

// resolveCommandObjectRef resolves a pattern token with first-match semantics:
// the current room, then global objects, then other rooms. #room@name looks
// only in that room. No ambiguity resolution is attempted.
func (e *Engine) resolveCommandObjectRef(tok, roomName string, r *room) ([][]string, bool) {
	if strings.HasPrefix(tok, "#") {
		at := strings.Index(tok, "@")
		if at <= 1 || at == len(tok)-1 {
			return nil, false
		}
		wantRoom := strings.TrimPrefix(tok[:at], "#")
		name := tok[at+1:]
		if r != nil && sameRoomRef(roomName, wantRoom) {
			if o := findParsedObject(r.Objects, name); o != nil {
				return objectAltNames(o), true
			}
		}
		actual := e.findRoomName(wantRoom)
		if actual == "" {
			return nil, false
		}
		data, ok := e.getRoom("#" + actual)
		if !ok {
			return nil, false
		}
		if alts, ok := scanObjectHeaderAlts(data, name); ok {
			return alts, true
		}
		return nil, false
	}

	name := strings.TrimPrefix(tok, "@")
	if strings.HasPrefix(name, "@") { // @@obj: global objects only
		name = strings.TrimPrefix(name, "@")
		if name == "" {
			return nil, false
		}
		if alts, ok := e.scanGlobalObjectRef(name); ok {
			return alts, true
		}
		return nil, false
	}
	if name == "" {
		return nil, false
	}

	if r != nil {
		if o := findParsedObject(r.Objects, name); o != nil {
			return objectAltNames(o), true
		}
	}
	if alts, ok := e.scanGlobalObjectRef(name); ok {
		return alts, true
	}
	roomNames := e.getAllRoomNames()
	sort.Strings(roomNames)
	for _, rn := range roomNames {
		if r != nil && sameRoomRef(roomName, rn) {
			continue
		}
		data, ok := e.getRoom("#" + rn)
		if !ok {
			continue
		}
		if alts, ok := scanObjectHeaderAlts(data, name); ok {
			return alts, true
		}
	}
	return nil, false
}

func sameRoomRef(a, b string) bool {
	return strings.EqualFold(strings.TrimPrefix(a, "#"), strings.TrimPrefix(b, "#"))
}

func (e *Engine) findRoomName(name string) string {
	for _, rn := range e.getAllRoomNames() {
		if strings.EqualFold(rn, name) {
			return rn
		}
	}
	return ""
}

func (e *Engine) scanGlobalObjectRef(name string) ([][]string, bool) {
	gameDir := e.getGameFolderPath()
	files := []string{filepath.Join(gameDir, "objects.if")}
	if entries, err := e.ReadGameDir(filepath.Join(gameDir, "objects")); err == nil {
		var names []string
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && strings.HasSuffix(entry.Name(), ".if") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			files = append(files, filepath.Join(gameDir, "objects", n))
		}
	}
	for _, path := range files {
		data, err := e.ReadGameFile(path)
		if err != nil {
			continue
		}
		content := string(data)
		if alts, ok := scanObjectHeaderAlts(content, name); ok {
			return alts, true
		}
		// Mirrors the IR loader's filename fallback: a global object file with
		// no @ header defines an object named after the file.
		if !contentHasObjectHeader(content) && strings.EqualFold(strings.TrimSuffix(filepath.Base(path), ".if"), name) {
			return [][]string{{strings.ToLower(name)}}, true
		}
	}
	return nil, false
}

func contentHasObjectHeader(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if _, isRaw := rawLineContent(line); isRaw {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}
		if strings.HasPrefix(trimmed, "@") {
			return true
		}
	}
	return false
}

func findParsedObject(objs []object, name string) *object {
	for i := range objs {
		if objectMatchesRef(objs[i], name) {
			return &objs[i]
		}
	}
	return nil
}

func objectAltNames(o *object) [][]string {
	if o == nil {
		return nil
	}
	var out [][]string
	add := func(words []string) {
		if len(words) == 0 {
			return
		}
		clean := make([]string, len(words))
		for i, w := range words {
			clean[i] = strings.ToLower(w)
		}
		out = append(out, clean)
	}
	if len(o.Alts) > 0 {
		for _, alt := range o.Alts {
			add(alt.Names)
		}
	} else {
		add(o.Names)
	}
	if len(out) == 0 && o.Name != "" {
		out = append(out, []string{strings.ToLower(o.Name)})
	}
	return out
}

// scanObjectHeaderAlts finds the stacked @ header group for name in a file and
// returns the mandatory name words of every header. Comments and blank lines
// between headers do not split the group.
func scanObjectHeaderAlts(content, name string) ([][]string, bool) {
	lines := strings.Split(content, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if _, isRaw := rawLineContent(line); isRaw {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "'") {
			continue
		}
		tokens := splitQuotedString(line)
		if len(tokens) == 0 || !strings.HasPrefix(tokens[0].Value, "@") {
			continue
		}
		indent := leadingWhitespaceCount(line)
		var headers [][]string
		var primaries []string
		j := i
		for j < len(lines) {
			l := lines[j]
			if _, isRaw := rawLineContent(l); isRaw {
				break
			}
			t := strings.TrimSpace(l)
			if t == "" || strings.HasPrefix(t, "'") {
				j++
				continue
			}
			if leadingWhitespaceCount(l) != indent {
				break
			}
			toks := splitQuotedString(l)
			if len(toks) == 0 || !strings.HasPrefix(toks[0].Value, "@") {
				break
			}
			names, primary := parseObjectHeaderNameTokens(toks)
			if len(names) > 0 {
				headers = append(headers, names)
				primaries = append(primaries, primary)
			}
			j++
		}
		if len(headers) > 0 && headerGroupMatches(headers, primaries, name) {
			return headers, true
		}
		if j > i {
			i = j - 1
		}
	}
	return nil, false
}

// parseObjectHeaderNameTokens mirrors the object-header rules: words after the
// @ marker, stopping at '<', split at the first comma into mandatory and
// optional names, with underscores treated as word separators.
func parseObjectHeaderNameTokens(tokens []Token) ([]string, string) {
	var raw []string
	if tokens[0].Value == "@" || tokens[0].Value == "@*" {
		for _, tok := range tokens[1:] {
			raw = append(raw, tok.Value)
		}
	} else if strings.HasPrefix(tokens[0].Value, "@*") {
		raw = append(raw, strings.TrimPrefix(tokens[0].Value, "@*"))
		for _, tok := range tokens[1:] {
			raw = append(raw, tok.Value)
		}
	} else {
		raw = append(raw, strings.TrimPrefix(tokens[0].Value, "@"))
		for _, tok := range tokens[1:] {
			raw = append(raw, tok.Value)
		}
	}
	for i, tok := range raw {
		if tok == "<" {
			raw = raw[:i]
			break
		}
	}
	if len(raw) == 0 {
		return nil, ""
	}
	primary := strings.TrimSuffix(raw[0], ",")
	full := strings.Join(raw, " ")
	mandatory := full
	if idx := strings.Index(full, ","); idx >= 0 {
		mandatory = full[:idx]
	}
	parse := func(s string) []string {
		if s == "" {
			return nil
		}
		fields := strings.Fields(strings.ReplaceAll(s, "_", " "))
		for i := range fields {
			fields[i] = strings.ToLower(fields[i])
		}
		return fields
	}
	return parse(mandatory), strings.ToLower(primary)
}

func headerGroupMatches(headers [][]string, primaries []string, name string) bool {
	name = strings.ToLower(name)
	for i, names := range headers {
		if i < len(primaries) && strings.EqualFold(primaries[i], name) {
			return true
		}
		if len(names) == 1 && strings.EqualFold(names[0], name) {
			return true
		}
		if len(names) > 1 && strings.EqualFold(strings.Join(names, "_"), name) {
			return true
		}
	}
	return false
}
