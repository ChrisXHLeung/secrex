package ttyinput

import (
	"bytes"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	escapeKey  = 0x1b
	suspendKey = 0x1a // Ctrl+Z
	lineKey    = 0x15 // Ctrl+U
	wordKey    = 0x17 // Ctrl+W

	// screenBytes is enough for what is usually written to the screen at once.
	screenBytes = 32 << 10
	// sequenceGap is the longest pause inside the escape sequence of a single key.
	sequenceGap = 100 * time.Millisecond
	// narrowest is a width that no terminal is expected to be below. Shorter lines never wrap.
	narrowest = 20
	// closedReads is how many reads in a row have to return nothing at once until the terminal counts as closed.
	closedReads = 10
)

// The part of an escape sequence that has arrived.
type escapeState int

const (
	noEscape      escapeState = iota
	escapeOnly                // ESC
	escapeBracket             // ESC [
	escapeCSI                 // ESC [ and parameters
	escapeSS3                 // ESC O and parameters
	escapeOneKey              // exactly one more character, as in ESC [ [ A for F1 on a Linux console
)

// openSttyText sets a terminal up with the system stty, which also understands Git Bash terminals. The terminal then
// passes every key on at once and shows nothing, because terminals erase only half of a wide character. An editor
// shows what is typed.
func openSttyText(in *os.File, out io.Writer, options inputOptions) (*textTerminal, error) {
	screen, err := openScreen(in, out)
	if err != nil {
		return nil, err
	}
	output, err := runStty(in, "-g")
	saved := strings.TrimSpace(output)
	if err != nil || saved == "" {
		return nil, ErrNoTextInput
	}
	// Where Esc has a function, a read returns nothing after sequenceGap without input (stty counts in tenths of a
	// second). Otherwise, it waits.
	timed := options.esc && timedReads
	least, pause := "1", "0"
	if timed {
		least, pause = "0", "1"
	}
	apply := func() error {
		// Line breaks must arrive as they are, because a pasted CRLF is only one.
		if _, err := runStty(in, "-icanon", "-echo", "isig", "min", least, "time", pause, "-icrnl", "-inlcr", "-igncr"); err != nil {
			return err
		}
		// Not every stty knows these, and typing works without them. Without quit, Ctrl+\ would end the process and
		// leave a shell that shows nothing. The others would take keys away or change characters. The editor handles
		// Ctrl+Z, so that the shell gets its settings back first.
		optional := [][]string{{"quit", "undef"}, {"susp", "undef"}, {"-iexten"}, {"-ixon"}, {"-istrip"}}
		var all []string
		for _, setting := range optional {
			all = append(all, setting...)
		}
		if _, err := runStty(in, all...); err != nil {
			for _, setting := range optional {
				_, _ = runStty(in, setting...)
			}
		}
		if options.hidden && !echoIsOff(in) {
			return ErrNoHiddenInput
		}
		return nil
	}
	restore := func() error {
		_, err := runStty(in, saved)
		if err != nil {
			// Another Ctrl+C can end stty before it has done its work.
			_, err = runStty(in, saved)
		}
		return err
	}
	if err := apply(); err != nil {
		_ = restore()
		return nil, err
	}
	width := screenWidth(in)
	if os.Getenv("TERM") == "dumb" {
		width = func(bool) int { return 0 } // the cursor cannot be moved to another row
	}
	size := textReadBytes
	if options.single {
		size = utf8.UTFMax
	}
	e := &editor{
		in:       in,
		screen:   screen,
		width:    width,
		maxBytes: options.maxBytes,
		single:   options.single,
		hidden:   options.hidden,
		esc:      options.esc,
		timed:    timed,
		buf:      make([]byte, size),
		line:     make([]byte, 0, len(options.prompt)+options.maxBytes+utf8.UTFMax),
		at:       drawing{out: make([]byte, 0, screenBytes)},
	}
	e.at.width = width(true)
	e.startAfter(options.prompt)
	return &textTerminal{
		apply:   apply,
		restore: restore,
		read:    e.read,
		screen:  screen,
		show:    e.show,
		close:   e.close,
		discard: func(atLeast time.Duration) bool { return discardInput(in, atLeast) },
	}, nil
}

