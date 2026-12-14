//go:build !unix

package tty

import "io"

// WindowSize reports terminal dimensions when supported on the host platform.
func WindowSize(_ io.Writer) (width, height int, ok bool) {
	return 0, 0, false
}
