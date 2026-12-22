//go:build !linux && !darwin && !windows

package mudclient

func setTerminalEcho(enabled bool) bool { return false }
