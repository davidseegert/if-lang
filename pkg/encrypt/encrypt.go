package encrypt

import (
	"archive/zip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"seegert.org/interactive-fiction/pkg/engine"
)

func Run(args []string) {
	flags := flag.NewFlagSet("encrypt", flag.ExitOnError)
	output := flags.String("output", "assets.blob", "Output file for encrypted blob")
	inputDir := flags.String("input", "data", "Input game data directory (only engine-readable story files are packaged)")
	flags.Parse(args)

	// 1. Create a temp file to hold the ZIP data
	tempZip, err := os.CreateTemp("", "game-data-*.zip")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating temp file: %v\n", err)
		os.Exit(1)
	}
	defer os.Remove(tempZip.Name())
	defer tempZip.Close()

	if err := zipDirectory(*inputDir, tempZip); err != nil {
		fmt.Fprintf(os.Stderr, "Error zipping directory: %v\n", err)
		os.Exit(1)
	}

	// Rewind tempZip to read it back
	if _, err := tempZip.Seek(0, 0); err != nil {
		fmt.Fprintf(os.Stderr, "Error seeking temp file: %v\n", err)
		os.Exit(1)
	}

	// 2. Encrypt
	key := sha256.Sum256([]byte(engine.GlobalSalt)) // Derive 32-byte key
	block, err := aes.NewCipher(key[:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating cipher: %v\n", err)
		os.Exit(1)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating GCM: %v\n", err)
		os.Exit(1)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		fmt.Fprintf(os.Stderr, "Error generating nonce: %v\n", err)
		os.Exit(1)
	}

	// Read all zip data
	plaintext, err := io.ReadAll(tempZip)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading zip data: %v\n", err)
		os.Exit(1)
	}

	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil) // nonce is prepended

	// 3. Write to output
	if err := os.WriteFile(*output, ciphertext, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Error writing output file: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Successfully created encrypted blob: %s\n", *output)
}

// Story payload whitelist. Only files the engine can read from GameFS belong
// in the encrypted archive. Host-facing assets (data/server), save state,
// test fixtures, build outputs, and editor/OS metadata are intentionally
// excluded.
var storyRootFiles = map[string]bool{
	"config.if":    true,
	"variables.if": true,
	"aliases.if":   true,
	"ignore.if":    true,
	"commands.if":  true,
	"words.if":     true,
	"objects.if":   true,
}

var storyRootDirs = map[string]bool{
	"rooms":    true,
	"objects":  true,
	"commands": true,
	"words":    true,
	"aliases":  true,
	"ignore":   true,
	"config":   true,
	"ai":       true,
}

// IsStoryPath reports whether rel (relative to the game data directory)
// is an engine-readable story file that should be packaged.
func IsStoryPath(rel string) bool {
	clean, ok := cleanStoryRel(rel)
	if !ok {
		return false
	}
	parts := strings.Split(clean, "/")
	if len(parts) == 1 {
		return storyRootFiles[parts[0]]
	}

	switch parts[0] {
	case "rooms":
		// Room files are discovered recursively.
		return len(parts) >= 2 && strings.HasSuffix(parts[len(parts)-1], ".if")
	case "objects", "commands", "words", "aliases", "ignore", "config":
		// These folders are read non-recursively.
		return len(parts) == 2 && strings.HasSuffix(parts[1], ".if")
	case "ai":
		return clean == "ai/prompt.if"
	default:
		return false
	}
}

func isStoryDir(rel string) bool {
	clean, ok := cleanStoryRel(rel)
	if !ok {
		return false
	}
	parts := strings.Split(clean, "/")
	if len(parts) == 1 {
		return storyRootDirs[parts[0]]
	}
	return parts[0] == "rooms"
}

func cleanStoryRel(rel string) (string, bool) {
	if rel == "" {
		return "", false
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", false
	}
	for _, part := range strings.Split(clean, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return "", false
		}
	}
	return clean, true
}

func zipDirectory(source string, writer io.Writer) error {
	zipWriter := zip.NewWriter(writer)
	defer zipWriter.Close()

	return filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip the root dir itself
		if path == source {
			return nil
		}

		relPath, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(relPath)

		if info.IsDir() {
			if !isStoryDir(relSlash) {
				return filepath.SkipDir
			}
		} else {
			if !info.Mode().IsRegular() || !IsStoryPath(relSlash) {
				return nil
			}
		}

		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = relSlash
		if info.IsDir() {
			header.Name += "/"
		} else {
			header.Method = zip.Deflate
		}

		fmt.Printf("Zipping: %s\n", header.Name)

		w, err := zipWriter.CreateHeader(header)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			if _, err := io.Copy(w, f); err != nil {
				return err
			}
		}
		return nil
	})
}
