//go:build darwin

package mudclient

import (
	"os"
	"syscall"
	"unsafe"
)

func setTerminalEcho(enabled bool) bool {
	fd := os.Stdin.Fd()
	var termios syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCGETA), uintptr(unsafe.Pointer(&termios))); errno != 0 {
		return false
	}
	if enabled {
		termios.Lflag |= syscall.ECHO
	} else {
		termios.Lflag &^= syscall.ECHO
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCSETA), uintptr(unsafe.Pointer(&termios))); errno != 0 {
		return false
	}
	return true
}
