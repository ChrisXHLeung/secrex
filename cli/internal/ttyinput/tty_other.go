//go:build !windows

package ttyinput

import (
	"os"
	"runtime"
)

// isTerminal also accepts devices such as /dev/null; disableEcho then fails and the prompt is refused.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// isInteractive asks stty, which fails for devices that are not terminals.
func isInteractive(f *os.File) bool {
	if !isTerminal(f) {
		return false
	}
	_, err := runStty(f, "-g")
	return err == nil
}

// maxTypedLine is the line length from which the terminal may have dropped characters without notice.
// Terminals keep 4096 bytes of a line on Linux and 1024 on macOS.
func maxTypedLine() int {
	if runtime.GOOS == "darwin" {
		return 1000
	}
	return 4095
}

func disableEcho(in *os.File) (func(), error) {
	return disableEchoStty(in)
}
