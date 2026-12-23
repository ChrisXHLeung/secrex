package ttyinput

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	// textReadBytes is large because a Windows console limits a line to the size of the read.
	textReadBytes = 10000
	// maxInputEnds is how many times in a row the input may end. A closed terminal ends it every time.
	maxInputEnds = 3
)

var (
	// ErrTextTooLong indicates that the typed text exceeded the size limit.
	ErrTextTooLong = errors.New("the text is too long")
	// ErrInputEnded indicates that the terminal was closed before the text was finished.
	ErrInputEnded = errors.New("input ended before the text was finished")
)

// ReadText prints prompt and reads lines from terminal in, with echo, until a line that holds only a
// dot. Lines are returned with LF endings and without the dot.
//
// Only the dot finishes the text, because it is ordinary input that arrives the same way in every
// terminal. An end of input does not: Ctrl+D is an ordinary character in a Windows console and is not
// reliable for native programs in Git Bash, a closed terminal looks the same, and so does Ctrl+C in a
// Windows console until the interrupt arrives. In that case reminder is printed and reading goes on. The
// same happens after a line that holds only the characters of Ctrl+D or Ctrl+Z; it is left out of the text.
func ReadText(in *os.File, out io.Writer, prompt, reminder string, maxBytes int) ([]byte, error) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if _, err := io.WriteString(out, prompt); err != nil {
		signal.Stop(sigs)
		return nil, err
	}

	type result struct {
		text []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := readText(in, maxBytes, func() { _, _ = io.WriteString(out, reminder) })
		done <- result{text, err}
	}()

	select {
	case <-sigs:
	case r := <-done:
		select {
		case <-sigs:
			clear(r.text)
		default:
			signal.Stop(sigs)
			return r.text, r.err
		}
	}
	// The signals stay caught, so that another one cannot kill the process before the caller reports this.
	_, _ = io.WriteString(out, "\n")
	return nil, ErrCanceled
}

// readText calls remind each time the user seems to have tried to finish the text in another way.
func readText(r io.Reader, maxBytes int, remind func()) ([]byte, error) {
	maxLine := maxTypedLine()
	buf := make([]byte, textReadBytes)
	line := make([]byte, 0, maxLine)
	text := make([]byte, 0, maxBytes)
	defer func() {
		clear(buf)
		clear(line[:cap(line)])
	}()
	fail := func(err error) ([]byte, error) {
		clear(text)
		return nil, err
	}

	// After a problem, the rest is still read, so that pasted lines do not end up in the shell.
	var problem error
	ends := 0
	for {
		n, err := r.Read(buf)
		if n > 0 {
			ends = 0
		}
		for _, c := range buf[:n] {
			if c != '\n' {
				if len(line) < maxLine {
					line = append(line, c)
				}
				continue
			}
			if len(line) == maxLine && problem == nil {
				problem = ErrLineTooLong
			}
			content := bytes.TrimSuffix(line, []byte("\r"))
			if isEndLine(content) {
				if problem != nil {
					return fail(problem)
				}
				return text, nil
			}
			if isEndKeyLine(content) {
				// These are typed characters, so the terminal is still open and there is no interrupt to wait for.
				if problem == nil {
					remind()
				}
				line = line[:0]
				continue
			}
			if len(text)+len(content)+1 > maxBytes && problem == nil {
				problem = ErrTextTooLong
			}
			if problem == nil {
				text = append(text, content...)
				text = append(text, '\n')
			}
			line = line[:0]
		}
		if err == io.EOF {
			if ends++; ends == maxInputEnds {
				return fail(ErrInputEnded)
			}
			// If Ctrl+C caused this, the interrupt ends the command first.
			time.Sleep(interruptGrace)
			remind()
			continue
		}
		if err != nil {
			return fail(err)
		}
	}
}

// isEndLine also accepts the full stop that the same key types with a Chinese input method.
func isEndLine(line []byte) bool {
	s := string(bytes.TrimRight(line, " \t"))
	return s == "." || s == "。"
}

// isEndKeyLine reports whether line holds only Ctrl+D (U+0004) or Ctrl+Z (U+001A) characters, which some
// terminals pass on instead of ending the input. Spaces and tabs around them do not count.
func isEndKeyLine(line []byte) bool {
	keys := bytes.Trim(line, " \t")
	return len(keys) > 0 && len(bytes.Trim(keys, "\x04\x1a")) == 0
}
