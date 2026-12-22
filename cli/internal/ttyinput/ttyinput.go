// Package ttyinput reads one line from a terminal with echo disabled.
package ttyinput

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

const maxLineBytes = 4096

var (
	// ErrNoHiddenInput indicates terminal echo could not be disabled, so nothing was read.
	ErrNoHiddenInput = errors.New("cannot disable terminal echo")
	// ErrCanceled indicates the prompt was interrupted.
	ErrCanceled = errors.New("input canceled")
	// ErrLineTooLong indicates the typed line exceeded the size limit.
	ErrLineTooLong = errors.New("input line is too long")
)

// IsTerminal reports whether f is interactive: a Unix terminal, a Windows console, or the pipe that
// Git Bash (mintty) gives to native Windows programs.
func IsTerminal(f *os.File) bool {
	return isTerminal(f)
}

// ReadHidden prints prompt and reads one line from terminal in without echoing it.
// It fails with ErrNoHiddenInput, before prompting, unless echo is confirmed to be off.
func ReadHidden(in *os.File, out io.Writer, prompt string) ([]byte, error) {
	// Catch interrupts before touching the terminal so that echo is always restored.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)

	restore, err := disableEcho(in)
	if err != nil {
		return nil, ErrNoHiddenInput
	}
	defer restore()

	if _, err := io.WriteString(out, prompt); err != nil {
		return nil, err
	}
	// The user's Enter is not echoed either.
	defer func() { _, _ = io.WriteString(out, "\n") }()

	type result struct {
		line []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := readLine(in)
		done <- result{line, err}
	}()
	select {
	case <-sigs:
		return nil, ErrCanceled
	case r := <-done:
		return r.line, r.err
	}
}

func readLine(r io.Reader) ([]byte, error) {
	line := make([]byte, 0, maxLineBytes)
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				return line, nil
			}
			if len(line) == maxLineBytes {
				clear(line)
				return nil, ErrLineTooLong
			}
			line = append(line, buf[0])
		}
		if err == io.EOF {
			return line, nil
		}
		if err != nil {
			clear(line)
			return nil, err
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
	state, err := runStty(in, "-a")
	if err == nil {
		for _, word := range strings.FieldsFunc(state, func(r rune) bool {
			return r == ' ' || r == ';' || r == '\t' || r == '\r' || r == '\n'
		}) {
			if word == "-echo" {
				return restore, nil
			}
		}
	}
	restore()
	return nil, ErrNoHiddenInput
}
