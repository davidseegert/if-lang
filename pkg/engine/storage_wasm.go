//go:build js && wasm

package engine

import (
	"fmt"
	"strings"
	"syscall/js"
)

// WasmStorage implements Storage using browser localStorage.
// File paths are mapped to localStorage keys under the game's id namespace:
//
//	if:<id>:<path>
//
// This keeps multiple games hosted on the same origin isolated.
const wasmStorageBasePrefix = "if:"

type WasmStorage struct {
	namespace string
}

func NewWasmStorage(namespace ...string) *WasmStorage {
	s := &WasmStorage{}
	if len(namespace) > 0 {
		s.SetNamespace(namespace[0])
	}
	return s
}

// SetNamespace scopes all keys to the game's $ _id. It also exposes the id to
// the JS player page and clears only this id's sessionStorage keys.
func (s *WasmStorage) SetNamespace(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	s.namespace = id
	js.Global().Set("IF_GAME_ID", id)
	shell := js.Global().Get("IFShell")
	if shell.Type() == js.TypeObject {
		fn := shell.Get("clearSessionStorage")
		if fn.Type() == js.TypeFunction {
			fn.Invoke(id)
		}
	}
}

func (s *WasmStorage) toKey(path string) string {
	if s.namespace == "" {
		return wasmStorageBasePrefix + path
	}
	return wasmStorageBasePrefix + s.namespace + ":" + path
}

func (s *WasmStorage) Read(path string) ([]byte, error) {
	key := s.toKey(path)
	result := js.Global().Get("localStorage").Call("getItem", key)
	if result.IsNull() || result.IsUndefined() {
		return nil, fmt.Errorf("file not found: %s", path)
	}
	return []byte(result.String()), nil
}

func (s *WasmStorage) Write(path string, data []byte) error {
	key := s.toKey(path)
	js.Global().Get("localStorage").Call("setItem", key, string(data))
	return nil
}

func (s *WasmStorage) Delete(path string) error {
	key := s.toKey(path)
	js.Global().Get("localStorage").Call("removeItem", key)
	return nil
}

func (s *WasmStorage) Exists(path string) bool {
	key := s.toKey(path)
	result := js.Global().Get("localStorage").Call("getItem", key)
	return !result.IsNull() && !result.IsUndefined()
}

func (s *WasmStorage) Rename(oldPath, newPath string) error {
	data, err := s.Read(oldPath)
	if err != nil {
		return err
	}
	if err := s.Write(newPath, data); err != nil {
		return err
	}
	return s.Delete(oldPath)
}

// ListByPrefix returns all keys matching a given path prefix.
// This is useful for listing save games in localStorage.
func (s *WasmStorage) ListByPrefix(prefix string) []string {
	fullPrefix := s.toKey(prefix)
	storage := js.Global().Get("localStorage")
	length := storage.Get("length").Int()

	var matches []string
	keyPrefix := s.toKey("")
	for i := 0; i < length; i++ {
		key := storage.Call("key", i).String()
		if strings.HasPrefix(key, fullPrefix) {
			// Strip the storage prefix to return the original path
			matches = append(matches, strings.TrimPrefix(key, keyPrefix))
		}
	}
	return matches
}
