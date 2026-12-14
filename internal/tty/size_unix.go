//go:build unix

package tty

import (
	"io"
	"syscall"
	"unsafe"
)

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

type fdHolder interface {
	Fd() uintptr
}

// WindowSize queries the current terminal dimensions (columns, rows) for w
// via TIOCGWINSZ when w wraps a file descriptor backed by a TTY.
func WindowSize(w io.Writer) (width, height int, ok bool) {
	f, isFD := w.(fdHolder)
	if !isFD {
		return 0, 0, false
	}

	var ws winsize
	//nolint:gosec // G103: TIOCGWINSZ writes terminal geometry directly into a stack-allocated winsize struct.
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 || ws.Col == 0 || ws.Row == 0 {
		return 0, 0, false
	}
	return int(ws.Col), int(ws.Row), true
}
