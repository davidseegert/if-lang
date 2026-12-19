package engine

// HybridStorage routes the active session state file to memory while keeping
// all other paths (named save slots, users, etc.) on the backing storage.
// This allows production CLI runs to avoid per-turn writes to _current.if
// while explicit save/load commands still persist to disk.
type HybridStorage struct {
	activePath func() string
	memory     *MemoryStorage
	backing    Storage
}

func NewHybridStorage(activePath func() string, backing Storage) *HybridStorage {
	if backing == nil {
		backing = NewMemoryStorage()
	}
	return &HybridStorage{
		activePath: activePath,
		memory:     NewMemoryStorage(),
		backing:    backing,
	}
}

func (h *HybridStorage) isActive(path string) bool {
	if path == "MEMORY" {
		return true
	}
	return h.activePath != nil && h.activePath() == path
}

func (h *HybridStorage) Read(path string) ([]byte, error) {
	if h.isActive(path) {
		return h.memory.Read(path)
	}
	return h.backing.Read(path)
}

func (h *HybridStorage) Write(path string, data []byte) error {
	if h.isActive(path) {
		return h.memory.Write(path, data)
	}
	return h.backing.Write(path, data)
}

func (h *HybridStorage) Delete(path string) error {
	if h.isActive(path) {
		return h.memory.Delete(path)
	}
	return h.backing.Delete(path)
}

func (h *HybridStorage) Exists(path string) bool {
	if h.isActive(path) {
		return h.memory.Exists(path)
	}
	return h.backing.Exists(path)
}

func (h *HybridStorage) Rename(oldPath, newPath string) error {
	oldActive := h.isActive(oldPath)
	newActive := h.isActive(newPath)
	switch {
	case oldActive && newActive:
		return h.memory.Rename(oldPath, newPath)
	case !oldActive && !newActive:
		return h.backing.Rename(oldPath, newPath)
	case oldActive:
		data, err := h.memory.Read(oldPath)
		if err != nil {
			return err
		}
		if err := h.backing.Write(newPath, data); err != nil {
			return err
		}
		return h.memory.Delete(oldPath)
	default:
		data, err := h.backing.Read(oldPath)
		if err != nil {
			return err
		}
		if err := h.memory.Write(newPath, data); err != nil {
			return err
		}
		return h.backing.Delete(oldPath)
	}
}

// UseEphemeralCurrentState switches the active session state file to RAM while
// keeping all other storage paths on the existing (persistent) backing.
func (e *Engine) UseEphemeralCurrentState() {
	if _, ok := e.Storage.(*HybridStorage); ok {
		return
	}
	e.Storage = NewHybridStorage(func() string {
		return e.getCurrentFilePath()
	}, e.Storage)
}
