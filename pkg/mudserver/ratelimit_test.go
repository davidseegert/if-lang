package mudserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterBurstAndRefill(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	limiter := newRateLimiter(10, 3, func() time.Time { return now })

	for i := 0; i < 3; i++ {
		if !limiter.Allow("ip:127.0.0.1") {
			t.Fatalf("request %d should be allowed within burst", i+1)
		}
	}
	if limiter.Allow("ip:127.0.0.1") {
		t.Fatalf("request beyond burst should be rejected")
	}
	if !limiter.Allow("ip:10.0.0.2") {
		t.Fatalf("separate IP should have its own bucket")
	}
	now = now.Add(100 * time.Millisecond)
	if !limiter.Allow("ip:127.0.0.1") {
		t.Fatalf("bucket should refill over time")
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	perIP := newRateLimiter(1, 1, func() time.Time { return now })
	global := newRateLimiter(100, 100, func() time.Time { return now })
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := withRateLimit(next, perIP, global, false)

	req := httptest.NewRequest("GET", "/api/output", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("first request status = %d, want 200", w.Code)
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("second request status = %d, want 429", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Errorf("expected Retry-After header on 429")
	}

	// Static paths are not API-limited.
	staticReq := httptest.NewRequest("GET", "/index.html", nil)
	staticReq.RemoteAddr = "192.0.2.10:1234"
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, staticReq)
	if w.Code != http.StatusOK {
		t.Fatalf("static request status = %d, want 200", w.Code)
	}
}

func TestClientIPProxyHeaderOnlyWhenTrusted(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/output", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")
	if got := clientIP(req, false); got != "192.0.2.10" {
		t.Errorf("untrusted proxy clientIP = %q, want remote IP", got)
	}
	if got := clientIP(req, true); got != "203.0.113.7" {
		t.Errorf("trusted proxy clientIP = %q, want first XFF entry", got)
	}
}
