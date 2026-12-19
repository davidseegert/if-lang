package ai

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/davidseegert/if-lang/pkg/engine"
)

const (
	MaxStderrBytes  = 4 * 1024
	MaxStdoutBytes  = 16 * 1024
	KillGracePeriod = 500 * time.Millisecond
)

// Client invokes an external if-ai executable once per resolve request over stdin/stdout.
type Client struct {
	BinPath    string
	ConfigPath string
	Mode       engine.AIMode
	TimeoutMs  int
	sem        chan struct{}
}

// NewClient constructs a Client from a HostConfig. Returns nil if no executable was found.
func NewClient(cfg HostConfig) *Client {
	if cfg.BinPath == "" {
		return nil
	}
	timeoutMs := cfg.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = DefaultTimeoutMs
	}
	maxConc := cfg.MaxConcurrent
	if maxConc <= 0 {
		maxConc = DefaultMaxConcurrent
	}
	return &Client{
		BinPath:    cfg.BinPath,
		ConfigPath: cfg.ConfigPath,
		Mode:       cfg.Mode,
		TimeoutMs:  timeoutMs,
		sem:        make(chan struct{}, maxConc),
	}
}

// DiscoverClient discovers host ai.if + if-ai and returns a ready Client (or nil if unavailable).
func DiscoverClient() *Client {
	return NewClient(DiscoverHostConfig())
}

// AttachIfConfigured discovers host AI settings and wires the client onto e when available.
func AttachIfConfigured(e *engine.Engine) *Client {
	if e == nil {
		return nil
	}
	client := DiscoverClient()
	if client != nil {
		e.SetAIResolver(client, client.Mode, client.TimeoutMs)
	}
	return client
}

// Resolve runs `<bin> --protocol 1 --timeout <ms> [--config <path>]` with the
// encoded request on stdin and parses the single-line response from stdout.
func (c *Client) Resolve(ctx context.Context, req engine.AIRequest) (engine.AIResult, error) {
	if c == nil || c.BinPath == "" {
		return engine.AIResult{}, fmt.Errorf("if-ai executable not configured")
	}

	payload, err := EncodeRequest(req)
	if err != nil {
		return engine.AIResult{}, err
	}

	timeoutMs := req.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = c.TimeoutMs
	}
	if timeoutMs <= 0 {
		timeoutMs = DefaultTimeoutMs
	}

	// Bound concurrent spawns across multi-user servers.
	if c.sem != nil {
		select {
		case c.sem <- struct{}{}:
			defer func() { <-c.sem }()
		case <-ctx.Done():
			return engine.AIResult{}, ctx.Err()
		}
	}

	hardTimeout := time.Duration(timeoutMs)*time.Millisecond + KillGracePeriod
	runCtx, cancel := context.WithTimeout(ctx, hardTimeout)
	defer cancel()

	args := []string{
		"--protocol", strconv.Itoa(ProtocolVersion),
		"--timeout", strconv.Itoa(timeoutMs),
	}
	if c.ConfigPath != "" {
		args = append(args, "--config", c.ConfigPath)
	}

	cmd := exec.CommandContext(runCtx, c.BinPath, args...)
	cmd.Stdin = strings.NewReader(payload)

	stdoutBuf := &cappedBuffer{limit: MaxStdoutBytes}
	stderrBuf := &cappedBuffer{limit: MaxStderrBytes}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	runErr := cmd.Run()
	stderrStr := strings.TrimSpace(stderrBuf.String())

	if runErr != nil {
		return engine.AIResult{Stderr: stderrStr}, runErr
	}

	resolved, ok := ParseResponse(stdoutBuf.String())
	if !ok {
		return engine.AIResult{Stderr: stderrStr}, fmt.Errorf("invalid multi-line or oversized response from if-ai")
	}
	return engine.AIResult{
		Command: resolved,
		Stderr:  stderrStr,
	}, nil
}

type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			b.buf.Write(p[:rem])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	return b.buf.String()
}
