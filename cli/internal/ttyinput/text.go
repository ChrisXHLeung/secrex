package ttyinput

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	// endKey is the character of Ctrl+D.
	endKey = 0x04
	// textReadBytes is large because a Windows console limits a line to the size of the read.
	textReadBytes = 10000
	// After the text is finished, input is thrown away until none arrives for discardQuiet, which is longer
	// than the pause between the repeats of a key that is held down. discardLimit is the longest total time.
	discardQuiet = 100 * time.Millisecond
	discardLimit = 3 * time.Second
)

var (
	// ErrTextTooLong indicates that the typed text exceeded the size limit.
	ErrTextTooLong = errors.New("the text is too long")
	// ErrInputEnded indicates that the terminal was closed before the text was finished.
	ErrInputEnded = errors.New("input ended before the text was finished")
	// ErrNoTextInput indicates that the terminal could not be set up to report Ctrl+D, so nothing was read.
	ErrNoTextInput = errors.New("cannot set up the terminal for typing")
)

// TextMessages are the messages that ReadText prints, each with its line break.
type TextMessages struct {
	Prompt string
	// Again follows the first Ctrl+D.
	Again string
	// Lost is printed instead if a character of the line could not be read back from the screen.
	Lost string
}

// piece is typed text up to the next line break or Ctrl+D.
type piece struct {
	text []byte
	end  byte // '\n' or endKey, which is not part of text
	// whole means that text is the entire line, because the part before the last Ctrl+D could still be edited.
	whole bool
	// cut means that the terminal may have dropped characters without notice.
	cut bool
	// lost means that a character at the cursor is missing.
	lost bool
}

// textTerminal is a terminal that edits and echoes lines itself and reports Ctrl+D at once, wherever the
// cursor is.
type textTerminal struct {
	// apply sets the terminal up. It is called again after the process was suspended.
	apply func() error
	// restore puts the previous settings back.
	restore func()
	// read waits for the next piece. line is what was typed on the same line before the last Ctrl+D; it has
	// already been shown again.
	read func(line []byte) (piece, error)
	// show writes text of the user to the screen, and never to a file that output is redirected to.
	show func(text []byte)
	// discard throws away input that is waiting.
	discard func()
}

