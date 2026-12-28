// Package ttyinput reads hidden lines and visible text from a terminal.
package ttyinput

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	maxLineBytes = 4096
	// interruptGrace is how long an empty read waits for the interrupt that may have caused it.
	interruptGrace = 200 * time.Millisecond
)

var (
	// ErrNoHiddenInput indicates terminal echo could not be disabled, so nothing was read.
	ErrNoHiddenInput = errors.New("cannot disable terminal echo")
	// ErrCanceled indicates the prompt was interrupted.
	ErrCanceled = errors.New("input canceled")
	// ErrLineTooLong indicates the typed line exceeded the size limit.
	ErrLineTooLong = errors.New("input line is too long")
	// ErrBack indicates that Esc was pressed where that goes back.
	ErrBack = errors.New("went back with Esc")
)

// IsTerminal reports whether f is interactive: a Unix terminal, a Windows console, or the pipe that
// Git Bash (mintty) gives to native Windows programs.
func IsTerminal(f *os.File) bool {
	return isTerminal(f)
}

// IsInteractive reports whether f, used for input or output, is a terminal with a user in front of it.
// Unlike IsTerminal, it never accepts devices such as /dev/null.
func IsInteractive(f *os.File) bool {
	return isInteractive(f)
}

// ReadHidden prints prompt and reads one line from terminal in without echoing it. The line is nil if
// the input ended without one, and empty but not nil if the user only pressed Enter.
// It fails with ErrNoHiddenInput, before prompting, unless echo is confirmed to be off.
func ReadHidden(in *os.File, out io.Writer, prompt string) ([]byte, error) {
	line, err := Prompt(in, out, prompt, LineOptions{Hidden: true})
	if errors.Is(err, ErrInputEnded) {
		return nil, nil
	}
	return line, err
}

// ReadLine prints prompt and reads one visible line from terminal in. See Prompt.
func ReadLine(in *os.File, out io.Writer, prompt string) ([]byte, error) {
	return Prompt(in, out, prompt, LineOptions{})
}

// LineOptions says how Prompt reads a line.
type LineOptions struct {
	// Hidden shows nothing of what is typed. Prompt fails with ErrNoHiddenInput if the terminal cannot do that.
	Hidden bool
	// Esc makes Prompt fail with ErrBack when Esc is pressed. Without it, Esc is ignored. Prompt fails with
	// ErrNoTextInput, before prompting, if single keys cannot be read from the terminal.
	Esc bool
}

// Prompt prints prompt and reads one line from terminal in. Backspace works with both characters that terminals send for
// it. The line has no line break, and is empty if the user only pressed Enter. Prompt fails with ErrInputEnded if the
// input ends before that, and with ErrCanceled after an interrupt. What was typed after the line stays in the terminal.
//
// If single keys cannot be read, the terminal edits the line by itself, and characters for Backspace that it left in the
// line are applied afterwards.
func Prompt(in *os.File, out io.Writer, prompt string, options LineOptions) ([]byte, error) {
	if options.Hidden || os.Getenv("TERM") != "dumb" { // a line cannot be drawn again on a dumb terminal
		line, err := readKeys(in, out, prompt, options)
		if !errors.Is(err, ErrNoTextInput) && !errors.Is(err, ErrNoHiddenInput) {
			return line, err
		}
	}
	if options.Esc {
		return nil, ErrNoTextInput
	}
	var line []byte
	var complete bool
	var err error
	if options.Hidden {
		line, complete, err = readHiddenLine(in, out, prompt)
	} else {
		line, complete, err = readVisibleLine(in, out, prompt)
	}
	switch {
	case err != nil:
		return nil, err
	case !complete && (!options.Hidden || len(line) == 0):
		clear(line)
		return nil, ErrInputEnded
	}
	if runtime.GOOS == "windows" {
		line = bytes.TrimSuffix(line, []byte("\r")) // a console ends a line with CRLF
	}
	return applyBackspace(line), nil
}

// applyBackspace deletes the character before each one that a terminal sends for Backspace, and wipes the rest of line.
func applyBackspace(line []byte) []byte {
	kept := line[:0]
	var symbols []int // where each symbol starts in kept, see joins
	for at := 0; at < len(line); {
		char, size := utf8.DecodeRune(line[at:])
		raw := line[at : at+size]
		at += size
		last := len(symbols) - 1
		if char == '\b' || char == 0x7f {
			if last >= 0 {
				kept, symbols = kept[:symbols[last]], symbols[:last]
			}
			continue
		}
		if last < 0 || char == utf8.RuneError && size == 1 || !joins(kept[symbols[last]:], char) {
			symbols = append(symbols, len(kept))
		}
		kept = append(kept, raw...)
	}
	clear(line[len(kept):])
	return kept
}