// editor reads single keys and shows the line. The line can be edited only at the end, as in a Windows console.
type editor struct {
	in     *os.File
	screen *os.File
	// width returns the current width of the screen, or 0 if it is not known. Where asking takes time, it does that
	// only if the exact width matters.
	width    func(exact bool) int
	maxBytes int
	single   bool // for a single line, only as much is read as belongs to it
	hidden   bool // only the prompt is shown
	esc      bool // Esc alone fails with ErrBack
	timed    bool // a read returns nothing after sequenceGap without input
	closed   atomic.Bool

	mu      sync.Mutex // held except while waiting for input
	buf     []byte
	rest    []byte // the part of buf that is not processed yet
	afterCR bool   // the last character was a carriage return
	pressed bool   // Ctrl+D was the last key
	escape  escapeState
	arrived time.Time // when the last input arrived
	empty   int       // how many reads in a row returned nothing at once

	// line is the unfinished line. Once it is longer than maxBytes, it no longer changes, so that the text is refused.
	line    []byte
	symbols []int // where each symbol starts in line, see joins
	// The first symbols of a single line are the prompt. They are never deleted or returned.
	promptSymbols int
	promptBytes   int

	// at is the cursor after the first drawn symbols, and the output that is not written yet. The first kept of them
	// are still the same in line.
	at    drawing
	drawn int
	kept  int
	row   []byte // for redraw
}

// read returns only entire lines, because Backspace still works after the first Ctrl+D.
func (e *editor) read() (piece, error) {
	e.mu.Lock()
	defer func() {
		if e.closed.Load() {
			e.wipe()
		}
		e.mu.Unlock()
	}()
	for {
		for utf8.FullRune(e.rest) {
			p := e.key()
			if p.end == unfinished {
				continue
			}
			if p.end != lineEnd || e.single {
				if err := e.flush(); err != nil {
					clear(p.text)
					return piece{}, err
				}
			}
			return p, nil
		}
		// The rest of a character that is split between two reads comes with the next one.
		e.draw()
		if err := e.flush(); err != nil {
			return piece{}, err
		}
		if err := e.fill(); err != nil {
			return piece{}, err
		}
	}
}

// fill waits for input and adds it to rest.
func (e *editor) fill() error {
	kept := copy(e.buf, e.rest)
	clear(e.buf[kept:])
	e.rest = e.buf[:kept]
	free := e.buf[kept:]
	if e.single {
		free = free[:1]
	}
	afterEsc := e.esc && e.escape == escapeOnly && kept == 0
	e.mu.Unlock()
	started := time.Now()
	alone := afterEsc && !e.timed && !keyGoesOn(e.in)
	n, err := 0, error(nil)
	if !alone {
		n, err = e.in.Read(free)
	}
	e.mu.Lock()
	if e.closed.Load() {
		return io.EOF
	}
	if alone {
		return ErrBack
	}
	if n == 0 && e.timed && (err == nil || err == io.EOF) {
		// Nothing was typed in time. Only a closed terminal returns nothing again and again without waiting.
		if time.Since(started) >= sequenceGap/2 {
			e.empty = 0
			if afterEsc {
				return ErrBack
			}
			return nil
		}
		if e.empty++; e.empty < closedReads {
			return nil
		}
		return io.EOF
	}
	e.empty = 0
	if n == 0 {
		if err == nil {
			err = io.EOF
		}
		return err
	}
	e.rest = e.buf[:kept+n]
	now := time.Now()
	if now.Sub(e.arrived) > sequenceGap {
		e.escape = noEscape // the user pressed Esc, and types on
	}
	e.arrived = now
	return nil
}

