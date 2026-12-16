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
	inputDir := flags.String("input", "data", "Input directory to encrypt")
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

		// Skip hidden files/directories (starting with .)
		if strings.HasPrefix(filepath.Base(path), ".") {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}

		// Make sure the path is relative to the source
		relPath, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}

		// Normalize paths to forward slashes for ZIP
		header.Name = filepath.ToSlash(relPath)

		fmt.Printf("Zipping: %s\n", header.Name)

		if info.IsDir() {
			header.Name += "/"
		} else {
			header.Method = zip.Deflate
		}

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
			_, err = io.Copy(w, f)
			return err
		}

		return nil
	})
}
