//go:build windows

package ttyinput

import (
	"os"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	enableProcessedInput = 0x0001
	enableLineInput      = 0x0002
	enableEchoInput      = 0x0004

	fileNameInfoClass = 2
)

var (
	kernel32                         = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode               = kernel32.NewProc("SetConsoleMode")
	procGetFileInformationByHandleEx = kernel32.NewProc("GetFileInformationByHandleEx")
)

func isConsole(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}

// isMsysTerminal recognizes the named pipe behind an MSYS2/Cygwin pty, for example
// \msys-dd50a72ab4668b33-pty0-from-master for input and ...-to-master for output.
func isMsysTerminal(f *os.File, direction string) bool {
	handle := syscall.Handle(f.Fd())
	if t, err := syscall.GetFileType(handle); err != nil || t != syscall.FILE_TYPE_PIPE {
		return false
	}
	if procGetFileInformationByHandleEx.Find() != nil {
		return false
	}
	// FILE_NAME_INFO; length is in bytes.
	var info struct {
		length uint32
		name   [syscall.MAX_PATH]uint16
	}
	ok, _, _ := procGetFileInformationByHandleEx.Call(
		uintptr(handle),
		fileNameInfoClass,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ok == 0 {
		return false
	}
	chars := int(info.length / 2)
	if chars > len(info.name) {
		return false
	}
	name := string(utf16.Decode(info.name[:chars]))
	return (strings.HasPrefix(name, `\msys-`) || strings.HasPrefix(name, `\cygwin-`)) &&
		strings.Contains(name, "-pty") && strings.Contains(name, direction)
}

func isTerminal(f *os.File) bool {
	return isConsole(f) || isMsysTerminal(f, "-from-master")
}

func isInteractive(f *os.File) bool {
	return isTerminal(f) || isMsysTerminal(f, "-to-master")
}

// maxTypedLine is the line length from which the console may have dropped characters without notice:
// it accepts no more than fits in the buffer of the read, which is textReadBytes.
func maxTypedLine() int {
	return textReadBytes - 10
}

func setConsoleMode(handle syscall.Handle, mode uint32) error {
	if err := procSetConsoleMode.Find(); err != nil {
		return err
	}
	if ok, _, err := procSetConsoleMode.Call(uintptr(handle), uintptr(mode)); ok == 0 {
		return err
	}
	return nil
}

func disableEcho(in *os.File) (func(), error) {
	handle := syscall.Handle(in.Fd())
	var saved uint32
	if syscall.GetConsoleMode(handle, &saved) != nil {
		return disableEchoStty(in)
	}
	restore := func() { _ = setConsoleMode(handle, saved) }
	hidden := saved&^enableEchoInput | enableProcessedInput | enableLineInput
	if err := setConsoleMode(handle, hidden); err != nil {
		return nil, err
	}
	var now uint32
	if err := syscall.GetConsoleMode(handle, &now); err != nil || now&enableEchoInput != 0 {
		restore()
		return nil, ErrNoHiddenInput
	}
	return restore, nil
}
