package encrypt

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestIsStoryPath(t *testing.T) {
	allowed := []string{
		"config.if",
		"variables.if",
		"aliases.if",
		"ignore.if",
		"commands.if",
		"words.if",
		"objects.if",
		"rooms/_main.if",
		"rooms/nested/deep/room.if",
		"objects/template.if",
		"commands/look.if",
		"words/custom.if",
		"aliases/directions.if",
		"ignore/filler.if",
		"config/messages.if",
		"ai/prompt.if",
	}
	for _, path := range allowed {
		if !IsStoryPath(path) {
			t.Errorf("IsStoryPath(%q) = false, want true", path)
		}
	}

	rejected := []string{
		"",
		".",
		"../config.if",
		"/config.if",
		"README.md",
		"server/index.html",
		"server/images/bg.png",
		"images/bg.png",
		"layouts/old.if",
		"save/_current.if",
		"users/player.if",
		"log/session.log",
		"test/story.iftest",
		"dist/game.js",
		"wasm-dist/if-wasm.wasm",
		".DS_Store",
		"._rooms",
		"rooms/._main.if",
		"rooms/.hidden/room.if",
		"rooms/notes.txt",
		"rooms/nested/notes.txt",
		"objects/nested/template.if",
		"objects/template.txt",
		"commands/nested/look.if",
		"words/custom.txt",
		"config/nested/messages.if",
		"ai/other.if",
		"ai/nested/prompt.if",
		"custom.if",
	}
	for _, path := range rejected {
		if IsStoryPath(path) {
			t.Errorf("IsStoryPath(%q) = true, want false", path)
		}
	}
}

func TestZipDirectoryPackagesOnlyStoryWhitelist(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		// Included story files.
		"config.if":                 "$ _language \"EN\"\n",
		"variables.if":              "$ gold 0\n",
		"aliases.if":                "look\nl\n",
		"ignore.if":                 "the\n",
		"commands.if":               "! look\n    : look\n",
		"words.if":                  "^ wave\n",
		"objects.if":                "@ root object\n",
		"rooms/_main.if":            "# _main\nStart.\n",
		"rooms/nested/deep/room.if": "# deep\nDeep.\n",
		"objects/template.if":       "@ template\n",
		"commands/look.if":          "! examine\n",
		"words/custom.if":           "^ custom\n",
		"aliases/directions.if":     "north\nn\n",
		"ignore/filler.if":          "a\n",
		"config/messages.if":        "$ _prompt \"> \"\n",
		"ai/prompt.if":              "Keep hints short.\n",

		// Excluded non-story files and directories.
		"server/index.html":              "<html></html>",
		"server/images/bg.png":           "fake-png",
		"server/game.js":                 "frontend",
		"images/scene.png":               "fake-image",
		"layouts/old.if":                 "legacy",
		"save/_current.if":               "save-state",
		"users/player.if":                "user",
		"log/session.log":                "log",
		"test/story.iftest":              "TEST x",
		"dist/game.js":                   "generated",
		"wasm-dist/if-wasm.wasm":         "wasm",
		".DS_Store":                      "metadata",
		"._rooms":                        "appledouble",
		"README.md":                      "readme",
		"rooms/notes.txt":                "not a room",
		"rooms/nested/deep/notes.txt":    "not a room",
		"rooms/.hidden/room.if":          "# hidden\n",
		"objects/nested/template.if":     "@ nested\n",
		"commands/nested/extra.if":       "! extra\n",
		"words/custom.txt":               "not a word",
		"ai/notes.if":                    "not prompt",
		"config/.hidden/messages.if":     "$ _x 1\n",
		"server/.hidden/frontend-secret": "secret",
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	if err := zipDirectory(root, &buf); err != nil {
		t.Fatalf("zipDirectory: %v", err)
	}

	reader, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}

	var gotFiles []string
	var gotDirs []string
	for _, f := range reader.File {
		if strings.HasSuffix(f.Name, "/") {
			gotDirs = append(gotDirs, strings.TrimSuffix(f.Name, "/"))
			continue
		}
		gotFiles = append(gotFiles, f.Name)

		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		if string(body) != files[f.Name] {
			t.Errorf("zip entry %s content = %q, want %q", f.Name, body, files[f.Name])
		}
	}

	sort.Strings(gotFiles)
	wantFiles := []string{
		"ai/prompt.if",
		"aliases.if",
		"aliases/directions.if",
		"commands.if",
		"commands/look.if",
		"config.if",
		"config/messages.if",
		"ignore.if",
		"ignore/filler.if",
		"objects.if",
		"objects/template.if",
		"rooms/_main.if",
		"rooms/nested/deep/room.if",
		"variables.if",
		"words.if",
		"words/custom.if",
	}
	if strings.Join(gotFiles, "\n") != strings.Join(wantFiles, "\n") {
		t.Errorf("zip files:\n got: %v\nwant: %v", gotFiles, wantFiles)
	}

	sort.Strings(gotDirs)
	wantDirs := []string{
		"ai",
		"aliases",
		"commands",
		"config",
		"ignore",
		"objects",
		"rooms",
		"rooms/nested",
		"rooms/nested/deep",
		"words",
	}
	if strings.Join(gotDirs, "\n") != strings.Join(wantDirs, "\n") {
		t.Errorf("zip dirs:\n got: %v\nwant: %v", gotDirs, wantDirs)
	}
}
