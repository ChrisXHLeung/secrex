package ttyinput

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const (
	// endKey is the character of Ctrl+D.
	endKey = 0x04
	// textReadBytes is the size of one read from a terminal that stty has set up.
	textReadBytes = 10000
	// After the text is finished, input is thrown away until none arrives for discardQuiet, which is longer
	// than the pause between the repeats of a key that is held down. discardLimit is the longest total time.
	discardQuiet = 100 * time.Millisecond
	discardLimit = 3 * time.Second
	// heldKeyDelay is longer than the usual pause before a key that is held down repeats for the first time.
	heldKeyDelay = 700 * time.Millisecond
)

var (
	// ErrTextTooLong indicates that the typed text exceeded the size limit.
	ErrTextTooLong = errors.New("the text is too long")
	// ErrInputEnded indicates that the terminal was closed before the text was finished.
	ErrInputEnded = errors.New("input ended before the text was finished")
	// ErrNoTextInput indicates that the terminal could not be set up for typing, so nothing was read.
	ErrNoTextInput = errors.New("cannot set up the terminal for typing")
)

type pieceEnd int

const (
	unfinished pieceEnd = iota // the line goes on
	lineEnd                    // Enter
	textEnd                    // Ctrl+D finished the text, or a Unix terminal was closed
)

// piece is the next part of what was typed.
type piece struct {
	text []byte // without the line break; valid until the next read
	end  pieceEnd
	// cut means that the terminal may have dropped characters without notice.
	cut bool
}

// textTerminal is a terminal that echoes what is typed and deletes with Backspace.
type textTerminal struct {
	// apply sets the terminal up. It is called again after the process was suspended.
	apply func() error
	// restore puts the previous settings back.
	restore func() error
	// read waits for the next piece. It fails with io.EOF if the input ended without Ctrl+D.
	read func() (piece, error)
	// show writes the unfinished line to the screen again after the process was suspended, and never to a
	// file that output is redirected to.
	show func(text []byte)
	// discard throws input away for at least the given time, and until none arrives for discardQuiet. It
	// reports whether the terminal is still open.
	discard func(atLeast time.Duration) bool
}

// ReadText prints the prompt and reads text from terminal in, with echo, until Ctrl+D is pressed: once on an
// empty line, twice in a row otherwise. Lines are returned with LF endings. An unfinished last line gets none.
//
// A Unix terminal that was closed looks like Ctrl+D on an empty line. The text is returned only if the
// terminal is still open afterwards.
func ReadText(in *os.File, out io.Writer, prompt string, maxBytes int) ([]byte, error) {
	// Catch signals before touching the terminal so that its settings are always restored. They stay caught
	// after a failure, so that another one cannot kill the process before the caller reports it.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	resumed := make(chan os.Signal, 1)
	if len(resumeSignals) > 0 {
		signal.Notify(resumed, resumeSignals...)
		defer signal.Stop(resumed)
	}

	// unlessCanceled tells a failure from Ctrl+C, which also ends a running stty and a read from a Windows
	// console. The interrupt itself may arrive a little later.
	unlessCanceled := func(err error) error {
		select {
		case <-sigs:
			return ErrCanceled
		case <-time.After(interruptGrace):
			return err
		}
	}

	term, err := openTextTerminal(in, out, maxBytes)
	if err != nil {
		return nil, unlessCanceled(ErrNoTextInput)
	}
	if _, err := io.WriteString(out, prompt); err != nil {
		_ = term.restore()
		return nil, err
	}

	type result struct {
		piece piece
		err   error
	}
	requests := make(chan struct{}, 1)
	defer close(requests)
	results := make(chan result, 1)
	go func() {
		for range requests {
			p, err := term.read()
			results <- result{p, err}
		}
	}()

	text := make([]byte, 0, maxBytes)
	limit := maxBytes + len("\r\n")
	line := make([]byte, 0, limit) // the current line, as far as the terminal has delivered it
	defer func() { clear(line[:cap(line)]) }()
	fail := func(err error) ([]byte, error) {
		_ = term.restore()
		_, _ = io.WriteString(out, "\n")
		clear(text)
		return nil, err
	}
	// After a problem, the rest is still read, so that pasted lines do not end up in the shell.
	var problem error
	for {
		requests <- struct{}{}
		var r result
		for waiting := true; waiting; {
			select {
			case <-sigs:
				return fail(ErrCanceled)
			case <-resumed:
				// The shell has changed the settings in the meantime.
				if term.apply() != nil {
					return fail(unlessCanceled(ErrNoTextInput))
				}
				term.show(line)
			case r = <-results:
				waiting = false
			}
		}
		if r.err == io.EOF || errors.Is(r.err, syscall.EIO) { // EIO also comes from a closed Unix terminal
			return fail(unlessCanceled(ErrInputEnded))
		}
		if r.err != nil {
			return fail(r.err)
		}

		p := r.piece
		switch {
		case problem != nil:
		case p.cut:
			problem = ErrLineTooLong
		case len(text)+len(line)+len(p.text) > limit:
			problem = ErrTextTooLong
		default:
			line = append(line, p.text...)
			if p.end == lineEnd {
				line = append(bytes.TrimSuffix(line, []byte("\r")), '\n')
			}
			if p.end != unfinished && len(text)+len(line) > maxBytes {
				problem = ErrTextTooLong
			}
		}
		clear(p.text)
		if p.end == unfinished {
			continue
		}
		if problem == nil {
			text = append(text, line...)
		}
		if p.end == lineEnd {
			line = line[:0]
			continue
		}

		// The key may still be held down. It repeats already if it was needed twice.
		quiet := interruptGrace
		if len(line) == 0 {
			quiet = heldKeyDelay
		}
		open := term.discard(quiet)
		if problem != nil {
			return fail(problem)
		}
		if term.restore() != nil || !open {
			return fail(unlessCanceled(ErrInputEnded))
		}
		signal.Stop(sigs)
		// Ctrl+C wins if it was pressed at almost the same time.
		select {
		case <-sigs:
			return fail(ErrCanceled)
		default:
		}
		if len(line) > 0 {
			_, _ = io.WriteString(out, "\n")
		}
		return text, nil
	}
}

