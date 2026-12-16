package engine

import (
	"path/filepath"
	"strings"
)

/*
FindDefinition attempts to find a definition for a given name in a specific category.
The lookup order is:
1. <category>.if (e.g., data/category.if)
2. <category>/<name>.if (e.g., data/category/name.if)
3. All files in <category>/ directory

The processor function is called for each candidate file content.
If the processor returns true, the search stops and FindDefinition returns true (found).
If the search completes without the processor returning true, FindDefinition returns false.
*/
func (e *Engine) FindDefinition(category string, name string, processor func(content string, path string) bool) bool {
	gameDir := e.getGameFolderPath()

	// 1. Check data/<category>.if
	// Example: data/objects.if
	rootFile := filepath.Join(gameDir, category+".if")
	if e.processFile(rootFile, processor) {
		return true
	}

	// 2. Check data/<category>/<name>.if
	// Example: data/objects/key.if
	// We need to sanitize name to ensure it is safe for file system?
	// Assuming name is a simple identifier.
	cleanName := strings.ReplaceAll(name, " ", "_")
	if name != "" {
		// Clean name just in case (e.g. remove @ if passed, though usually caller should clean)
		// Users said: "aliases/phone.if".
		// Also handle spaces -> underscores (e.g. "pick up" -> "pick_up.if")
		specificFile := filepath.Join(gameDir, category, cleanName+".if")
		if e.processFile(specificFile, processor) {
			return true
		}
	}

	// 3. Loop through all files in data/<category>/
	// Example: data/objects/*.if
	categoryDir := filepath.Join(gameDir, category)

	// Check if directory exists
	// StatGameFile/Dir check? READGameDir handles existence check implicitly (returns error)
	entries, err := e.ReadGameDir(categoryDir)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".if") {
			// Skip only the exact filename already checked in Step 2; on case-sensitive
			// filesystems Step 2 may have missed a differently-cased file like CaseObject.if.
			if name != "" && entry.Name() == cleanName+".if" {
				continue // Already checked in Step 2
			}

			fullPath := filepath.Join(categoryDir, entry.Name())
			if e.processFile(fullPath, processor) {
				return true
			}
		}
	}

	return false
}

// processFile reads the file and calls the processor.
// Returns true if processor returns true (success).
func (e *Engine) processFile(path string, processor func(content string, path string) bool) bool {
	data, err := e.ReadGameFile(path)
	if err != nil {
		return false
	}
	// Normalize line endings? commands.go did it.
	// Let's pass raw content, but maybe normalize in processor if needed?
	// commands.go: strings.ReplaceAll(string(data), "\r\n", "\n")
	// Let's do it here for consistency.
	content := strings.ReplaceAll(string(data), "\r\n", "\n")

	return processor(content, path)
}
