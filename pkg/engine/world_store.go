package engine

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// SharedStateStore is optionally implemented by a MudManager to provide
// centralized, thread-safe, sharded world state for $* variables and @*
// shared objects in MUD mode.
type SharedStateStore interface {
	ReadSharedKeyValue(key string) (string, bool)
	WriteSharedKeyValue(key, value string)
	DeleteSharedKeyValue(key string)
	SnapshotSharedState() map[string]string
	RewriteSharedValue(oldValue, newValue string)
	UnsetSharedByValue(value string)
	FlushSharedState() error
}

// TurnSerializer is optionally implemented by a MudManager to serialize
// command-turn execution across concurrent player sessions so multi-step
// read-modify-write scripts on shared state are atomic.
type TurnSerializer interface {
	LockTurn() func()
}

// WorldStore stores shared MUD world state in memory and persists it in
// modular plain-text shards under save/<game>/_world/.
type WorldStore struct {
	mu          sync.RWMutex
	flushMu     sync.Mutex
	storage     Storage
	worldDir    string
	data        map[string]string          // canonical key -> value
	shardKeys   map[string]map[string]bool // shard path -> set of keys
	dirtyShards map[string]bool            // shard paths needing flush
}

// NewWorldStore initializes a WorldStore backed by storage at worldDir and
// preloads any existing .if shard files found on disk.
func NewWorldStore(storage Storage, worldDir string) (*WorldStore, error) {
	if storage == nil {
		storage = NewMemoryStorage()
	}
	ws := &WorldStore{
		storage:     storage,
		worldDir:    worldDir,
		data:        make(map[string]string),
		shardKeys:   make(map[string]map[string]bool),
		dirtyShards: make(map[string]bool),
	}
	if worldDir != "" {
		if err := ws.loadFromDisk(); err != nil {
			return nil, err
		}
	}
	return ws, nil
}

func (ws *WorldStore) loadFromDisk() error {
	info, err := os.Stat(ws.worldDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return filepath.WalkDir(ws.worldDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".if") || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		content, err := ws.storage.Read(path)
		if err != nil {
			return err
		}
		scanner := bufio.NewScanner(strings.NewReader(string(content)))
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" || strings.HasPrefix(line, commentCharacter) {
				continue
			}
			parts := strings.SplitN(line, splitCharacter, 2)
			if len(parts) != 2 {
				continue
			}
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			if key == "" {
				continue
			}
			ws.data[key] = val
			shard := ws.shardPathForKey(key)
			if ws.shardKeys[shard] == nil {
				ws.shardKeys[shard] = make(map[string]bool)
			}
			ws.shardKeys[shard][key] = true
		}
		return scanner.Err()
	})
}

// ShardPathForKey maps a canonical shared state key to its deterministic shard
// path under worldDir:
//   - $$var / $var        -> <worldDir>/variables.if
//   - #room$var           -> <worldDir>/rooms/<room>.if
//   - #room@obj$var       -> <worldDir>/rooms/<room>.if
//   - @obj$var / @@obj$var -> <worldDir>/objects/<obj>.if
func ShardPathForKey(worldDir, key string) string {
	clean := strings.TrimSpace(key)
	if strings.HasPrefix(clean, "#") {
		rest := clean[1:]
		if idx := strings.IndexAny(rest, "@$"); idx > 0 {
			roomName := strings.TrimSuffix(rest[:idx], ".if")
			safe := sanitizeShardRelPath(roomName)
			if safe != "" {
				return filepath.Join(worldDir, "rooms", filepath.FromSlash(safe)+".if")
			}
		}
	}
	if strings.HasPrefix(clean, "@") {
		rest := strings.TrimLeft(clean, "@")
		if idx := strings.Index(rest, "$"); idx > 0 {
			objName := sanitizeShardSegment(rest[:idx])
			if objName != "" {
				return filepath.Join(worldDir, "objects", objName+".if")
			}
		}
	}
	return filepath.Join(worldDir, "variables.if")
}

func sanitizeShardRelPath(rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	parts := strings.Split(rel, "/")
	var clean []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == ".." {
			continue
		}
		clean = append(clean, p)
	}
	return strings.Join(clean, "/")
}

func sanitizeShardSegment(seg string) string {
	seg = strings.TrimSpace(seg)
	seg = strings.ReplaceAll(seg, "/", "_")
	seg = strings.ReplaceAll(seg, "\\", "_")
	if seg == "" || seg == "." || seg == ".." {
		return ""
	}
	return seg
}

func (ws *WorldStore) shardPathForKey(key string) string {
	return ShardPathForKey(ws.worldDir, key)
}

func (ws *WorldStore) ReadSharedKeyValue(key string) (string, bool) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	val, ok := ws.data[key]
	return val, ok
}

