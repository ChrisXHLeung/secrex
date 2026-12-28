package ttyinput

import (
	"errors"
	"fmt"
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
	unfinished pieceEnd = iota // the line goes on; never returned by read
	lineEnd                    // Enter
	textEnd                    // Ctrl+D finished the text
	suspended                  // Ctrl+Z; the line goes on afterwards, and text is empty
)

// piece is what was typed until one of the keys above.
type piece struct {
	text []byte // the whole line without the line break
	end  pieceEnd
}

// textTerminal is a terminal whose line can be edited at the end.
type textTerminal struct {
	// apply sets the terminal up. It is called again after the process was suspended.
	apply func() error
	// restore puts the previous settings back.
	restore func() error
	// read waits for the next piece. It fails with io.EOF if the terminal was closed, and with ErrBack after Esc.
	read func() (piece, error)
	// screen gets the line break after the last line, or after a line that ends without Enter.
	screen io.Writer
	// show writes the unfinished line to the screen again after the process was suspended.
	show func()
	// close stops the output of a read that is still running, and wipes what was typed.
	close func()
	// discard throws input away for at least the given time, and until none arrives for discardQuiet. It
	// reports whether the terminal is still open.
	discard func(atLeast time.Duration) bool
}

// inputOptions says what openTextTerminal reads.
type inputOptions struct {
	maxBytes int
	esc      bool // Esc fails with ErrBack
	// single reads one line, and leaves everything after it in the terminal.
	single bool
	hidden bool // for a single line: nothing of it is shown
	// prompt is what is in front of a single line on the screen. It is drawn again with the line, but never deleted.
	prompt string
}

// session reads pieces from a terminal, and puts its settings back in the end.
type session struct {
	term     *textTerminal
	sigs     chan os.Signal
	resumed  chan os.Signal
	requests chan struct{}
	results  chan pieceResult
	restored bool
	// unusable is the error if the terminal cannot be set up.
	unusable error
}

type pieceResult struct {
	piece piece
	err   error
}

