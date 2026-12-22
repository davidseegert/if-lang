package mudclient

import "sync"

// terminalMasker tracks the server's password_mode protocol signal and
// switches terminal echo off until the next input line is consumed.
type terminalMasker struct {
	mu     sync.Mutex
	masked bool
}

func (m *terminalMasker) SetMasked(masked bool) {
	m.mu.Lock()
	if m.masked == masked {
		m.mu.Unlock()
		return
	}
	m.masked = masked
	m.mu.Unlock()
	setTerminalEcho(!masked)
}

func (m *terminalMasker) ConsumeMasked() bool {
	m.mu.Lock()
	wasMasked := m.masked
	m.masked = false
	m.mu.Unlock()
	if wasMasked {
		setTerminalEcho(true)
	}
	return wasMasked
}

func (m *terminalMasker) Restore() {
	m.mu.Lock()
	m.masked = false
	m.mu.Unlock()
	setTerminalEcho(true)
}
