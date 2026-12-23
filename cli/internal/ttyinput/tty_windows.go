//go:build windows

package ttyinput

import (
	"io"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

const (
	enableProcessedInput = 0x0001
	enableLineInput      = 0x0002
	enableEchoInput      = 0x0004
	// With enableVirtualTerminalInput, arrow keys would arrive as text instead of moving the cursor.
	enableVirtualTerminalInput = 0x0200

	fileNameInfoClass = 2

	errorOperationAborted = syscall.Errno(995)

	// newLineEditorBuild is the first Windows build whose console has the rewritten line editor.
	newLineEditorBuild = 26100
)

// resumeSignals is empty, because Windows does not suspend processes.
var resumeSignals []os.Signal

var (
	kernel32                         = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode               = kernel32.NewProc("SetConsoleMode")
	procGetFileInformationByHandleEx = kernel32.NewProc("GetFileInformationByHandleEx")
	procReadConsole                  = kernel32.NewProc("ReadConsoleW")
	procReadConsoleOutputCharacter   = kernel32.NewProc("ReadConsoleOutputCharacterW")
	procGetConsoleScreenBufferInfo   = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procGetNumberOfConsoleInputs     = kernel32.NewProc("GetNumberOfConsoleInputEvents")
	procFlushConsoleInputBuffer      = kernel32.NewProc("FlushConsoleInputBuffer")
	procPeekNamedPipe                = kernel32.NewProc("PeekNamedPipe")
	procRtlGetNtVersionNumbers       = syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetNtVersionNumbers")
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
// it accepts no more than fits in the buffer of the read, which is textReadBytes. A console counts UTF-16
// units, Git Bash counts bytes.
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

func openTextTerminal(in *os.File, out io.Writer) (*textTerminal, error) {
	handle := syscall.Handle(in.Fd())
	var saved uint32
	if syscall.GetConsoleMode(handle, &saved) != nil {
		return openSttyText(in, out)
	}
	for _, proc := range []*syscall.LazyProc{
		procReadConsole, procReadConsoleOutputCharacter, procGetConsoleScreenBufferInfo,
		procGetNumberOfConsoleInputs, procFlushConsoleInputBuffer,
	} {
		if err := proc.Find(); err != nil {
			return nil, err
		}
	}
	// The console echoes to the screen even if the output of the process is redirected. The handle stays
	// open until the process ends, because an abandoned read can still use it.
	name, err := syscall.UTF16PtrFromString("CONOUT$")
	if err != nil {
		return nil, err
	}
	screen, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	mode := saved&^enableVirtualTerminalInput | enableProcessedInput | enableLineInput | enableEchoInput
	apply := func() error { return setConsoleMode(handle, mode) }
	if err := apply(); err != nil {
		return nil, err
	}
	c := &console{in: handle, screen: screen, newEditor: hasNewLineEditor(), buf: make([]uint16, textReadBytes)}
	return &textTerminal{
		apply:   apply,
		restore: func() { _ = setConsoleMode(handle, saved) },
		read:    c.read,
		show:    func(text []byte) { c.show(utf16.Encode([]rune(string(text)))) },
		discard: c.discard,
	}, nil
}

func hasNewLineEditor() bool {
	if procRtlGetNtVersionNumbers.Find() != nil {
		return false
	}
	var major, minor, build uint32
	_, _, _ = procRtlGetNtVersionNumbers.Call(
		uintptr(unsafe.Pointer(&major)), uintptr(unsafe.Pointer(&minor)), uintptr(unsafe.Pointer(&build)))
	return build&0xffff >= newLineEditorBuild // the high bits hold the kind of build
}

// console reads text from a Windows console, whose own line editor stays in use.
type console struct {
	in        syscall.Handle
	screen    syscall.Handle
	newEditor bool
	buf       []uint16
}

// readConsoleControl is CONSOLE_READCONSOLE_CONTROL.
type readConsoleControl struct {
	length          uint32
	initialChars    uint32
	ctrlWakeupMask  uint32
	controlKeyState uint32
}

type coord struct {
	x, y int16
}

// screenBufferInfo is CONSOLE_SCREEN_BUFFER_INFO.
type screenBufferInfo struct {
	size       coord
	cursor     coord
	attributes uint16
	window     [4]int16
	maxWindow  coord
}

// read returns a line, or the text around the cursor when Ctrl+D is pressed. If possible, line can still be
// edited.
func (c *console) read(line []byte) (piece, error) {
	defer clear(c.buf)
	limit := maxTypedLine()
	initial := 0
	if units := utf16.Encode([]rune(string(line))); len(units) < limit && c.canEdit(line) {
		initial = copy(c.buf, units)
	}
	p := piece{end: '\n', whole: initial > 0}
	for {
		control := readConsoleControl{initialChars: uint32(initial), ctrlWakeupMask: 1 << endKey}
		control.length = uint32(unsafe.Sizeof(control))
		var n uint32
		ok, _, err := procReadConsole.Call(
			uintptr(c.in),
			uintptr(unsafe.Pointer(&c.buf[0])),
			uintptr(len(c.buf)),
			uintptr(unsafe.Pointer(&n)),
			uintptr(unsafe.Pointer(&control)),
		)
		if ok == 0 {
			return piece{}, err
		}
		if n == 0 {
			if err == errorOperationAborted { // Ctrl+C or Ctrl+Break
				return piece{}, ErrCanceled
			}
			return piece{}, io.EOF
		}
		units := c.buf[:n]
		if len(units) >= limit {
			p.cut = true
		}
		for i, u := range units {
			if u == endKey {
				p.end = endKey
				before, after := units[:i], units[i+1:]
				if len(after) > 0 {
					after, p.lost = c.afterCursor(after)
					// Move the cursor to the end of the line, and show again what the console has erased.
					c.show(after)
				}
				units = append(append(make([]uint16, 0, len(units)), before...), after...)
				if paired := dropUnpaired(units); len(paired) < len(units) {
					units, p.lost = paired, true
				}
				p.text = []byte(string(utf16.Decode(units)))
				clear(units)
				return p, nil
			}
		}
		if units[len(units)-1] == '\n' {
			p.text = []byte(string(utf16.Decode(units[:len(units)-1])))
			return p, nil
		}
		// The line is longer than the buffer. The next read returns the rest.
		p.cut = true
		initial = 0
	}
}

// canEdit reports whether a line that is already on the screen can be handed back to the line editor. The
// old one counts one column per character, so it would redraw other lines in the wrong place.
func (c *console) canEdit(line []byte) bool {
	if c.newEditor {
		return true
	}
	for _, b := range line {
		if b < 0x20 || b > 0x7e {
			return false
		}
	}
	return true
}

// afterCursor returns the text from the cursor on, given what the console returned after the Ctrl+D
// character.
//
// Newer consoles insert that character and erase the text after it from the screen. Older ones, before the
// line editor was rewritten in Windows Terminal 1.19, write it over the character at the cursor and return
// one meaningless character at the end instead, but leave the screen alone. The overwritten character is
// then read from the screen. lost means that this was not possible.
func (c *console) afterCursor(after []uint16) (text []uint16, lost bool) {
	var info screenBufferInfo
	ok, _, _ := procGetConsoleScreenBufferInfo.Call(uintptr(c.screen), uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return after, true
	}
	count := len(after) + 1
	cells := make([]uint16, 2*count) // a cell can hold a surrogate pair
	defer clear(cells)
	var n uint32
	ok, _, _ = procReadConsoleOutputCharacter.Call(
		uintptr(c.screen),
		uintptr(unsafe.Pointer(&cells[0])),
		uintptr(count),
		uintptr(uint32(uint16(info.cursor.x))|uint32(uint16(info.cursor.y))<<16),
		uintptr(unsafe.Pointer(&n)),
	)
	if ok == 0 {
		return after, true
	}
	erased := true
	for _, u := range cells {
		if u != 0 && u != ' ' {
			erased = false
			break
		}
	}
	if erased {
		return after, false
	}

	overwritten, next := cells[0], cells[1]
	switch {
	case overwritten == ' ' && info.cursor.x == info.size.x-1 && next != ' ' && next != after[0]:
		overwritten = next // a wide character that did not fit at the end of the row
	case overwritten == ' ' && next == ' ' && after[0] != ' ' && after[0] != '\t':
		overwritten = '\t'
	case overwritten == '^' && next >= '@' && next <= '_' && next != after[0]:
		overwritten = next - '@' // a control character, shown as ^X
	}
	kept := after[:len(after)-1]
	if overwritten == utf8.RuneError {
		return kept, true
	}
	return append([]uint16{overwritten}, kept...), false
}

// dropUnpaired removes halves of surrogate pairs.
func dropUnpaired(units []uint16) []uint16 {
	paired := make([]uint16, 0, len(units))
	for i := 0; i < len(units); i++ {
		switch {
		case !utf16.IsSurrogate(rune(units[i])):
			paired = append(paired, units[i])
		case i+1 < len(units) && utf16.DecodeRune(rune(units[i]), rune(units[i+1])) != utf8.RuneError:
			paired = append(paired, units[i], units[i+1])
			i++
		}
	}
	return paired
}

func (c *console) show(text []uint16) {
	shown := utf16.Encode([]rune(string(echoed([]byte(string(utf16.Decode(text)))))))
	defer clear(shown)
	for rest := shown; len(rest) > 0; {
		var n uint32
		if syscall.WriteConsole(c.screen, &rest[0], uint32(min(len(rest), 8000)), &n, nil) != nil || n == 0 {
			return
		}
		rest = rest[n:]
	}
}

func (c *console) discard() {
	for start := time.Now(); time.Since(start) < discardLimit; {
		_, _, _ = procFlushConsoleInputBuffer.Call(uintptr(c.in))
		time.Sleep(discardQuiet)
		var n uint32
		if ok, _, _ := procGetNumberOfConsoleInputs.Call(uintptr(c.in), uintptr(unsafe.Pointer(&n))); ok == 0 || n == 0 {
			return
		}
	}
}

// discardInput empties the pipe behind a Git Bash terminal. A read would wait if it is empty.
func discardInput(in *os.File) {
	if procPeekNamedPipe.Find() != nil {
		return
	}
	buf := make([]byte, 4096)
	defer clear(buf)
	quiet := false
	for start := time.Now(); time.Since(start) < discardLimit; {
		var available uint32
		ok, _, _ := procPeekNamedPipe.Call(in.Fd(), 0, 0, 0, uintptr(unsafe.Pointer(&available)), 0)
		if ok == 0 || available == 0 && quiet {
			return
		}
		quiet = available == 0
		if quiet {
			time.Sleep(discardQuiet)
		} else if _, err := in.Read(buf); err != nil {
			return
		}
	}
}
