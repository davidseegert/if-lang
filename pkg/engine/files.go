package engine

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

func (e *Engine) readKeyValueFile(filePath string) (map[string]string, error) {
	if filePath == "MEMORY" {
		e.mu.RLock()
		defer e.mu.RUnlock()
		dataCopy := make(map[string]string, len(e.TempState))
		for k, v := range e.TempState {
			dataCopy[k] = v
		}
		return dataCopy, nil
	}

	currentPath := e.getCurrentFilePath()
	if filePath == currentPath {
		if err := e.loadStateCache(); err == nil {
			e.mu.RLock()
			defer e.mu.RUnlock()
			dataCopy := make(map[string]string, len(e.stateCache))
			for k, v := range e.stateCache {
				dataCopy[k] = v
			}
			return dataCopy, nil
		}
	}

	data := make(map[string]string)

	var content []byte
	var err error

	if rel, ok := e.isGamePath(filePath); ok {
		// Read-only game data via GameFS
		var file io.ReadCloser
		file, err = e.GameFS.Open(rel)
		if err != nil {
			return nil, fmt.Errorf("error opening file: %w", err)
		}
		defer file.Close()
		content, err = io.ReadAll(file)
		if err != nil {
			return nil, fmt.Errorf("error reading file: %w", err)
		}
	} else {
		// Mutable state data via Storage
		content, err = e.Storage.Read(filePath)
		if err != nil {
			return nil, fmt.Errorf("error opening file: %w", err)
		}
	}

	scanner := bufio.NewScanner(strings.NewReader(string(content)))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, commentCharacter) { // Skip empty lines and comments
			continue
		}

		parts := strings.SplitN(line, splitCharacter, 2) // Split into at most 2 parts
		if len(parts) != 2 {
			// we ignore the line
			continue
		}

		key := strings.TrimSpace(parts[0])   // Trim whitespace from key
		value := strings.TrimSpace(parts[1]) // Trim whitespace from value
		// DO NOT strip quotes - we need to preserve them to distinguish true from "true"
		data[key] = value
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error scanning file: %w", err)
	}

	return data, nil
}

func (e *Engine) readKeyValue(filePath string, key string) (string, bool) {
	if filePath == "MEMORY" {
		val, ok := e.TempState[key]
		return val, ok
	}

	currentPath := e.getCurrentFilePath()
	if filePath == currentPath {
		if err := e.loadStateCache(); err == nil {
			e.mu.RLock()
			defer e.mu.RUnlock()
			val, ok := e.stateCache[key]
			return val, ok
		}
	}

	if username, ok := e.usernameFromSavePath(filePath); ok {
		if e.Mud != nil {
			val, ok, err := e.Mud.ReadUserKeyValue(username, filePath, key)
			if err == nil {
				return val, ok
			}
			// User is offline: fallback to file read with lock
			unlock := e.Mud.LockFile(filePath)
			defer unlock()
		}
	}

	data, err := e.readKeyValueFile(filePath)
	if err != nil {
		// Log error but don't crash, return not found
		return "", false
	}

	val, ok := data[key]
	if !ok {
		return "", false
	}
	return val, true
}

func (e *Engine) writeKeyValueFile(filePath string, data map[string]string) error {
	var builder strings.Builder
	for key, value := range data {
		builder.WriteString(fmt.Sprintf("%s"+splitCharacter+"%s\n", key, value))
	}
	return e.Storage.Write(filePath, []byte(builder.String()))
}

func (e *Engine) writeKeyValue(filePath string, key string, value string) {
	if filePath == "MEMORY" {
		e.TempState[key] = value
		return
	}

	currentPath := e.getCurrentFilePath()
	if filePath == currentPath {
		if err := e.loadStateCache(); err == nil {
			e.mu.Lock()
			e.stateCache[key] = value
			e.isDirty = true
			e.mu.Unlock()
			return
		}
	}

	if username, ok := e.usernameFromSavePath(filePath); ok {
		if e.Mud != nil {
			err := e.Mud.WriteUserKeyValue(username, filePath, key, value)
			if err == nil {
				return
			}
			// User is offline: fallback to file write with lock
			unlock := e.Mud.LockFile(filePath)
			defer unlock()
		}
	}

	data, err := e.readKeyValueFile(filePath)
	if err != nil {
		// we ignore this for now
		data = make(map[string]string)
	}
	data[key] = value
	err = e.writeKeyValueFile(filePath, data)
	if err != nil {
		e.i18nError(ErrorSave, err)
	}
}

