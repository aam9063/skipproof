package strace

import (
	"os"
	"syscall"
	"unsafe"
)

// isTerminal tells a terminal from other character devices such as /dev/null.
func isTerminal(f *os.File) bool {
	var settings syscall.Termios
	//nolint:gosec // TCGETS only fills the structure it is given.
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&settings)))
	return errno == 0
}