// ReadText prints the prompt and reads text from terminal in, with echo, until Ctrl+D is pressed twice in
// a row. Lines are returned with LF endings. An unfinished last line gets none.
//
// The first Ctrl+D interrupts the line on the screen, so the line is shown again below the message, and
// typing goes on after it. Ctrl+D arrives as a character. An actual end of input means that the terminal
// was closed, and never finishes the text.
func ReadText(in *os.File, out io.Writer, messages TextMessages, maxBytes int) ([]byte, error) {
	// Catch signals before touching the terminal so that its settings are always restored. They stay caught
	// after a failure, so that another one cannot kill the process before the caller reports it.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	resumed := make(chan os.Signal, 1)
	if len(resumeSignals) > 0 {
		signal.Notify(resumed, resumeSignals...)
		defer signal.Stop(resumed)
	}

	// setupError tells a failure from Ctrl+C, which also ends a running stty.
	setupError := func() error {
		select {
		case <-sigs:
			return ErrCanceled
		default:
			return ErrNoTextInput
		}
	}

	term, err := openTextTerminal(in, out)
	if err != nil {
		return nil, setupError()
	}
	if _, err := io.WriteString(out, messages.Prompt); err != nil {
		term.restore()
		return nil, err
	}

	type result struct {
		piece piece
		err   error
	}
	requests := make(chan []byte, 1)
	defer close(requests)
	results := make(chan result, 1)
	go func() {
		for line := range requests {
			p, err := term.read(line)
			clear(line)
			results <- result{p, err}
		}
	}()

	text := make([]byte, 0, maxBytes)
	line := make([]byte, 0, maxBytes) // the unfinished line that Ctrl+D has already delivered
	defer func() { clear(line[:cap(line)]) }()
	fail := func(err error) ([]byte, error) {
		term.restore()
		_, _ = io.WriteString(out, "\n")
		clear(text)
		return nil, err
	}
	pressed := false // Ctrl+D was the last key
	// After a problem, the rest is still read, so that pasted lines do not end up in the shell.
	var problem error
	for {
		requests <- bytes.Clone(line)
		var r result
		for waiting := true; waiting; {
			select {
			case <-sigs:
				return fail(ErrCanceled)
			case <-resumed:
				// The shell has changed the settings in the meantime.
				if term.apply() != nil {
					return fail(setupError())
				}
				term.show(line)
			case r = <-results:
				waiting = false
			}
		}
		if r.err == io.EOF {
			// If Ctrl+C caused this, the interrupt may arrive a little later.
			select {
			case <-sigs:
				r.err = ErrCanceled
			case <-time.After(interruptGrace):
				r.err = ErrInputEnded
			}
		}
		if r.err != nil {
			return fail(r.err)
		}

		p := r.piece
		typed := p.text
		size := len(text)
		if p.end == '\n' {
			typed = bytes.TrimSuffix(typed, []byte("\r"))
			size++
		}
		same := len(typed) == 0
		if p.whole {
			same = bytes.Equal(typed, line)
			line = line[:0]
		}
		size += len(line) + len(typed)
		if problem == nil && p.cut {
			problem = ErrLineTooLong
		}
		if problem == nil && size > maxBytes {
			problem = ErrTextTooLong
		}
		if problem == nil {
			line = append(line, typed...)
		} else {
			line = line[:0]
		}
		clear(p.text)

		if p.end == '\n' {
			if problem == nil {
				text = append(append(text, line...), '\n')
			}
			line = line[:0]
			pressed = false
			continue
		}
		if problem != nil || pressed && same && !p.lost {
			term.discard()
			if problem != nil {
				return fail(problem)
			}
			term.restore()
			signal.Stop(sigs)
			// Ctrl+C wins if it was pressed at almost the same time.
			select {
			case <-sigs:
				return fail(ErrCanceled)
			default:
			}
			_, _ = io.WriteString(out, "\n")
			return append(text, line...), nil
		}
		message := messages.Again
		if p.lost {
			message = messages.Lost
		}
		pressed = !p.lost
		_, _ = io.WriteString(out, "\n"+message)
		term.show(line)
	}
}

// openSttyText sets a terminal up with the system stty, which also understands Git Bash terminals.
//
// Ctrl+D becomes an additional end-of-line character. The terminal then delivers the line at once, with the
// character at its end, also at the start of a line. Ctrl+D no longer ends the input.
func openSttyText(in *os.File, out io.Writer) (*textTerminal, error) {
	output, err := runStty(in, "-g")
	saved := strings.TrimSpace(output)
	if err != nil || saved == "" {
		return nil, ErrNoTextInput
	}
	apply := func() error {
		_, err := runStty(in, "icanon", "isig", "eof", "undef", "eol", "^D")
		return err
	}
	restore := func() {
		// Another Ctrl+C can end stty before it has done its work.
		if _, err := runStty(in, saved); err != nil {
			_, _ = runStty(in, saved)
		}
	}
	if err := apply(); err != nil {
		restore()
		return nil, err
	}
	show := func([]byte) {}
	if f, ok := out.(*os.File); ok && IsInteractive(f) {
		show = func(text []byte) { _, _ = f.Write(echoed(text)) }
	}
	return &textTerminal{
		apply:   apply,
		restore: restore,
		read:    (&pieceReader{r: in, buf: make([]byte, textReadBytes)}).read,
		show:    show,
		discard: func() { discardInput(in) },
	}, nil
}

// pieceReader splits what a terminal delivers into pieces. One read can return several lines.
type pieceReader struct {
	r    io.Reader
	buf  []byte
	rest []byte
}

func (r *pieceReader) read([]byte) (piece, error) {
	limit := maxTypedLine()
	p := piece{text: make([]byte, 0, limit)}
	for {
		for i, c := range r.rest {
			if c == '\n' || c == endKey {
				clear(r.rest[:i])
				r.rest = r.rest[i+1:]
				p.end = c
				p.cut = len(p.text) == limit
				return p, nil
			}
			if len(p.text) < limit {
				p.text = append(p.text, c)
			}
		}
		n, err := r.r.Read(r.buf)
		r.rest = r.buf[:n]
		if n == 0 && err != nil {
			clear(p.text)
			return piece{}, err
		}
	}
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