func (e *Engine) deleteKeyValue(filePath string, key string) {
	if filePath == "MEMORY" {
		delete(e.TempState, key)
		return
	}

	currentPath := e.getCurrentFilePath()
	if filePath == currentPath {
		if err := e.loadStateCache(); err == nil {
			e.mu.Lock()
			delete(e.stateCache, key)
			e.isDirty = true
			e.mu.Unlock()
			return
		}
	}

	if username, ok := e.usernameFromSavePath(filePath); ok {
		if e.Mud != nil {
			err := e.Mud.DeleteUserKeyValue(username, filePath, key)
			if err == nil {
				return
			}
			// User is offline: fallback to file delete with lock
			unlock := e.Mud.LockFile(filePath)
			defer unlock()
		}
	}

	data, err := e.readKeyValueFile(filePath)
	if err != nil {
		// File doesn't exist or can't be read - nothing to delete
		return
	}
	delete(data, key)
	err = e.writeKeyValueFile(filePath, data)
	if err != nil {
		e.i18nError(ErrorSave, err)
	}
}

// loadStateCache loads the active player's state file into stateCache if not already loaded.
func (e *Engine) loadStateCache() error {
	e.mu.RLock()
	if e.stateCache != nil {
		e.mu.RUnlock()
		return nil
	}
	e.mu.RUnlock()

	filePath := e.getCurrentFilePath()
	if filePath == "MEMORY" {
		e.mu.Lock()
		if e.stateCache == nil {
			e.stateCache = make(map[string]string)
		}
		e.mu.Unlock()
		return nil
	}

	data := make(map[string]string)
	content, err := e.Storage.Read(filePath)
	if err == nil {
		scanner := bufio.NewScanner(strings.NewReader(string(content)))
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" || strings.HasPrefix(line, commentCharacter) {
				continue
			}
			parts := strings.SplitN(line, splitCharacter, 2)
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				value := strings.TrimSpace(parts[1])
				data[key] = value
			}
		}
	}

	e.mu.Lock()
	if e.stateCache == nil {
		e.stateCache = data
	}
	e.mu.Unlock()
	return nil
}

// FlushState writes the stateCache back to disk if it is dirty.
func (e *Engine) FlushState() error {
	e.mu.Lock()
	if e.stateCache == nil || !e.isDirty {
		e.mu.Unlock()
		return nil
	}

	dataCopy := make(map[string]string, len(e.stateCache))
	for k, v := range e.stateCache {
		dataCopy[k] = v
	}
	e.isDirty = false
	e.mu.Unlock()

	filePath := e.getCurrentFilePath()
	if filePath == "MEMORY" {
		return nil
	}

	var builder strings.Builder
	for key, value := range dataCopy {
		builder.WriteString(fmt.Sprintf("%s"+splitCharacter+"%s\n", key, value))
	}
	err := e.Storage.Write(filePath, []byte(builder.String()))
	if err != nil {
		e.mu.Lock()
		e.isDirty = true
		e.mu.Unlock()
		return err
	}
	return nil
}

// CurrentStatePath returns the storage path of the active session's state file.
func (e *Engine) CurrentStatePath() string {
	return e.getCurrentFilePath()
}

// ReadKeyValueDirect reads a key directly from the engine's active stateCache or TempState.
func (e *Engine) ReadKeyValueDirect(key string) (string, bool) {
	if err := e.loadStateCache(); err != nil {
		return "", false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	val, ok := e.stateCache[key]
	return val, ok
}

// WriteKeyValueDirect writes a key-value directly to the engine's active stateCache or TempState.
func (e *Engine) WriteKeyValueDirect(key, value string) {
	if err := e.loadStateCache(); err != nil {
		return
	}
	e.mu.Lock()
	e.stateCache[key] = value
	e.isDirty = true
	e.mu.Unlock()
}

// DeleteKeyValueDirect deletes a key directly from the engine's active stateCache or TempState.
func (e *Engine) DeleteKeyValueDirect(key string) {
	if err := e.loadStateCache(); err != nil {
		return
	}
	e.mu.Lock()
	delete(e.stateCache, key)
	e.isDirty = true
	e.mu.Unlock()
}