// readHiddenLine reads a line that the terminal edits by itself, without echo.
func readHiddenLine(in *os.File, out io.Writer, prompt string) (line []byte, complete bool, err error) {
	// Catch interrupts before touching the terminal so that echo is always restored.
	sigs := catchInterrupts()
	restore, err := disableEcho(in)
	if err != nil {
		signal.Stop(sigs)
		return nil, false, ErrNoHiddenInput
	}
	return readPrompted(in, out, prompt, sigs, func(bool) {
		restore()
		// The user's Enter is not echoed either.
		_, _ = io.WriteString(out, "\n")
	})
}

// readVisibleLine reads a line with the echo and the editing of the terminal.
func readVisibleLine(in *os.File, out io.Writer, prompt string) (line []byte, complete bool, err error) {
	// Catch interrupts before touching the terminal so that its settings are always restored.
	sigs := catchInterrupts()
	restore := func() {}
	if runtime.GOOS != "windows" {
		if settings, err := runStty(in, "-g"); err == nil && strings.TrimSpace(settings) != "" {
			restore = func() { _, _ = runStty(in, strings.TrimSpace(settings)) }
			eraseWholeCharacters(in)
		}
	}
	line, complete, err = readPrompted(in, out, prompt, sigs, func(complete bool) {
		restore()
		if !complete {
			_, _ = io.WriteString(out, "\n")
		}
	})
	if err != nil {
		return nil, false, err
	}
	// Ctrl+C wins if it was pressed at almost the same time.
	select {
	case <-sigs:
		clear(line)
		return nil, false, ErrCanceled
	default:
	}
	return line, complete, nil
}

func catchInterrupts() chan os.Signal {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	return sigs
}

// readPrompted prints prompt and reads one line. It calls finish once when the reading is over, with whether Enter was
// pressed.
func readPrompted(in *os.File, out io.Writer, prompt string, sigs chan os.Signal, finish func(complete bool)) (line []byte, complete bool, err error) {
	if _, err := io.WriteString(out, prompt); err != nil {
		finish(false)
		signal.Stop(sigs)
		return nil, false, err
	}

	type result struct {
		line     []byte
		complete bool
		err      error
	}
	done := make(chan result, 1)
	go func() {
		line, complete, err := readLine(in)
		done <- result{line, complete, err}
	}()
	var r result
	canceled := false
	select {
	case <-sigs:
		canceled = true
	case r = <-done:
	}
	finish(r.complete)

	if r.complete || len(r.line) > 0 {
		signal.Stop(sigs)
		return r.line, r.complete, r.err
	}
	// On a Windows console, Ctrl+C ends the read with an empty result that looks like end of input,
	// and the interrupt itself is delivered separately, possibly later. Give it time to arrive. The
	// signals also stay caught from here on: without any input the caller fails with its own message
	// and exit code, and a late interrupt must not kill the process before that.
	if !canceled {
		select {
		case <-sigs:
			canceled = true
		case <-time.After(interruptGrace):
		}
	}
	if canceled {
		return nil, false, ErrCanceled
	}
	return nil, false, r.err
}

// readLine reads up to a newline or the end of input. complete reports whether a newline was read.
func readLine(r io.Reader) (line []byte, complete bool, err error) {
	line = make([]byte, 0, maxLineBytes)
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				return line, true, nil
			}
			if len(line) == maxLineBytes {
				clear(line)
				return nil, false, ErrLineTooLong
			}
			line = append(line, buf[0])
		}
		if err == io.EOF {
			return line, false, nil
		}
		if err != nil {
			clear(line)
			return nil, false, err
		}
	}
}

func runStty(in *os.File, args ...string) (string, error) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = in
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	return stdout.String(), err
}

// eraseWholeCharacters makes Backspace delete a whole UTF-8 character. Without iutf8, it deletes a single byte, and
// the rest of the character stays in the input. Not every stty knows the setting, and typing works without it.
func eraseWholeCharacters(in *os.File) {
	_, _ = runStty(in, "iutf8")
}

// disableEchoStty turns echo off with the system stty, which also understands Git Bash terminals,
// and checks that the change took effect.
func disableEchoStty(in *os.File) (func(), error) {
	out, err := runStty(in, "-g")
	saved := strings.TrimSpace(out)
	if err != nil || saved == "" {
		return nil, ErrNoHiddenInput
	}
	restore := func() { _, _ = runStty(in, saved) }
	if _, err := runStty(in, "-echo"); err != nil {
		restore()
		return nil, ErrNoHiddenInput
	}
	if !echoIsOff(in) {
		restore()
		return nil, ErrNoHiddenInput
	}
	eraseWholeCharacters(in)
	return restore, nil
}

// echoIsOff asks stty whether the terminal shows nothing of what is typed.
func echoIsOff(in *os.File) bool {
	state, err := runStty(in, "-a")
	return err == nil && slices.Contains(strings.FieldsFunc(state, func(r rune) bool {
		return r == ' ' || r == ';' || r == '\t' || r == '\r' || r == '\n'
	}), "-echo")
}