// key processes the next character of rest. The end of the piece is unfinished if the line goes on.
func (e *editor) key() piece {
	char, size := utf8.DecodeRune(e.rest)
	raw := e.rest[:size]
	defer func() {
		clear(raw)
		e.rest = e.rest[size:]
	}()
	afterCR, pressed := e.afterCR, e.pressed
	e.afterCR, e.pressed = false, false
	if afterCR && char == '\n' || e.inSequence(char) {
		return piece{}
	}
	switch char {
	case '\r', '\n':
		e.afterCR = char == '\r'
		return e.finish(lineEnd)
	case endKey:
		empty := len(e.symbols) == e.promptSymbols
		switch {
		case empty || pressed || e.single && e.hidden:
			return e.finish(textEnd)
		case !e.single:
			e.pressed = true
		}
	case suspendKey:
		if canSuspend {
			e.draw()
			return piece{end: suspended}
		}
	case '\b', 0x7f:
		e.delete(len(e.symbols) - 1)
	case lineKey:
		e.delete(e.promptSymbols)
	case wordKey:
		n := len(e.symbols)
		for n > e.promptSymbols && e.isSpace(n-1) {
			n--
		}
		for n > e.promptSymbols && !e.isSpace(n-1) {
			n--
		}
		e.delete(n)
	default:
		e.add(char, raw)
	}
	return piece{}
}

// inSequence reports whether char belongs to the escape sequence of a key without a function here, such as an arrow
// key. A character that cannot belong to one ends it and is processed as usual.
func (e *editor) inSequence(char rune) bool {
	state := e.escape
	e.escape = noEscape
	switch {
	case char == escapeKey:
		e.escape = escapeOnly
		return true
	case state == escapeOnly && char == '[':
		e.escape = escapeBracket
		return true
	case state == escapeOnly && char == 'O':
		e.escape = escapeSS3
		return true
	case state == escapeBracket && char == '[':
		e.escape = escapeOneKey
		return true
	case (state == escapeBracket || state == escapeCSI) && char >= 0x20 && char < 0x40:
		e.escape = escapeCSI
		return true
	case state == escapeSS3 && char >= '0' && char <= '9':
		e.escape = escapeSS3
		return true
	}
	return (state == escapeBracket || state == escapeCSI || state == escapeSS3) && char >= 0x40 && char < 0x7f ||
		state == escapeOneKey && char > 0x20 && char < 0x7f
}

func (e *editor) finish(end pieceEnd) piece {
	e.draw()
	if end == lineEnd {
		e.at.write([]byte("\r\n"))
	}
	p := piece{text: bytes.Clone(e.line[e.promptBytes:]), end: end}
	e.reset()
	return p
}

// reset starts an empty line at the cursor, which is in the first column.
func (e *editor) reset() {
	clear(e.line)
	e.line = e.line[:0]
	e.symbols = e.symbols[:0]
	e.promptSymbols, e.promptBytes = 0, 0
	e.restart()
}

// startAfter starts the line after the prompt, which the caller prints in the first column.
func (e *editor) startAfter(prompt string) {
	for _, char := range prompt {
		e.add(char, utf8.AppendRune(nil, char))
	}
	e.promptSymbols, e.promptBytes = len(e.symbols), len(e.line)
	d := e.layout(e.promptSymbols, e.at.width)
	e.at.row, e.at.col, e.at.unsure = d.row, d.col, d.unsure
	e.drawn, e.kept = e.promptSymbols, e.promptSymbols
}

// restart forgets what has been drawn.
func (e *editor) restart() {
	e.at = drawing{width: e.at.width, out: e.at.out}
	e.drawn, e.kept = 0, 0
}

func (e *editor) symbol(i int) []byte {
	if i+1 < len(e.symbols) {
		return e.line[e.symbols[i]:e.symbols[i+1]]
	}
	return e.line[e.symbols[i]:]
}

func (e *editor) isSpace(i int) bool {
	char, _ := utf8.DecodeRune(e.symbol(i))
	return unicode.IsSpace(char)
}

func (e *editor) add(char rune, raw []byte) {
	if e.tooLong() {
		return
	}
	valid := char != utf8.RuneError || len(raw) > 1
	if last := len(e.symbols) - 1; last >= e.promptSymbols && valid && joins(e.symbol(last), char) {
		e.change(last)
	} else {
		e.symbols = append(e.symbols, len(e.line))
	}
	e.line = append(e.line, raw...)
}

// tooLong reports whether the line no longer changes.
func (e *editor) tooLong() bool {
	return len(e.line)-e.promptBytes > e.maxBytes
}

