//go:build !windows

package ttyinput

import "os"

// isTerminal also accepts devices such as /dev/null; disableEcho then fails and the prompt is refused.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func disableEcho(in *os.File) (func(), error) {
	return disableEchoStty(in)
}
