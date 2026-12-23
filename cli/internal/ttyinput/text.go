package ttyinput

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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
	// read waits for the next piece. It fails with io.EOF if the terminal was closed.
	read func() (piece, error)
	// screen gets the line break after the last line.
	screen io.Writer
	// show writes the unfinished line to the screen again after the process was suspended.
	show func()
	// close stops the output of a read that is still running, and wipes what was typed.
	close func()
	// discard throws input away for at least the given time, and until none arrives for discardQuiet. It
	// reports whether the terminal is still open.
	discard func(atLeast time.Duration) bool
}

// ReadText prints the prompt and reads text from terminal in, with echo, until Ctrl+D is pressed: once on an
// empty line, twice in a row otherwise. Lines are returned with LF endings. An unfinished last line gets none.
//
// The text is returned only if the terminal is still open afterwards. It is never written to out, which may be
// redirected to a file.
func ReadText(in *os.File, out io.Writer, prompt string, maxBytes int) ([]byte, error) {
	// Catch signals before touching the terminal so that its settings are always restored. They stay caught
	// after a failure, so that another one cannot kill the process before the caller reports it.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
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
	restored := false
	restore := func() error {
		restored = true
		return term.restore()
	}
	defer func() {
		term.close()
		if !restored { // after a panic, too
			_ = term.restore()
		}
	}()
	if _, err := io.WriteString(out, prompt); err != nil {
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
		// A panic here would end the process before the settings are restored. Its message is left out, because it
		// could contain a part of the text.
		defer func() {
			if p := recover(); p != nil {
				results <- result{err: fmt.Errorf("internal error (%T)", p)}
			}
		}()
		for range requests {
			p, err := term.read()
			results <- result{p, err}
		}
	}()

	text := make([]byte, 0, maxBytes)
	fail := func(err error) ([]byte, error) {
		term.close()
		_ = restore()
		_, _ = io.WriteString(term.screen, "\n")
		clear(text)
		return nil, err
	}
	// resume sets the terminal up again, because the shell has changed the settings in the meantime.
	resume := func() error {
		if term.apply() != nil {
			return unlessCanceled(ErrNoTextInput)
		}
		select {
		case <-resumed: // it was suspended once more before that
		default:
		}
		term.show()
		return nil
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
				if err := resume(); err != nil {
					return fail(err)
				}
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
		if p.end == suspended {
			if err := restore(); err != nil {
				return fail(unlessCanceled(ErrNoTextInput))
			}
			restored = false // it is set up again below
			if suspend(resumed) {
				if err := resume(); err != nil {
					return fail(err)
				}
			} else if term.apply() != nil {
				return fail(unlessCanceled(ErrNoTextInput))
			}
			continue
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
		open := term.discard(quiet)
		if problem != nil {
			return fail(problem)
		}
		if restore() != nil || !open {
			return fail(unlessCanceled(ErrInputEnded))
		}
		signal.Stop(sigs)
		// Ctrl+C wins if it was pressed at almost the same time.
		select {
		case <-sigs:
			return fail(ErrCanceled)
		default:
		}
		if unfinishedLine {
			_, _ = io.WriteString(term.screen, "\n")
		}
		return text, nil
	}
}
