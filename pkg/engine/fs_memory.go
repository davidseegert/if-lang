package engine

import (
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// MemoryFS is a concurrency-safe in-memory fs.FS built from a map of
// slash-separated paths to file contents. It is used by the browser playground
// to run game data supplied by JavaScript without a backing disk or embedded
// archive. Replace swaps the whole file snapshot atomically so a running engine
// can hot-reload edited files on its next turn.
type MemoryFS struct {
	mu    sync.RWMutex
	files map[string][]byte
	dirs  map[string][]string
}

// NewMemoryFS creates a MemoryFS containing the given files. Parent
// directories are derived automatically. Paths are cleaned and absolute
// prefixes are stripped so leading slashes are harmless.
func NewMemoryFS(files map[string]string) *MemoryFS {
	fileMap, dirs := buildMemoryData(files)
	return &MemoryFS{files: fileMap, dirs: dirs}
}

// Replace atomically swaps the filesystem contents with the supplied files.
func (m *MemoryFS) Replace(files map[string]string) {
	fileMap, dirs := buildMemoryData(files)
	m.mu.Lock()
	m.files = fileMap
	m.dirs = dirs
	m.mu.Unlock()
}

func buildMemoryData(files map[string]string) (map[string][]byte, map[string][]string) {
	fileMap := make(map[string][]byte, len(files))
	dirs := map[string][]string{".": nil}
	for rawName, content := range files {
		name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(rawName, "\\", "/")), "/")
		if name == "" || name == "." {
			continue
		}
		fileMap[name] = []byte(content)
		parent := path.Dir(name)
		for {
			if _, ok := dirs[parent]; !ok {
				dirs[parent] = nil
			}
			if parent == "." {
				break
			}
			parent = path.Dir(parent)
		}
	}
	for name := range fileMap {
		child := name
		for child != "." {
			parent := path.Dir(child)
			dirs[parent] = appendUnique(dirs[parent], path.Base(child))
			child = parent
		}
	}
	for dir, entries := range dirs {
		sort.Strings(entries)
		dirs[dir] = entries
	}
	return fileMap, dirs
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

// Open implements fs.FS.
func (m *MemoryFS) Open(name string) (fs.File, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.openLocked(name)
}

func (m *MemoryFS) openLocked(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if data, ok := m.files[name]; ok {
		return &memoryFile{name: path.Base(name), data: data}, nil
	}
	if children, ok := m.dirs[name]; ok {
		file := &memoryFile{name: path.Base(name), dir: true}
		if name == "." {
			file.name = "."
		}
		for _, child := range children {
			childPath := child
			if name != "." {
				childPath = path.Join(name, child)
			}
			_, isDir := m.dirs[childPath]
			file.entries = append(file.entries, memoryDirEntry{
				name:  child,
				isDir: isDir,
				size:  int64(len(m.files[childPath])),
			})
		}
		return file, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// ReadFile implements fs.ReadFileFS.
func (m *MemoryFS) ReadFile(name string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrInvalid}
	}
	data, ok := m.files[name]
	if !ok {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	return append([]byte(nil), data...), nil
}

// ReadDir implements fs.ReadDirFS.
func (m *MemoryFS) ReadDir(name string) ([]fs.DirEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	file, err := m.openLocked(name)
	if err != nil {
		return nil, err
	}
	return file.(*memoryFile).ReadDir(-1)
}

// Stat implements fs.StatFS.
func (m *MemoryFS) Stat(name string) (fs.FileInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	if data, ok := m.files[name]; ok {
		return memoryFileInfo{name: path.Base(name), size: int64(len(data))}, nil
	}
	if _, ok := m.dirs[name]; ok {
		fileInfoName := path.Base(name)
		if name == "." {
			fileInfoName = "."
		}
		return memoryFileInfo{name: fileInfoName, isDir: true}, nil
	}
	return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
}

type memoryFile struct {
	name    string
	data    []byte
	dir     bool
	entries []memoryDirEntry
	offset  int64
	readIdx int
}

func (f *memoryFile) Read(p []byte) (int, error) {
	if f.dir {
		return 0, &fs.PathError{Op: "read", Path: f.name, Err: fs.ErrInvalid}
	}
	if f.offset >= int64(len(f.data)) {
		return 0, io.EOF
	}
	n := copy(p, f.data[f.offset:])
	f.offset += int64(n)
	return n, nil
}

func (f *memoryFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if !f.dir {
		return nil, &fs.PathError{Op: "readdir", Path: f.name, Err: fs.ErrInvalid}
	}
	remaining := f.entries[f.readIdx:]
	if n <= 0 {
		f.readIdx = len(f.entries)
		out := make([]fs.DirEntry, len(remaining))
		for i := range remaining {
			out[i] = remaining[i]
		}
		return out, nil
	}
	if len(remaining) == 0 {
		return nil, io.EOF
	}
	if n > len(remaining) {
		n = len(remaining)
	}
	out := make([]fs.DirEntry, n)
	for i := 0; i < n; i++ {
		out[i] = remaining[i]
	}
	f.readIdx += n
	return out, nil
}

func (f *memoryFile) Stat() (fs.FileInfo, error) {
	if f.dir {
		return memoryFileInfo{name: f.name, isDir: true}, nil
	}
	return memoryFileInfo{name: f.name, size: int64(len(f.data))}, nil
}

func (f *memoryFile) Close() error { return nil }

type memoryDirEntry struct {
	name  string
	isDir bool
	size  int64
}

func (e memoryDirEntry) Name() string { return e.name }
func (e memoryDirEntry) IsDir() bool  { return e.isDir }
func (e memoryDirEntry) Type() fs.FileMode {
	if e.isDir {
		return fs.ModeDir
	}
	return 0
}
func (e memoryDirEntry) Info() (fs.FileInfo, error) {
	return memoryFileInfo{name: e.name, isDir: e.isDir, size: e.size}, nil
}

type memoryFileInfo struct {
	name  string
	isDir bool
	size  int64
}

func (i memoryFileInfo) Name() string { return i.name }
func (i memoryFileInfo) Size() int64  { return i.size }
func (i memoryFileInfo) Mode() fs.FileMode {
	if i.isDir {
		return fs.ModeDir | 0555
	}
	return 0444
}
func (i memoryFileInfo) ModTime() time.Time { return time.Time{} }
func (i memoryFileInfo) IsDir() bool        { return i.isDir }
func (i memoryFileInfo) Sys() any           { return nil }
