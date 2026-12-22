//go:build windows

package mudclient

import "syscall"

var procSetConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

func setTerminalEcho(enabled bool) bool {
	h, err := syscall.GetStdHandle(syscall.STD_INPUT_HANDLE)
	if err != nil {
		return false
	}
	var mode uint32
	if err := syscall.GetConsoleMode(h, &mode); err != nil {
		return false
	}
	const enableEchoInput = 0x0004
	if enabled {
		mode |= enableEchoInput
	} else {
		mode &^= enableEchoInput
	}
	r1, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(mode))
	return r1 != 0
}
