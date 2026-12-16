package scaffold

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed all:template
var templateFS embed.FS

// Run creates a new game directory with default files.
// If name is empty, it defaults to "data".
// If the target directory already exists, it aborts with an error.
func Run(name string) error {
	targetDir := name
	if targetDir == "" {
		targetDir = "data"
	}

	if _, err := os.Stat(targetDir); err == nil {
		return fmt.Errorf("directory '%s' already exists", targetDir)
	}

	err := fs.WalkDir(templateFS, "template", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if strings.HasPrefix(filepath.Base(path), "._") {
			return nil
		}

		relPath, err := filepath.Rel("template", path)
		if err != nil {
			return err
		}

		destPath := filepath.Join(targetDir, relPath)
		if d.IsDir() {
			return os.MkdirAll(destPath, 0755)
		}

		content, err := templateFS.ReadFile(path)
		if err != nil {
			return err
		}

		return os.WriteFile(destPath, content, 0644)
	})

	if err != nil {
		return fmt.Errorf("failed to scaffold project in '%s': %w", targetDir, err)
	}

	fmt.Printf("Project scaffolded successfully in '%s'\n", targetDir)
	return nil
}
