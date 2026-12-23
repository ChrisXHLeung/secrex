//go:build windows

package ttyinput

import (
	"errors"
	"io"
	"os"
	"strconv"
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
	// With enableVirtualTerminalInput, arrow keys would arrive as text instead of being ignored.
	enableVirtualTerminalInput = 0x0200

	enableProcessedOutput = 0x0001
	enableWrapAtEOLOutput = 0x0002
	// With enableVirtualTerminalProcessing, the cursor would stay in the last column after a full row, so
	// the width of a character there could not be measured.
	enableVirtualTerminalProcessing = 0x0004
	disableNewlineAutoReturn        = 0x0008

	fileNameInfoClass = 2

	// consoleReadUnits is the most that one read of a console returns, in UTF-16 units.
	consoleReadUnits = 4096

	// The directions in the name of the pipe behind a Git Bash terminal.
	fromMaster = "-from-master"
	toMaster   = "-to-master"

	utf8CodePage = 65001
	// widthLifetime is how long the width of a Git Bash terminal is taken to be the same.
	widthLifetime = 3 * time.Second
)

// resumeSignals is empty, because Windows does not suspend processes.
var resumeSignals []os.Signal

var (
	kernel32                         = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode               = kernel32.NewProc("SetConsoleMode")
	procGetFileInformationByHandleEx = kernel32.NewProc("GetFileInformationByHandleEx")
	procGetConsoleScreenBufferInfo   = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procSetConsoleCursorPosition     = kernel32.NewProc("SetConsoleCursorPosition")
	procGetNumberOfConsoleInputs     = kernel32.NewProc("GetNumberOfConsoleInputEvents")
	procFlushConsoleInputBuffer      = kernel32.NewProc("FlushConsoleInputBuffer")
	procPeekNamedPipe                = kernel32.NewProc("PeekNamedPipe")
	procGetConsoleCP                 = kernel32.NewProc("GetConsoleCP")
	procSetConsoleCP                 = kernel32.NewProc("SetConsoleCP")
	procGetConsoleOutputCP           = kernel32.NewProc("GetConsoleOutputCP")
	procSetConsoleOutputCP           = kernel32.NewProc("SetConsoleOutputCP")
)

func isConsole(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}

// msysTerminal recognizes the named pipe behind an MSYS2/Cygwin pty, for example
// \msys-dd50a72ab4668b33-pty0-from-master for input and ...-to-master for output. It returns the part of the name
// before the direction, and nothing for other files.
func msysTerminal(f *os.File, direction string) string {
	handle := syscall.Handle(f.Fd())
	if t, err := syscall.GetFileType(handle); err != nil || t != syscall.FILE_TYPE_PIPE {
		return ""
	}
	if procGetFileInformationByHandleEx.Find() != nil {
		return ""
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
		return ""
	}
	chars := int(info.length / 2)
	if chars > len(info.name) {
		return ""
	}
	name := string(utf16.Decode(info.name[:chars]))
	terminal, _, found := strings.Cut(name, direction)
	if !found || !strings.HasPrefix(name, `\msys-`) && !strings.HasPrefix(name, `\cygwin-`) || !strings.Contains(name, "-pty") {
		return ""
	}
	return terminal
}

func isTerminal(f *os.File) bool {
	return isConsole(f) || msysTerminal(f, fromMaster) != ""
}

func isInteractive(f *os.File) bool {
	return isTerminal(f) || msysTerminal(f, toMaster) != ""
}

// canSuspend: Windows does not suspend processes, and Git Bash passes Ctrl+Z on like any other key.
const canSuspend = false

func suspend(<-chan os.Signal) bool {
	return false
}

// openScreen returns the output that goes to the Git Bash terminal of in.
func openScreen(in *os.File, out io.Writer) (*os.File, error) {
	terminal := msysTerminal(in, fromMaster)
	outFile, _ := out.(*os.File)
	for _, f := range []*os.File{outFile, os.Stdout} {
		if f != nil && terminal != "" && msysTerminal(f, toMaster) == terminal {
			return f, nil
		}
	}
	return nil, ErrNoTextInput
}

