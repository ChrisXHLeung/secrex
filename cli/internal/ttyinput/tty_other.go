//go:build !windows

package ttyinput

import (
	"io"
	"os"
	"syscall"
	"time"
	"unsafe"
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

func openTextTerminal(in *os.File, out io.Writer, options inputOptions) (*textTerminal, error) {
	return openSttyText(in, out, options)
}

// timedReads: stty can limit how long a read waits.
const timedReads = true

// keyGoesOn is not needed with timedReads.
func keyGoesOn(*os.File) bool { return true }

// sharesScreen reports whether out is a terminal, and not a file or a device without a screen.
func sharesScreen(_ *os.File, out io.Writer) bool {
	f, ok := out.(*os.File)
	var size struct{ rows, columns, x, y uint16 }
	return ok && ioctl(f, syscall.TIOCGWINSZ, unsafe.Pointer(&size)) == nil
}

// canSuspend: Ctrl+Z works in terminals that stty sets up.
const canSuspend = true

// suspend stops the process, and all others that Ctrl+Z would stop, until the shell continues them. It returns false
// if the system did not stop them, because no shell could continue them.
func suspend(resumed <-chan os.Signal) bool {
	if syscall.Kill(0, syscall.SIGTSTP) != nil {
		return false
	}
	// The signals can arrive a little later. In short steps, because the time also passes while the process is stopped.
	for range 10 {
		select {
		case <-resumed:
			return true
		case <-time.After(interruptGrace / 10):
		}
	}
	return false
}

// openScreen returns the terminal of in for output, so that typed text never ends up in a file that the output of the
// process is redirected to.
func openScreen(in *os.File, out io.Writer) (*os.File, error) {
	terminal, err := in.Stat()
	if err != nil {
		return nil, err
	}
	outFile, _ := out.(*os.File)
	for _, f := range []*os.File{in, outFile, os.Stdout} {
		if f == nil {
			continue
		}
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFL, 0)
		if errno != 0 || flags&syscall.O_ACCMODE == syscall.O_RDONLY {
			continue
		}
		if info, err := f.Stat(); err == nil && os.SameFile(terminal, info) {
			return f, nil
		}
	}
	// This works only for the controlling terminal, which /dev/tty stands for.
	var group int32
	if err := ioctl(in, syscall.TIOCGPGRP, unsafe.Pointer(&group)); err != nil {
		return nil, err
	}
	// It stays open until the process ends, because an abandoned read can still use it.
	fd, err := syscall.Open("/dev/tty", syscall.O_WRONLY|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "/dev/tty"), nil
}

// screenWidth returns a function for the number of columns, or 0 if it is not known.
func screenWidth(in *os.File) func(exact bool) int {
	return func(bool) int {
		var size struct{ rows, columns, x, y uint16 }
		if ioctl(in, syscall.TIOCGWINSZ, unsafe.Pointer(&size)) != nil {
			return 0
		}
		return int(size.columns)
	}
}

func ioctl(f *os.File, request uintptr, result unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), request, uintptr(result)); errno != 0 {
		return errno
	}
	return nil
}

// discardInput makes reads return without a complete line, and with nothing after a pause of discardQuiet
// (stty counts in tenths of a second). The caller restores the settings.
//
// If the terminal was closed, stty fails or reads return nothing without that pause. stty alone is not enough:
// on macOS, it can still succeed. Ctrl+Z is already off where stty knows susp, see apply in openSttyText.
func discardInput(in *os.File, atLeast time.Duration) bool {
	if _, err := runStty(in, "-icanon", "-echo", "min", "0", "time", "1"); err != nil {
		return false
	}
	buf := make([]byte, 4096)
	defer clear(buf)
	for start := time.Now(); time.Since(start) < discardLimit; {
		reading := time.Now()
		if n, err := in.Read(buf); n > 0 {
			continue
		} else if err != nil && err != io.EOF || time.Since(reading) < discardQuiet/2 {
			return false
		}
		if time.Since(start) >= atLeast {
			return true
		}
	}
	return true
}

func disableEcho(in *os.File) (func(), error) {
	return disableEchoStty(in)
}
