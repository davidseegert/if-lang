package mudserver

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/davidseegert/if-lang/pkg/engine"
)

func TestCleanupExpiredSessions(t *testing.T) {
	s := NewGameServer("../../data_test", "en")
	defer s.StopCleanup()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/output", nil)
	sess, err := s.GetOrCreateSession(w, r)
	if err != nil {
		t.Fatalf("Failed to create session: %v", err)
	}

	s.SetSessionTimeout(time.Second)
	s.Mu.Lock()
	sess.LastActive = time.Now().Add(-time.Minute)
	s.Mu.Unlock()

	s.cleanupExpiredSessions(time.Now())

	s.Mu.RLock()
	_, exists := s.Sessions[sess.ID]
	s.Mu.RUnlock()
	if exists {
		t.Fatalf("Expected expired session to be removed")
	}
	select {
	case <-sess.IO.done:
	default:
		t.Fatalf("Expected expired session IO to be closed")
	}
}

func TestSessionCookieSecurityFlags(t *testing.T) {
	s := NewGameServer("../../data_test", "en")
	defer s.StopCleanup()

	for _, tc := range []struct {
		name         string
		useTLS       bool
		trustProxy   bool
		proxyProto   string
		secureCookie bool
	}{
		{name: "http", secureCookie: false},
		{name: "https", useTLS: true, secureCookie: true},
		{name: "proxy https", trustProxy: true, proxyProto: "https", secureCookie: true},
		{name: "proxy ignored", trustProxy: false, proxyProto: "https", secureCookie: false},
		{name: "proxy http", trustProxy: true, proxyProto: "http", secureCookie: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.SetTrustProxy(tc.trustProxy)
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/api/output", nil)
			if tc.useTLS {
				r.TLS = &tls.ConnectionState{}
			}
			if tc.proxyProto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proxyProto)
			}
			sess, err := s.GetOrCreateSession(w, r)
			if err != nil {
				t.Fatalf("GetOrCreateSession failed: %v", err)
			}
			defer func() {
				sess.IO.Close()
				s.Mu.Lock()
				delete(s.Sessions, sess.ID)
				s.Mu.Unlock()
			}()

			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("Expected 1 session cookie, got %d", len(cookies))
			}
			c := cookies[0]
			if c.Name != "session_id" {
				t.Errorf("Unexpected cookie name %q", c.Name)
			}
			if !c.HttpOnly {
				t.Errorf("Session cookie must be HttpOnly")
			}
			if c.SameSite != http.SameSiteLaxMode {
				t.Errorf("Expected SameSite=Lax, got %v", c.SameSite)
			}
			if c.Secure != tc.secureCookie {
				t.Errorf("Secure flag=%v, want %v", c.Secure, tc.secureCookie)
			}
		})
	}
}

func TestAccountChangeRevokesExistingSession(t *testing.T) {
	s := NewGameServer("../../data_test", "en")
	defer s.StopCleanup()

	tmp := t.TempDir()
	webIO := NewWebIO()
	e, err := engine.NewEngine(webIO, "../../data_test", false, true, s)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	e.BasePath = tmp
	e.GameDir = "game"
	if err := e.CreateUser("alice", engine.HashPassword("oldpass")); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	e.SetCurrentUser("alice")
	if err := e.ResetUserPassword("alice", "newpass"); err != nil {
		t.Fatalf("ResetUserPassword failed: %v", err)
	}
	oldID := "old-session-id"
	s.Sessions[oldID] = &Session{ID: oldID, Engine: e, IO: webIO, LastActive: time.Now()}

	req := httptest.NewRequest("GET", "/api/output", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: oldID})
	w := httptest.NewRecorder()
	sess, err := s.GetOrCreateSession(w, req)
	if err != nil {
		t.Fatalf("GetOrCreateSession after reset failed: %v", err)
	}
	defer func() {
		sess.IO.Close()
		s.Mu.Lock()
		delete(s.Sessions, sess.ID)
		s.Mu.Unlock()
	}()
	if sess.ID == oldID {
		t.Fatalf("expected account change to invalidate old session")
	}
	s.Mu.RLock()
	_, oldExists := s.Sessions[oldID]
	s.Mu.RUnlock()
	if oldExists {
		t.Errorf("old session should have been removed")
	}
	select {
	case <-webIO.done:
	default:
		t.Errorf("old session IO should be closed")
	}
}

func TestTerminateUserSessions(t *testing.T) {
	s := NewGameServer("../../data_test", "en")
	defer s.StopCleanup()

	newSession := func() *Session {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/output", nil)
		sess, err := s.GetOrCreateSession(w, r)
		if err != nil {
			t.Fatalf("GetOrCreateSession failed: %v", err)
		}
		return sess
	}

	oldSess := newSession()
	newSess := newSession()
	oldSess.Engine.SetCurrentUser("alice")
	newSess.Engine.SetCurrentUser("alice")
	defer func() {
		newSess.IO.Close()
		s.Mu.Lock()
		delete(s.Sessions, newSess.ID)
		s.Mu.Unlock()
	}()

	s.TerminateUserSessions("Alice", newSess.ID)

	s.Mu.RLock()
	_, oldExists := s.Sessions[oldSess.ID]
	_, newExists := s.Sessions[newSess.ID]
	s.Mu.RUnlock()
	if oldExists {
		t.Errorf("older session should be removed on new login")
	}
	if !newExists {
		t.Errorf("current session should remain")
	}
	select {
	case <-oldSess.IO.done:
	default:
		t.Errorf("older session IO should be closed")
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setAPIHeaders(w)
		w.WriteHeader(http.StatusOK)
	}), true)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/output", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	h.ServeHTTP(w, r)
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options=%q", got)
	}
	if got := w.Header().Get("Strict-Transport-Security"); got == "" {
		t.Errorf("Expected HSTS header when proxy reports https")
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control=%q, want no-store", got)
	}

	// Without trusting the proxy header, plain HTTP must not receive HSTS.
	hNoProxy := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), false)
	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/api/output", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	hNoProxy.ServeHTTP(w, r)
	if got := w.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("Unexpected HSTS header without trusted proxy: %q", got)
	}
}
