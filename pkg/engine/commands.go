package engine

import (
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

type phraseAlias struct {
	Pattern   []string
	Canonical []string
}

type splitAlias struct {
	First     string
	Last      string
	Canonical []string
}

func (e *Engine) loadAliases() {
	e.mu.Lock()
	if e.aliasesCache != nil {
		e.mu.Unlock()
		return
	}
	aliases := make(map[string]string)
	var phrases []phraseAlias
	var splits []splitAlias
	e.mu.Unlock()

	gameDir := e.getGameFolderPath()

	// Helper processor to insert aliases into cache
	processContent := func(content string) {
		content = strings.ReplaceAll(content, "\r\n", "\n")
		groups := strings.Split(content, "\n\n")
		for _, group := range groups {
			var lines [][]string
			for _, line := range strings.Split(group, "\n") {
				trimmedLine := strings.ToLower(strings.TrimSpace(line))
				if trimmedLine != "" && !strings.HasPrefix(trimmedLine, "'") {
					fields := strings.Fields(trimmedLine)
					if len(fields) > 0 {
						lines = append(lines, fields)
					}
				}
			}

			if len(lines) == 0 {
				continue
			}

			canonicalFields := lines[0]
			var singleList []string
			if len(canonicalFields) == 1 {
				singleList = append(singleList, canonicalFields[0])
			}

			for _, fields := range lines[1:] {
				if len(fields) == 3 && fields[1] == "..." {
					splits = append(splits, splitAlias{
						First:     fields[0],
						Last:      fields[2],
						Canonical: append([]string(nil), canonicalFields...),
					})
					continue
				}
				hasEllipsis := false
				for _, f := range fields {
					if f == "..." {
						hasEllipsis = true
						break
					}
				}
				if (len(fields) >= 2 && !hasEllipsis) || (len(canonicalFields) >= 2 && !hasEllipsis) {
					phrases = append(phrases, phraseAlias{
						Pattern:   append([]string(nil), fields...),
						Canonical: append([]string(nil), canonicalFields...),
					})
					continue
				}
				if len(fields) == 1 && len(canonicalFields) == 1 {
					singleList = append(singleList, fields[0])
				}
			}

			if len(singleList) > 0 {
				canonical := singleList[0]
				for _, alias := range singleList {
					aliases[alias] = canonical
				}
			}
		}
	}

	// 1. Process data/aliases.if
	rootFile := filepath.Join(gameDir, "aliases.if")
	if data, err := e.ReadGameFile(rootFile); err == nil {
		processContent(string(data))
	}

	// 2. Process all files in data/aliases/
	aliasesDir := filepath.Join(gameDir, "aliases")
	if entries, err := e.ReadGameDir(aliasesDir); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && strings.HasSuffix(entry.Name(), ".if") {
				fullPath := filepath.Join(aliasesDir, entry.Name())
				if data, err := e.ReadGameFile(fullPath); err == nil {
					processContent(string(data))
				}
			}
		}
	}

	sort.SliceStable(phrases, func(i, j int) bool {
		return len(phrases[i].Pattern) > len(phrases[j].Pattern)
	})

	e.mu.Lock()
	e.aliasesCache = aliases
	e.phraseAliasesCache = phrases
	e.splitAliasesCache = splits
	e.mu.Unlock()
}

func (e *Engine) loadIgnoreWords() {
	e.mu.RLock()
	if e.ignoreLoaded {
		e.mu.RUnlock()
		return
	}
	e.mu.RUnlock()

	gameDir := e.getGameFolderPath()
	ignoreSet := make(map[string]bool)
	hasIgnore := false

	processContent := func(content string) {
		hasIgnore = true
		content = strings.ReplaceAll(content, "\r\n", "\n")
		for _, line := range strings.Split(content, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "'") {
				continue
			}
			for _, w := range strings.Fields(strings.ToLower(trimmed)) {
				ignoreSet[w] = true
			}
		}
	}

	rootFile := filepath.Join(gameDir, "ignore.if")
	if data, err := e.ReadGameFile(rootFile); err == nil {
		processContent(string(data))
	}

	ignoreDir := filepath.Join(gameDir, "ignore")
	if entries, err := e.ReadGameDir(ignoreDir); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && strings.HasSuffix(entry.Name(), ".if") {
				fullPath := filepath.Join(ignoreDir, entry.Name())
				if data, err := e.ReadGameFile(fullPath); err == nil {
					processContent(string(data))
				}
			}
		}
	}

	e.mu.Lock()
	e.ignoreCache = ignoreSet
	e.hasIgnore = hasIgnore
	e.ignoreLoaded = true
	e.mu.Unlock()
}

func (e *Engine) hasIgnoreFile() bool {
	e.loadIgnoreWords()
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.hasIgnore
}

func (e *Engine) isIgnoredWord(word string) bool {
	if word == "" {
		return false
	}
	e.loadIgnoreWords()
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.ignoreCache[strings.ToLower(word)]
}