// openSession sets the terminal up. The caller prints the prompt afterwards, and has to call close.
func openSession(in *os.File, out io.Writer, options inputOptions) (*session, error) {
	// Catch signals before touching the terminal so that its settings are always restored. They stay caught
	// after most failures, so that another one cannot kill the process before the caller reports it.
	s := &session{
		sigs: make(chan os.Signal, 1), resumed: make(chan os.Signal, 1),
		requests: make(chan struct{}, 1), results: make(chan pieceResult, 1),
		unusable: ErrNoTextInput,
	}
	if options.hidden {
		s.unusable = ErrNoHiddenInput
	}
	signal.Notify(s.sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	if len(resumeSignals) > 0 {
		signal.Notify(s.resumed, resumeSignals...)
	}
	term, err := openTextTerminal(in, out, options)
	if err != nil {
		signal.Stop(s.resumed)
		err = s.unlessCanceled(s.unusable)
		if !errors.Is(err, ErrCanceled) {
			signal.Stop(s.sigs) // the caller can still ask in another way
		}
		return nil, err
	}
	s.term = term
	go func() {
		// A panic here would end the process before the settings are restored. Its message is left out, because it
		// could contain a part of the text.
		defer func() {
			if p := recover(); p != nil {
				s.results <- pieceResult{err: fmt.Errorf("internal error (%T)", p)}
			}
		}()
		for range s.requests {
			p, err := term.read()
			s.results <- pieceResult{p, err}
		}
	}()
	return s, nil
}

// close ends the session, after a panic, too.
func (s *session) close() {
	s.term.close()
	if !s.restored {
		_ = s.term.restore()
	}
	signal.Stop(s.resumed)
	close(s.requests)
}

func (s *session) restore() error {
	s.restored = true
	return s.term.restore()
}

// fail puts the settings back and moves on to the next row.
func (s *session) fail(err error) error {
	s.term.close()
	_ = s.restore()
	_, _ = io.WriteString(s.term.screen, "\n")
	return err
}

// unlessCanceled tells a failure from Ctrl+C, which also ends a running stty and a read from a Windows
// console. The interrupt itself may arrive a little later.
func (s *session) unlessCanceled(err error) error {
	select {
	case <-s.sigs:
		return ErrCanceled
	case <-time.After(interruptGrace):
		return err
	}
}

// canceled reports whether Ctrl+C was pressed at almost the same time as the key that ended the input.
func (s *session) canceled() bool {
	select {
	case <-s.sigs:
		return true
	default:
		return false
	}
}

// resume sets the terminal up again, because the shell has changed the settings in the meantime.
func (s *session) resume() error {
	if s.term.apply() != nil {
		return s.unlessCanceled(s.unusable)
	}
	select {
	case <-s.resumed: // it was suspended once more before that
	default:
	}
	s.term.show()
	return nil
}

// next waits for the next piece. It handles Ctrl+Z by itself.
func (s *session) next() (piece, error) {
	for {
		s.requests <- struct{}{}
		var r pieceResult
		for waiting := true; waiting; {
			select {
			case <-s.sigs:
				return piece{}, ErrCanceled
			case <-s.resumed:
				if err := s.resume(); err != nil {
					return piece{}, err
				}
			case r = <-s.results:
				waiting = false
			}
		}
		if r.err == io.EOF || errors.Is(r.err, syscall.EIO) { // EIO also comes from a closed Unix terminal
			return piece{}, s.unlessCanceled(ErrInputEnded)
		}
		if r.err != nil || r.piece.end != suspended {
			return r.piece, r.err
		}
		if err := s.restore(); err != nil {
			return piece{}, s.unlessCanceled(s.unusable)
		}
		s.restored = false // it is set up again below
		if suspend(s.resumed) {
			if err := s.resume(); err != nil {
				return piece{}, err
			}
		} else if s.term.apply() != nil {
			return piece{}, s.unlessCanceled(s.unusable)
		}
	}
}

// readKeys reads one line key by key. It fails with ErrNoTextInput or ErrNoHiddenInput, usually before prompting, if the
// terminal cannot be set up for that.
func readKeys(in *os.File, out io.Writer, prompt string, options LineOptions) ([]byte, error) {
	shown := prompt[strings.LastIndexByte(prompt, '\n')+1:]
	if !sharesScreen(in, out) {
		shown = ""
	}
	s, err := openSession(in, out, inputOptions{
		maxBytes: maxLineBytes, single: true, hidden: options.Hidden, esc: options.Esc, prompt: shown,
	})
	if err != nil {
		return nil, err
	}
	defer s.close()
	if _, err := io.WriteString(out, prompt); err != nil {
		return nil, err
	}
	p, err := s.next()
	fail := func(err error) ([]byte, error) {
		clear(p.text)
		if errors.Is(err, ErrBack) || errors.Is(err, ErrLineTooLong) {
			signal.Stop(s.sigs) // the caller goes on
		}
		return nil, s.fail(err)
	}
	switch {
	case err != nil:
		return fail(err)
	case p.end == textEnd && len(p.text) == 0:
		return fail(ErrInputEnded)
	case len(p.text) > maxLineBytes:
		return fail(ErrLineTooLong)
	}
	if s.restore() != nil {
		return fail(s.unlessCanceled(ErrInputEnded))
	}
	signal.Stop(s.sigs)
	if s.canceled() {
		return fail(ErrCanceled)
	}
	if p.end == textEnd {
		_, _ = io.WriteString(s.term.screen, "\n")
	}
	return p.text, nil
}

// ReadText prints the prompt and reads text from terminal in, with echo, until Ctrl+D is pressed: once on an
// empty line, twice in a row otherwise. Lines are returned with LF endings. An unfinished last line gets none.
// With esc, Esc fails with ErrBack. Without it, Esc has no function.
//
// The text is returned only if the terminal is still open afterwards. It is never written to out, which may be
// redirected to a file.
func ReadText(in *os.File, out io.Writer, prompt string, maxBytes int, esc bool) ([]byte, error) {
	s, err := openSession(in, out, inputOptions{maxBytes: maxBytes, esc: esc})
	if err != nil {
		return nil, err
	}
	defer s.close()
	if _, err := io.WriteString(out, prompt); err != nil {
		return nil, err
	}

	text := make([]byte, 0, maxBytes)
	fail := func(err error) ([]byte, error) {
		clear(text)
		if errors.Is(err, ErrBack) {
			signal.Stop(s.sigs) // the caller goes on
		}
		return nil, s.fail(err)
	}
	// After a problem, the rest is still read, so that pasted lines do not end up in the shell.
	var problem error
	for {
		p, err := s.next()
		if err != nil {
			return fail(err)
		}
		unfinishedLine := p.end == textEnd && len(p.text) > 0
		size := len(p.text)
		if p.end == lineEnd {
			size++
		}
		if len(text)+size > maxBytes {
			problem = ErrTextTooLong
		}
		if problem == nil {
			text = append(text, p.text...)
			if p.end == lineEnd {
				text = append(text, '\n')
			}
		}
		clear(p.text)
		if p.end == lineEnd {
			continue
		}

		// The key may still be held down. It repeats already if it was needed twice.
		quiet := interruptGrace
		if !unfinishedLine {
			quiet = heldKeyDelay
		}
		open := s.term.discard(quiet)
		if problem != nil {
			return fail(problem)
		}
		if s.restore() != nil || !open {
			return fail(s.unlessCanceled(ErrInputEnded))
		}
		signal.Stop(s.sigs)
		if s.canceled() {
			return fail(ErrCanceled)
		}
		if unfinishedLine {
			_, _ = io.WriteString(s.term.screen, "\n")
		}
		return text, nil
	}
}