// delete deletes all symbols from the given one on, but never a line break or the prompt.
func (e *editor) delete(from int) {
	if from < e.promptSymbols || from >= len(e.symbols) || e.tooLong() {
		return
	}
	e.change(from)
	start := e.symbols[from]
	clear(e.line[start:])
	e.line = e.line[:start]
	e.symbols = e.symbols[:from]
}

// change has to be called before the symbols from the given one on change.
func (e *editor) change(from int) {
	if from >= e.kept {
		return
	}
	if e.kept == e.drawn {
		e.resize(e.at.row > 0 || e.at.col >= narrowest)
	}
	e.kept = from
}

// resize finds the cursor again if the window has another width. Most terminals wrap the line again as well.
func (e *editor) resize(exact bool) {
	width := e.width(exact)
	if width == e.at.width {
		return
	}
	d := e.layout(e.drawn, width)
	e.at.width, e.at.row, e.at.col, e.at.unsure = width, d.row, d.col, d.unsure
}

// layout returns the cursor after the first n symbols, and the output for its row. That is valid until the next call.
func (e *editor) layout(n, width int) drawing {
	clear(e.row)
	d := drawing{width: width, lastRow: true, out: e.row[:0]}
	for i := range n {
		d.symbol(e.symbol(i))
	}
	e.row = d.out
	return d
}

// draw brings the screen up to date with the line.
func (e *editor) draw() {
	n := len(e.symbols)
	if e.hidden {
		n = e.promptSymbols
	}
	if e.kept < e.drawn {
		e.redraw()
	} else if e.drawn < n {
		e.resize(false)
	}
	for i := e.drawn; i < n; i++ {
		e.at.symbol(e.symbol(i))
	}
	e.drawn, e.kept = n, n
}

// redraw goes back to the end of the kept symbols. It writes their last row again instead of only moving the cursor,
// so that the result never depends on how wide the terminal shows a symbol, or on where the cursor is after a full
// row. At the top of the screen, the cursor stays in the first row, which then shows the row from above.
func (e *editor) redraw() {
	to := e.layout(e.kept, e.at.width)
	e.drawn = e.kept
	if e.at.width == 0 {
		// The line may have wrapped, so only the deleted cells can be erased, and only in the same row.
		cells := max(e.at.col-to.col, 0)
		for _, text := range []string{"\b", " ", "\b"} {
			e.at.write([]byte(strings.Repeat(text, cells)))
		}
		e.at.col, e.at.unsure = to.col, to.unsure
		return
	}
	if e.at.col >= e.at.width {
		// Whether the cursor is still in the full row depends on the terminal. After a space, it is in the next one.
		e.at.write([]byte(" "))
		e.at.row++
	}
	e.at.write([]byte("\r\x1b[K"))
	for ; e.at.row > to.row; e.at.row-- {
		e.at.write([]byte("\x1b[A\x1b[K"))
	}
	e.at.write(to.out)
	e.at.col, e.at.unsure = to.col, to.unsure
}

// show draws the unfinished line again after the process was suspended. The shell has left the cursor in a new row.
func (e *editor) show() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.resize(true)
	e.restart()
	e.at.write([]byte("\r"))
	e.draw()
	_ = e.flush() // the next read fails as well
}

// flush writes the output to the screen.
func (e *editor) flush() error {
	defer func() {
		clear(e.at.out)
		e.at.out = e.at.out[:0]
	}()
	if e.closed.Load() {
		return io.EOF
	}
	if len(e.at.out) == 0 {
		return nil
	}
	_, err := e.screen.Write(e.at.out)
	return err
}

// close stops all output, also of a read that is still running, and wipes what was typed.
func (e *editor) close() {
	e.closed.Store(true)
	// The lock is taken only while a read is processing input or waits for the screen. It then wipes by itself.
	if e.mu.TryLock() {
		e.wipe()
		e.mu.Unlock()
	}
}

func (e *editor) wipe() {
	for _, buf := range [][]byte{e.buf, e.line, e.row, e.at.out} {
		clear(buf[:cap(buf)])
	}
	e.rest = nil
	e.reset()
}