func isQuotedInputToken(tok string) bool {
	return len(tok) >= 2 && tok[0] == '"' && tok[len(tok)-1] == '"'
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// tokenizePlayerInput splits player input into lowercased tokens, preserving
// "..." quoted strings intact, keeping apostrophes inside words, and treating
// punctuation (, ! ? ; : and non-decimal .) outside quotes as separators.
func tokenizePlayerInput(input string) []Token {
	var tokens []Token
	n := len(input)
	i := 0

	isSepAt := func(idx int) bool {
		b := input[idx]
		if b == '.' {
			prevDigit := idx > 0 && isASCIIDigit(input[idx-1])
			nextDigit := idx+1 < n && isASCIIDigit(input[idx+1])
			return !(prevDigit && nextDigit)
		}
		if b == ',' || b == '!' || b == '?' || b == ';' || b == ':' {
			return true
		}
		return false
	}

	for i < n {
		// Skip whitespace and separator punctuation
		for i < n {
			if isSepAt(i) {
				i++
				continue
			}
			r := rune(input[i])
			if r < 128 {
				if unicode.IsSpace(r) {
					i++
					continue
				}
				break
			}
			// Check multi-byte UTF-8 whitespace
			var width int
			for width = 1; i+width < n && (input[i+width]&0xC0) == 0x80; width++ {
			}
			r = []rune(input[i : i+width])[0]
			if unicode.IsSpace(r) {
				i += width
				continue
			}
			break
		}
		if i >= n {
			break
		}

		start := i
		if input[i] == '"' {
			i++
			for i < n && input[i] != '"' {
				if input[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				i++
			}
			if i < n && input[i] == '"' {
				i++
			}
		} else {
			for i < n {
				if isSepAt(i) {
					break
				}
				if input[i] < 128 {
					if unicode.IsSpace(rune(input[i])) {
						break
					}
					i++
				} else {
					var width int
					for width = 1; i+width < n && (input[i+width]&0xC0) == 0x80; width++ {
					}
					r := []rune(input[i : i+width])[0]
					if unicode.IsSpace(r) {
						break
					}
					i += width
				}
			}
		}
		val := strings.ToLower(input[start:i])
		if val != "" {
			tokens = append(tokens, NewToken(val, start+1, i+1))
		}
	}
	return tokens
}

func (e *Engine) applyPhraseAliases(words []string) []string {
	if len(words) == 0 {
		return words
	}
	e.loadAliases()
	e.mu.RLock()
	phrases := e.phraseAliasesCache
	splits := e.splitAliasesCache
	e.mu.RUnlock()

	if len(phrases) == 0 && len(splits) == 0 {
		return words
	}

	cur := append([]string(nil), words...)

	// Pass 1: contiguous phrase aliases (sorted longest-first)
	if len(phrases) > 0 {
		out := make([]string, 0, len(cur))
		for i := 0; i < len(cur); {
			if isQuotedInputToken(cur[i]) {
				out = append(out, cur[i])
				i++
				continue
			}
			matched := false
			for _, pa := range phrases {
				plen := len(pa.Pattern)
				if i+plen > len(cur) {
					continue
				}
				ok := true
				for k := 0; k < plen; k++ {
					if isQuotedInputToken(cur[i+k]) || cur[i+k] != pa.Pattern[k] {
						ok = false
						break
					}
				}
				if ok {
					out = append(out, pa.Canonical...)
					i += plen
					matched = true
					break
				}
			}
			if !matched {
				out = append(out, cur[i])
				i++
			}
		}
		cur = out
	}

	// Pass 2: split / separable verb aliases ("first ... last")
	for _, sa := range splits {
		for i := 0; i+1 < len(cur); {
			if isQuotedInputToken(cur[i]) || cur[i] != sa.First {
				i++
				continue
			}
			matchJ := -1
			for j := len(cur) - 1; j > i; j-- {
				if !isQuotedInputToken(cur[j]) && cur[j] == sa.Last {
					matchJ = j
					break
				}
			}
			if matchJ == -1 {
				i++
				continue
			}
			next := make([]string, 0, len(cur)-2+len(sa.Canonical))
			next = append(next, cur[:i]...)
			next = append(next, sa.Canonical...)
			next = append(next, cur[i+1:matchJ]...)
			next = append(next, cur[matchJ+1:]...)
			cur = next
			i += len(sa.Canonical)
		}
	}

	return cur
}

func (e *Engine) getAlias(input string) string {
	input = strings.ToLower(strings.TrimSpace(input))

	e.loadAliases()

	e.mu.RLock()
	defer e.mu.RUnlock()
	if canonical, ok := e.aliasesCache[input]; ok {
		return canonical
	}
	return input
}

func (e *Engine) runCommand(input string, object string, words []string) bool {
	canonicalInput := e.getAlias(input)

	if e.MudMode {
		// MUD Placeholders for save/load/reset
		if canonicalInput == "save" || canonicalInput == "load" || canonicalInput == "reset" {
			e.executeCallback("_before_known_command")
			disabledMsg, ok := e.GetConfigOk("_message_mud_disabled")
			if ok && strings.TrimSpace(disabledMsg) != "" {
				if strings.Contains(disabledMsg, "%s") {
					e.printfOut(disabledMsg+"\n", canonicalInput)
				} else {
					e.TempVariables["_command"] = canonicalInput
					e.runConfigMessage("_message_mud_disabled")
				}
			}
			e.executeCallback("_after_known_command")
			return true
		}
	}

	if canonicalInput == e.getAlias("room") {
		e.executeCallback("_before_known_command")
		e.runConfigMessage("_message_current_room")
		e.executeCallback("_after_known_command")
		return true
	}

	return false
}
