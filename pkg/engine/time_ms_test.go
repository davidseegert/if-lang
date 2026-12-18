package engine

import (
	"testing"
	"time"
)

func TestTimeMsWord(t *testing.T) {
	origNow, origOrigin := clockNow, clockOrigin
	defer func() {
		clockNow, clockOrigin = origNow, origOrigin
	}()

	base := time.Unix(1700000000, 0)
	clockOrigin = base
	clockNow = func() time.Time { return base.Add(1250 * time.Millisecond) }

	e := NewTestEngine("")
	if _, ok := e.Words["time_ms"]; !ok {
		t.Fatal("time_ms word not registered")
	}

	e.Words["time_ms"](e)
	if len(e.Stack) != 1 {
		t.Fatalf("time_ms pushed %d values, want 1", len(e.Stack))
	}
	if got := e.stackPopNumber(); got != 1250 {
		t.Fatalf("time_ms = %v, want 1250", got)
	}

	// A clock that goes backwards must clamp to zero rather than produce a
	// negative elapsed time.
	clockNow = func() time.Time { return base.Add(-5 * time.Millisecond) }
	e.Words["time_ms"](e)
	if got := e.stackPopNumber(); got != 0 {
		t.Fatalf("time_ms with backwards clock = %v, want 0", got)
	}
}