// screenWidth returns a function for the number of columns of a Git Bash terminal, or 0 if it is not known. Only stty
// knows it, and starting that is slow, so it is asked only for an exact width, and not again for a while.
func screenWidth(in *os.File) func(exact bool) int {
	width := 0
	var asked time.Time
	return func(exact bool) int {
		if exact && (asked.IsZero() || time.Since(asked) > widthLifetime) {
			// Ctrl+C can end stty before it has answered. The last width is then still the best guess.
			if output, err := runStty(in, "size"); err == nil {
				if fields := strings.Fields(output); len(fields) == 2 {
					width, _ = strconv.Atoi(fields[1])
				}
			}
			asked = time.Now()
		}
		return width
	}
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

func openTextTerminal(in *os.File, out io.Writer, maxBytes int) (*textTerminal, error) {
	handle := syscall.Handle(in.Fd())
	var saved uint32
	if syscall.GetConsoleMode(handle, &saved) != nil {
		return openMsysText(in, out, maxBytes)
	}
	for _, proc := range []*syscall.LazyProc{
		procGetConsoleScreenBufferInfo, procSetConsoleCursorPosition,
		procGetNumberOfConsoleInputs, procFlushConsoleInputBuffer,
	} {
		if err := proc.Find(); err != nil {
			return nil, err
		}
	}
	// Typed text is echoed to the screen even if the output of the process is redirected. The handle stays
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
	var savedScreen uint32
	if err := syscall.GetConsoleMode(screen, &savedScreen); err != nil {
		return nil, err
	}
	mode := saved&^(enableLineInput|enableEchoInput|enableVirtualTerminalInput) | enableProcessedInput
	screenMode := savedScreen&^(enableVirtualTerminalProcessing|disableNewlineAutoReturn) |
		enableProcessedOutput | enableWrapAtEOLOutput
	apply := func() error {
		if err := setConsoleMode(handle, mode); err != nil {
			return err
		}
		return setConsoleMode(screen, screenMode)
	}
	restore := func() error {
		return errors.Join(setConsoleMode(handle, saved), setConsoleMode(screen, savedScreen))
	}
	if err := apply(); err != nil {
		_ = restore()
		return nil, err
	}
	c := &console{
		in:       handle,
		screen:   screen,
		maxBytes: maxBytes,
		buf:      make([]uint16, consoleReadUnits),
		line:     make([]typedChar, 0, maxBytes+1),
	}
	return &textTerminal{
		apply:   apply,
		restore: restore,
		read:    c.read,
		screen:  out,
		show:    func() {}, // never needed without resumeSignals
		close:   func() {},
		discard: c.discard,
	}, nil
}

// openMsysText sets up a Git Bash terminal. Git Bash converts the text for native programs to and from the code pages
// of a hidden console, so these must be UTF-8. They usually are, unless a program has changed them.
func openMsysText(in *os.File, out io.Writer, maxBytes int) (*textTerminal, error) {
	pages := []struct {
		get, set *syscall.LazyProc
		saved    uintptr
	}{{get: procGetConsoleCP, set: procSetConsoleCP}, {get: procGetConsoleOutputCP, set: procSetConsoleOutputCP}}
	for i := range pages {
		p := &pages[i]
		if p.get.Find() == nil && p.set.Find() == nil {
			p.saved, _, _ = p.get.Call() // 0 without a console
		}
	}
	setPages := func(restore bool) {
		for _, p := range pages {
			if p.saved == 0 || p.saved == utf8CodePage {
				continue
			}
			page := uintptr(utf8CodePage)
			if restore {
				page = p.saved
			}
			_, _, _ = p.set.Call(page)
		}
	}
	setPages(false)
	t, err := openSttyText(in, out, maxBytes)
	if err != nil {
		setPages(true)
		return nil, err
	}
	restoreSettings := t.restore
	t.restore = func() error {
		setPages(true)
		return restoreSettings()
	}
	return t, nil
}

// console reads single keys from a Windows console and echoes them. Its line can be edited only at the end,
// as in other terminals. The line editor of the console is not used, because it erases or overwrites text
// after the cursor when Ctrl+D is pressed.
type console struct {
	in       syscall.Handle
	screen   syscall.Handle
	maxBytes int
	buf      []uint16
	rest     []uint16 // the part of buf that is not processed yet
	afterCR  bool     // the last character was a carriage return
	// line is the unfinished line. Once it is longer than maxBytes, it no longer changes, so that the text
	// is refused.
	line []typedChar
	size int // the length of line in UTF-8
}

type typedChar struct {
	char  rune
	cells int // how far the cursor moved when char was echoed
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

// read returns only entire lines, because Backspace still works after the first Ctrl+D.
func (c *console) read() (piece, error) {
	pressed := false // Ctrl+D was the last key
	for {
		if c.afterCR && len(c.rest) > 0 {
			c.afterCR = false
			if c.rest[0] == '\n' {
				c.take(1)
			}
		}
		n := 0
		for n < len(c.rest) && !isEditingKey(c.rest[n]) {
			n++
		}
		all := n == len(c.rest)
		if all && n > 0 && c.rest[n-1] >= 0xd800 && c.rest[n-1] < 0xdc00 {
			n-- // the other half of the surrogate pair comes with the next read
		}
		if n > 0 {
			pressed = false
			// The width matters only if the characters can still be deleted.
			c.add(utf16.Decode(c.rest[:n]), all || c.rest[n] == endKey || isBackspace(c.rest[n]))
			c.take(n)
		}
		if all {
			if err := c.fill(); err != nil {
				return piece{}, err
			}
			continue
		}

		key := c.rest[0]
		c.take(1)
		switch {
		case isBackspace(key):
			pressed = false
			c.deleteLast()
		case key == endKey:
			if len(c.line) == 0 || pressed {
				return piece{text: c.text(), end: textEnd}, nil
			}
			pressed = true
		default:
			c.afterCR = key == '\r'
			c.write([]rune("\r\n"))
			p := piece{text: c.text(), end: lineEnd}
			c.reset()
			return p, nil
		}
	}
}

func isEditingKey(u uint16) bool {
	return u == '\r' || u == '\n' || u == endKey || isBackspace(u)
}

// isBackspace also accepts the character of Ctrl+Backspace.
func isBackspace(u uint16) bool {
	return u == '\b' || u == 0x7f
}

// fill waits for input and adds it to rest.
func (c *console) fill() error {
	kept := copy(c.buf, c.rest)
	c.rest = c.buf[:kept]
	var n uint32
	if err := syscall.ReadConsole(c.in, &c.buf[kept], uint32(len(c.buf)-kept), &n, nil); err != nil {
		return err
	}
	if n == 0 { // Ctrl+Break
		return io.EOF
	}
	c.rest = c.buf[:kept+int(n)]
	return nil
}

// take removes n processed units from rest.
func (c *console) take(n int) {
	clear(c.rest[:n])
	c.rest = c.rest[n:]
}

func (c *console) text() []byte {
	text := make([]byte, 0, c.size)
	for _, t := range c.line {
		text = utf8.AppendRune(text, t.char)
	}
	return text
}

func (c *console) reset() {
	clear(c.line)
	c.line = c.line[:0]
	c.size = 0
}

// add appends characters to the line and echoes them.
func (c *console) add(chars []rune, measure bool) {
	start := len(c.line)
	for _, char := range chars {
		if c.size > c.maxBytes {
			break
		}
		c.line = append(c.line, typedChar{char: char})
		c.size += utf8.RuneLen(char)
	}
	clear(chars)
	c.echo(c.line[start:], measure)
}

// echo writes characters to the screen, control characters as ^X. The console decides how wide a character
// is, so with measure, the cursor is compared before and after each one that is not ASCII.
func (c *console) echo(typed []typedChar, measure bool) {
	shown := make([]rune, 0, 2*len(typed)) // not written yet
	defer func() { clear(shown[:cap(shown)]) }()
	for i := range typed {
		t := &typed[i]
		switch {
		case t.char < 0x20 && t.char != '\t':
			shown = append(shown, '^', t.char^0x40)
			t.cells = 2
		case !measure || t.char >= 0x20 && t.char < 0x7f:
			shown = append(shown, t.char)
			t.cells = 1
		default:
			c.write(shown)
			shown = shown[:0]
			before, known := c.screenInfo()
			c.write([]rune{t.char})
			if after, ok := c.screenInfo(); ok && known {
				t.cells = cellsBetween(before, after)
			}
		}
	}
	c.write(shown)
}

// cellsBetween returns how many cells the cursor moved forward while one character was written.
func cellsBetween(before, after screenBufferInfo) int {
	cells := after.position() - before.position()
	if cells < 0 && before.cursor.y == before.size.y-1 {
		cells += int(after.size.x) // in the last row, a line break moves the text up instead of the cursor down
	}
	return max(cells, 0)
}

// position counts the cells before the cursor.
func (i screenBufferInfo) position() int {
	return int(i.cursor.y)*int(i.size.x) + int(i.cursor.x)
}

// deleteLast deletes the last character of the line, but never a line break.
func (c *console) deleteLast() {
	if len(c.line) == 0 || c.size > c.maxBytes {
		return
	}
	last := &c.line[len(c.line)-1]
	cells := last.cells
	c.size -= utf8.RuneLen(last.char)
	*last = typedChar{}
	c.line = c.line[:len(c.line)-1]

	info, ok := c.screenInfo()
	if !ok {
		return
	}
	end := info.position()
	start := max(end-cells, 0) // the start of a long line can have left the screen buffer
	width := int(info.size.x)
	cursor := coord{x: int16(start % width), y: int16(start / width)}
	if c.moveCursor(cursor) {
		c.write([]rune(strings.Repeat(" ", end-start)))
		c.moveCursor(cursor)
	}
}

func (c *console) screenInfo() (info screenBufferInfo, ok bool) {
	r, _, _ := procGetConsoleScreenBufferInfo.Call(uintptr(c.screen), uintptr(unsafe.Pointer(&info)))
	return info, r != 0
}

func (c *console) moveCursor(to coord) bool {
	// COORD is passed by value.
	r, _, _ := procSetConsoleCursorPosition.Call(uintptr(c.screen), uintptr(uint32(uint16(to.x))|uint32(uint16(to.y))<<16))
	return r != 0
}

func (c *console) write(text []rune) {
	units := utf16.Encode(text)
	defer clear(units)
	for rest := units; len(rest) > 0; {
		var n uint32
		if syscall.WriteConsole(c.screen, &rest[0], uint32(min(len(rest), 8000)), &n, nil) != nil || n == 0 {
			return
		}
		rest = rest[n:]
	}
}

func (c *console) discard(atLeast time.Duration) bool {
	c.take(len(c.rest))
	c.reset()
	for start := time.Now(); time.Since(start) < discardLimit; {
		_, _, _ = procFlushConsoleInputBuffer.Call(uintptr(c.in))
		time.Sleep(discardQuiet)
		var n uint32
		if ok, _, _ := procGetNumberOfConsoleInputs.Call(uintptr(c.in), uintptr(unsafe.Pointer(&n))); ok == 0 {
			return false
		}
		if n == 0 && time.Since(start) >= atLeast {
			return true
		}
	}
	return true
}

// discardInput empties the pipe behind a Git Bash terminal. A read would wait if it is empty. The pipe breaks
// when the terminal is closed.
func discardInput(in *os.File, atLeast time.Duration) bool {
	if procPeekNamedPipe.Find() != nil {
		return false
	}
	buf := make([]byte, 4096)
	defer clear(buf)
	quiet := false
	for start := time.Now(); time.Since(start) < discardLimit; {
		var available uint32
		ok, _, _ := procPeekNamedPipe.Call(in.Fd(), 0, 0, 0, uintptr(unsafe.Pointer(&available)), 0)
		if ok == 0 {
			return false
		}
		if available == 0 && quiet && time.Since(start) >= atLeast {
			return true
		}
		quiet = available == 0
		if quiet {
			time.Sleep(discardQuiet)
		} else if _, err := in.Read(buf); err != nil {
			return false
		}
	}
	return true
}