// openSttyText sets a terminal up with the system stty, which also understands Git Bash terminals.
//
// On Unix, Ctrl+D is the standard end-of-file key: the terminal delivers what is typed so far, and an empty
// read if there is nothing to deliver.
//
// Git Bash does not pass such an empty read on to Windows programs. With endKeys, Ctrl+D therefore becomes an
// additional end-of-line character. The terminal then delivers the line at once, with the character at its end,
// and echoes the character as it is, which moves nothing on the screen. The end of input then always means that
// the terminal was closed.
func openSttyText(in *os.File, out io.Writer, endKeys bool) (*textTerminal, error) {
	output, err := runStty(in, "-g")
	saved := strings.TrimSpace(output)
	if err != nil || saved == "" {
		return nil, ErrNoTextInput
	}
	settings := []string{"icanon", "isig", "eol", "undef", "eof", "^D"}
	if endKeys {
		settings = []string{"icanon", "isig", "eof", "undef", "eol", "^D"}
	}
	apply := func() error {
		if _, err := runStty(in, settings...); err != nil {
			return err
		}
		// Not every stty knows these, and typing works without them.
		_, _ = runStty(in, "eol2", "undef")
		eraseWholeCharacters(in)
		// macOS shows ^D with echoctl. Linux never shows it, and keeps the setting of the user: without echoctl,
		// arrow keys and pasted control characters would act on the screen, although they are part of the text.
		if endKeys || runtime.GOOS == "darwin" {
			_, _ = runStty(in, "-echoctl")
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
	show := func([]byte) {}
	if f, ok := out.(*os.File); ok && IsInteractive(f) {
		show = func(text []byte) { _, _ = f.Write(echoed(text)) }
	}
	return &textTerminal{
		apply:   apply,
		restore: restore,
		read:    (&pieceReader{r: in, buf: make([]byte, textReadBytes), endKeys: endKeys}).read,
		show:    show,
		discard: func(atLeast time.Duration) bool { return discardInput(in, atLeast) },
	}, nil
}

// pieceReader splits what a terminal delivers into pieces. One read can return several lines or a part of one.
type pieceReader struct {
	r       io.Reader
	endKeys bool // Ctrl+D arrives as a character, and not as an empty read
	buf     []byte
	rest    []byte
	length  int  // of the current line so far
	pressed bool // Ctrl+D was the last key
}

func (r *pieceReader) read() (piece, error) {
	for len(r.rest) == 0 {
		n, err := r.r.Read(r.buf)
		r.rest = r.buf[:n]
		if n == 0 && err == io.EOF && !r.endKeys {
			return piece{end: textEnd}, nil
		}
		if n == 0 && err != nil {
			return piece{}, err
		}
	}
	n := bytes.IndexFunc(r.rest, func(c rune) bool { return c == '\n' || r.endKeys && c == endKey })
	if n < 0 {
		p := r.take(len(r.rest))
		r.pressed = false
		return p, nil
	}
	key := r.rest[n]
	p := r.take(n)
	r.rest = r.rest[1:]
	if key == '\n' {
		p.end = lineEnd
		r.length = 0
		r.pressed = false
		return p, nil
	}
	if r.length == 0 || r.pressed && n == 0 {
		p.end = textEnd
	}
	r.pressed = true
	return p, nil
}

// take removes the next n bytes of the current line from rest.
func (r *pieceReader) take(n int) piece {
	p := piece{text: r.rest[:n]}
	r.rest = r.rest[n:]
	r.length += n
	p.cut = r.length >= maxTypedLine()
	return p
}

// echoed returns text the way terminals echo it, with control characters as ^X.
func echoed(text []byte) []byte {
	shown := make([]byte, 0, 2*len(text))
	for _, c := range text {
		if c < 0x20 && c != '\t' || c == 0x7f {
			shown = append(shown, '^', c^0x40)
		} else {
			shown = append(shown, c)
		}
	}
	return shown
}
