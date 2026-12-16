package mudserver

import (
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

func TestSessionCleanupExit(t *testing.T) {
	s := NewGameServer("../../data_test", "en")

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)

	sess, err := s.GetOrCreateSession(w, r)
	if err != nil {
		t.Fatalf("Failed to get or create session: %v", err)
	}

	time.Sleep(100 * time.Millisecond)
	gomsBefore := runtime.NumGoroutine()

	s.Mu.Lock()
	sess.LastActive = time.Now().Add(-1 * time.Hour)
	s.Mu.Unlock()

	// Trigger cleanup manually
	s.Mu.Lock()
	now := time.Now()
	for id, session := range s.Sessions {
		if now.Sub(session.LastActive) > 30*time.Minute {
			session.IO.Close()
			delete(s.Sessions, id)
		}
	}
	s.Mu.Unlock()

	// Allow goroutine to exit
	time.Sleep(100 * time.Millisecond)

	gomsAfter := runtime.NumGoroutine()
	if gomsAfter >= gomsBefore {
		t.Errorf("Expected goroutine count to decrease after session cleanup, before: %d, after: %d", gomsBefore, gomsAfter)
	}
}
