//go:build !windows

package archive

import (
	"os"
	"syscall"
)

// openForReading refuses a symlink and never waits for the other end of a named pipe.
func openForReading(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
