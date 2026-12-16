//go:build !dev || js

package engine

type sessionLogger struct{}

// SetLogConfig is a no-op outside dev builds.
func (e *Engine) SetLogConfig(cfg LogConfig) error { return nil }

// CloseLogger is a no-op outside dev builds.
func (e *Engine) CloseLogger() {}

// LogStatus always reports logging off outside dev builds.
func (e *Engine) LogStatus() (LogMode, string) { return LogModeOff, "" }

// LogNote is a no-op outside dev builds.
func (e *Engine) LogNote(text string) error { return nil }

func (e *Engine) logPauseOutput(paused bool)      {}
func (e *Engine) logFlushIntro()                  {}
func (e *Engine) logBeginTurn(room, input string) {}
func (e *Engine) logRecordConfigMessage(key string) {
}
func (e *Engine) logEndTurn(endRoom string) {}
func (e *Engine) logSkipCurrentTurn()       {}
