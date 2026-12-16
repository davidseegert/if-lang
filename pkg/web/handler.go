package web

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
)

// NewFileServer creates a file server that serves files from <gameDir>/server
// and falls back to the embedded static files.
func NewFileServer(gameDir string) http.Handler {
	// Custom FileSystem to support server folder override
	serverDir := filepath.Join(gameDir, "server")

	// Create the primary FS (User provided server folder)
	primaryFS := http.Dir(serverDir)

	// Create the secondary FS (Embedded Static)
	// fs.Sub routes "static" folder from embed to root
	staticProps, _ := fs.Sub(StaticFiles, "static")
	secondaryFS := http.FS(staticProps)

	// Combine them
	combinedFS := CombinedFS{
		Primary:   primaryFS,
		Secondary: secondaryFS,
	}

	return http.FileServer(combinedFS)
}

// CombinedFS implements http.FileSystem and tries Primary first, then Secondary
type CombinedFS struct {
	Primary   http.FileSystem
	Secondary http.FileSystem
}

func (cfs CombinedFS) Open(name string) (http.File, error) {
	f, err := cfs.Primary.Open(name)
	if err == nil {
		return f, nil
	}
	// If the file doesn't exist in Primary, try Secondary
	// Note: http.Dir.Open returns an error satisfying os.IsNotExist if file not found
	if os.IsNotExist(err) {
		return cfs.Secondary.Open(name)
	}
	return nil, err
}
