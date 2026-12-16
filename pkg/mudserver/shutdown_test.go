package mudserver

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGracefulShutdownStateFlushing(t *testing.T) {
	// Setup game directory using the test data folder
	gameDir := "../../data_test"
	s := NewGameServer(gameDir, "en")

	// Create request and response recorder for session initialization
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)

	sess, err := s.GetOrCreateSession(w, r)
	if err != nil {
		t.Fatalf("Failed to create session: %v", err)
	}

	// Login the user to make them active with a save file
	username := "test_shutdown_user"
	sess.Engine.SetCurrentUser(username)

	// Configure engine paths for testing so saves go to save_test/data_test
	absGameDir, _ := filepath.Abs(gameDir)
	sess.Engine.BasePath = filepath.Dir(absGameDir)
	sess.Engine.GameDir = "data_test"
	sess.Engine.SaveDir = "save_test"

	savePath := filepath.Join(sess.Engine.BasePath, "save_test", "data_test", username+".if")

	// Clean up save file if it exists from previous run
	os.Remove(savePath)
	defer os.Remove(savePath)

	// Mutate user state in-memory only via WriteKeyValueDirect
	sess.Engine.WriteKeyValueDirect("test_key", "test_value")

	// Verify it is NOT yet on disk (since it hasn't been flushed/saved)
	if _, err := os.Stat(savePath); !os.IsNotExist(err) {
		t.Errorf("Expected save file to not exist yet, but it does: %s", savePath)
	}

	// Simulate graceful server shutdown sequence
	s.Mu.Lock()
	for _, session := range s.Sessions {
		session.IO.Close()
		if err := session.Engine.FlushState(); err != nil {
			t.Fatalf("FlushState failed during shutdown simulation: %v", err)
		}
	}
	s.Mu.Unlock()

	// Verify the save file now exists
	if _, err := os.Stat(savePath); os.IsNotExist(err) {
		t.Fatalf("Expected save file to be flushed to disk at %s, but it was not found", savePath)
	}

	// Read and verify contents
	content, err := os.ReadFile(savePath)
	if err != nil {
		t.Fatalf("Failed to read flushed save file: %v", err)
	}

	if !strings.Contains(string(content), "test_key test_value") {
		t.Errorf("Expected save file to contain 'test_key test_value', got:\n%s", string(content))
	}
}