func (ws *WorldStore) WriteSharedKeyValue(key, value string) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if prev, ok := ws.data[key]; ok && prev == value {
		return
	}
	ws.data[key] = value
	shard := ws.shardPathForKey(key)
	if ws.shardKeys[shard] == nil {
		ws.shardKeys[shard] = make(map[string]bool)
	}
	ws.shardKeys[shard][key] = true
	ws.dirtyShards[shard] = true
}

func (ws *WorldStore) DeleteSharedKeyValue(key string) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if _, ok := ws.data[key]; !ok {
		return
	}
	delete(ws.data, key)
	shard := ws.shardPathForKey(key)
	if keys := ws.shardKeys[shard]; keys != nil {
		delete(keys, key)
	}
	ws.dirtyShards[shard] = true
}

func (ws *WorldStore) SnapshotSharedState() map[string]string {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	out := make(map[string]string, len(ws.data))
	for k, v := range ws.data {
		out[k] = v
	}
	return out
}

// RewriteSharedValue updates every key whose value matches oldValue
// (case-insensitively) to newValue (used when renaming a user holding @* items).
func (ws *WorldStore) RewriteSharedValue(oldValue, newValue string) {
	if oldValue == "" || strings.EqualFold(oldValue, newValue) {
		return
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	for k, v := range ws.data {
		if strings.EqualFold(v, oldValue) {
			ws.data[k] = newValue
			ws.dirtyShards[ws.shardPathForKey(k)] = true
		}
	}
}

// UnsetSharedByValue removes every $_location key matching value (and its
// sibling $_amount key), returning held @* objects to their authored defaults.
func (ws *WorldStore) UnsetSharedByValue(value string) {
	if value == "" {
		return
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	var toDelete []string
	for k, v := range ws.data {
		if strings.HasSuffix(strings.ToLower(k), "$_location") && strings.EqualFold(v, value) {
			toDelete = append(toDelete, k)
			base := k[:len(k)-len("$_location")]
			toDelete = append(toDelete, base+"$_amount")
		}
	}
	for _, k := range toDelete {
		if _, ok := ws.data[k]; ok {
			delete(ws.data, k)
			shard := ws.shardPathForKey(k)
			if keys := ws.shardKeys[shard]; keys != nil {
				delete(keys, k)
			}
			ws.dirtyShards[shard] = true
		}
	}
}

// FlushSharedState persists every dirty shard atomically (temp file + rename)
// and deletes shards that have become empty.
func (ws *WorldStore) FlushSharedState() error {
	if ws.worldDir == "" {
		return nil
	}
	ws.flushMu.Lock()
	defer ws.flushMu.Unlock()

	type shardSnapshot struct {
		path    string
		content []byte
		empty   bool
	}

	ws.mu.Lock()
	if len(ws.dirtyShards) == 0 {
		ws.mu.Unlock()
		return nil
	}
	snapshots := make([]shardSnapshot, 0, len(ws.dirtyShards))
	for shardPath := range ws.dirtyShards {
		keysMap := ws.shardKeys[shardPath]
		if len(keysMap) == 0 {
			snapshots = append(snapshots, shardSnapshot{path: shardPath, empty: true})
			continue
		}
		keys := make([]string, 0, len(keysMap))
		for k := range keysMap {
			if _, exists := ws.data[k]; exists {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			snapshots = append(snapshots, shardSnapshot{path: shardPath, empty: true})
			continue
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, k := range keys {
			b.WriteString(fmt.Sprintf("%s"+splitCharacter+"%s\n", k, ws.data[k]))
		}
		snapshots = append(snapshots, shardSnapshot{path: shardPath, content: []byte(b.String())})
	}
	ws.dirtyShards = make(map[string]bool)
	ws.mu.Unlock()

	var firstErr error
	for _, snap := range snapshots {
		if snap.empty {
			if err := ws.storage.Delete(snap.path); err != nil && firstErr == nil {
				firstErr = err
				ws.markDirty(snap.path)
			}
			continue
		}
		tmpPath := snap.path + ".tmp"
		if err := ws.storage.Write(tmpPath, snap.content); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			ws.markDirty(snap.path)
			continue
		}
		if err := ws.storage.Rename(tmpPath, snap.path); err != nil {
			_ = ws.storage.Delete(tmpPath)
			if firstErr == nil {
				firstErr = err
			}
			ws.markDirty(snap.path)
		}
	}
	return firstErr
}

func (ws *WorldStore) markDirty(shardPath string) {
	ws.mu.Lock()
	ws.dirtyShards[shardPath] = true
	ws.mu.Unlock()
}

// Reset clears all in-memory shared state and deletes the _world directory on disk.
func (ws *WorldStore) Reset() error {
	ws.flushMu.Lock()
	defer ws.flushMu.Unlock()
	ws.mu.Lock()
	ws.data = make(map[string]string)
	ws.shardKeys = make(map[string]map[string]bool)
	ws.dirtyShards = make(map[string]bool)
	ws.mu.Unlock()

	if ws.worldDir == "" {
		return nil
	}
	err := os.RemoveAll(ws.worldDir)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
