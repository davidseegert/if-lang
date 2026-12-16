package engine

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

type ConcurrentMudManager struct {
	mu        sync.RWMutex
	engines   map[string]*Engine
	fileLocks map[string]*sync.Mutex
	locksMu   sync.Mutex
}

func (c *ConcurrentMudManager) Broadcast(roomName, message string) {}
func (c *ConcurrentMudManager) GetPlayersInRoom(roomName string) []string {
	return nil
}
func (c *ConcurrentMudManager) GetAllOnlineUsers() []string {
	return nil
}
func (c *ConcurrentMudManager) SendToUser(username, message string) {}

func (c *ConcurrentMudManager) LockFile(filePath string) func() {
	c.locksMu.Lock()
	if c.fileLocks == nil {
		c.fileLocks = make(map[string]*sync.Mutex)
	}
	mu, ok := c.fileLocks[filePath]
	if !ok {
		mu = &sync.Mutex{}
		c.fileLocks[filePath] = mu
	}
	c.locksMu.Unlock()

	mu.Lock()
	return func() {
		mu.Unlock()
	}
}

func (c *ConcurrentMudManager) ReadUserKeyValue(username, filePath, key string) (string, bool, error) {
	c.mu.RLock()
	eng, ok := c.engines[strings.ToLower(username)]
	c.mu.RUnlock()
	if !ok {
		return "", false, fmt.Errorf("user offline")
	}
	val, ok := eng.ReadKeyValueDirect(key)
	return val, ok, nil
}

func (c *ConcurrentMudManager) WriteUserKeyValue(username, filePath, key, value string) error {
	c.mu.RLock()
	eng, ok := c.engines[strings.ToLower(username)]
	c.mu.RUnlock()
	if !ok {
		return fmt.Errorf("user offline")
	}
	eng.WriteKeyValueDirect(key, value)
	return nil
}

func (c *ConcurrentMudManager) DeleteUserKeyValue(username, filePath, key string) error {
	c.mu.RLock()
	eng, ok := c.engines[strings.ToLower(username)]
	c.mu.RUnlock()
	if !ok {
		return fmt.Errorf("user offline")
	}
	eng.DeleteKeyValueDirect(key)
	return nil
}

func TestMudConcurrency(t *testing.T) {
	gameDir := "../../data_test"
	mockIO1 := NewTestMockIO("")
	mockIO2 := NewTestMockIO("")

	mgr := &ConcurrentMudManager{
		engines: make(map[string]*Engine),
	}

	alice, err := NewEngine(mockIO1, gameDir, false, true, mgr)
	if err != nil {
		t.Fatalf("Failed to create Alice: %v", err)
	}
	alice.SetCurrentUser("Alice")

	bob, err := NewEngine(mockIO2, gameDir, false, true, mgr)
	if err != nil {
		t.Fatalf("Failed to create Bob: %v", err)
	}
	bob.SetCurrentUser("Bob")

	mgr.mu.Lock()
	mgr.engines["alice"] = alice
	mgr.engines["bob"] = bob
	mgr.mu.Unlock()

	var wg sync.WaitGroup
	const iterations = 200

	// Alice concurrently updates Bob's state
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			alice.writeKeyValue(bob.getCurrentFilePath(), "alice_score", fmt.Sprintf("%d", i))
		}
	}()

	// Bob concurrently updates Alice's state
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			bob.writeKeyValue(alice.getCurrentFilePath(), "bob_score", fmt.Sprintf("%d", i))
		}
	}()

	// Also concurrently read values
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			_, _ = alice.readKeyValue(bob.getCurrentFilePath(), "alice_score")
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			_, _ = bob.readKeyValue(alice.getCurrentFilePath(), "bob_score")
		}
	}()

	wg.Wait()
}
