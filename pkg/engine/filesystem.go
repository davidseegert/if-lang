package engine

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
)

// DataFS is the interface strictly for reading game data.
type DataFS interface {
	fs.FS
	// We can add Stat or Glob if strictly needed, but fs.FS is the baseline
}

// EmbeddedData holds the encrypted blob.
// It will be populated via //go:embed in fs_embedded.go if the 'embedded' tag is set.
// Otherwise it remains nil.
var EmbeddedData []byte

// NewDataFS returns the appropriate filesystem for game data.
func NewDataFS(gameDir string) (DataFS, error) {
	if len(EmbeddedData) > 0 {
		return NewEncryptedFS(EmbeddedData)
	}
	// Default to OS filesystem
	// checking if directory exists
	if _, err := os.Stat(gameDir); os.IsNotExist(err) {
		// If data dir missing and not embedded, that's an issue, but we let the engine handle it
	}
	return os.DirFS(gameDir), nil
}

// EncryptedFS implements fs.FS backed by an encrypted zip blob.
type EncryptedFS struct {
	zipReader *zip.Reader
}

func NewEncryptedFS(data []byte) (*EncryptedFS, error) {
	// 1. Decrypt
	key := sha256.Sum256([]byte(GlobalSalt))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("failed to create aes cipher block: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create gcm: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return nil, fmt.Errorf("encrypted data too short")
	}

	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt game data: %w", err)
	}

	// 2. Create Zip Reader
	// zip.NewReader requires ReaderAt and size.
	// bytes.Reader implements ReaderAt.
	reader := bytes.NewReader(plaintext)
	zipReader, err := zip.NewReader(reader, int64(len(plaintext)))
	if err != nil {
		return nil, fmt.Errorf("failed to initialize zip reader: %w", err)
	}

	return &EncryptedFS{zipReader: zipReader}, nil
}

func (e *EncryptedFS) Open(name string) (fs.File, error) {
	return e.zipReader.Open(name)
}
