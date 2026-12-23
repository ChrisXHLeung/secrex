//go:build !windows

package ttyinput

import (
	"io"
	"os"
	"runtime"
	"syscall"
	"time"
)

// resumeSignals arrive when a suspended process continues.
var resumeSignals = []os.Signal{syscall.SIGCONT}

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

func openTextTerminal(in *os.File, out io.Writer, _ int) (*textTerminal, error) {
	return openSttyText(in, out)
}

// discardInput makes reads return without a complete line, and with nothing after a pause of discardQuiet
// (stty counts in tenths of a second). The caller restores the settings.
func discardInput(in *os.File) {
	if _, err := runStty(in, "-icanon", "-echo", "min", "0", "time", "1"); err != nil {
		return
	}
	buf := make([]byte, 4096)
	defer clear(buf)
	for start := time.Now(); time.Since(start) < discardLimit; {
		if n, err := in.Read(buf); n == 0 || err != nil {
			return
		}
	}
}

// maxTypedLine is the length of a delivered piece from which the terminal may have dropped characters
// without notice. What Ctrl+D has already delivered does not count, because it has left the terminal.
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
