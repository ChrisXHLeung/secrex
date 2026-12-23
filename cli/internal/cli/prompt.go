package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

// keyTries is how often a key can be typed before the command fails. The servers do not count
// or limit wrong keys, so this only keeps the prompt from repeating forever.
const keyTries = 3

var textMessages = ttyinput.TextMessages{
	Prompt: "Type or paste the text, then press Ctrl+D twice to send it or Ctrl+C to cancel.\n",
	Again:  "Press Ctrl+D again to send.\n",
}

// readTypedKey asks for an extraction key once. It never waits for input that does not come from a terminal.
func (a *App) readTypedKey(consequence string) ([]byte, error) {
	f, ok := a.stdin().(*os.File)
	if !ok || !ttyinput.IsTerminal(f) {
		return nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("cannot ask for the key because stdin is not a terminal; use %s <path|-> or %s", keyFlag, keyEnv)}
	}
	raw, err := ttyinput.ReadHidden(f, a.stderr(), "Extraction key or password (input is hidden): ")
	if err != nil {
		return nil, hiddenInputError(err,
			fmt.Sprintf("cannot hide typed input in this terminal; use %s <path> or %s instead", keyFlag, keyEnv),
			strings.TrimPrefix(consequence, "; "),
			"failed to read the key")
	}
	if raw == nil {
		return nil, &Error{Code: ExitUsage, Message: "input ended" + consequence}
	}
	// A Windows console ends a line with CRLF, of which only the LF is removed.
	return bytes.TrimSuffix(raw, []byte("\r")), nil
}

// askKey passes typed keys to try until one is accepted. After a failure, try returns a hint if typing the
// key again can help; without one, the error is final.
func (a *App) askKey(consequence string, try func(key []byte) (hint string, err error)) error {
	for left := keyTries - 1; ; left-- {
		key, err := a.readTypedKey(consequence)
		if err != nil {
			return err
		}
		hint, err := try(key)
		crypto.Wipe(key)
		if err == nil || hint == "" || left == 0 {
			return err
		}
		tries := "tries"
		if left == 1 {
			tries = "try"
		}
		fmt.Fprintf(a.stderr(), "%s Try again, or press Ctrl+C to stop (%d %s left).\n", hint, left, tries)
	}
}

// hiddenInputError maps a ttyinput error to a CLI error.
func hiddenInputError(err error, notHidden, consequence, readFailed string) error {
	switch {
	case errors.Is(err, ttyinput.ErrNoHiddenInput):
		return &Error{Code: ExitUsage, Message: notHidden, Err: err}
	case errors.Is(err, ttyinput.ErrCanceled), errors.Is(err, ttyinput.ErrLineTooLong):
		return &Error{Code: ExitUsage, Message: err.Error() + "; " + consequence, Err: err}
	default:
		return &Error{Code: ExitFile, Message: readFailed, Err: err}
	}
}

// interactiveInput returns stdin if a user can type into it, and nil otherwise.
func (a *App) interactiveInput() *os.File {
	if f, ok := a.stdin().(*os.File); ok && ttyinput.IsInteractive(f) {
		return f
	}
	return nil
}

// interactiveOutput reports whether a user reads both output streams in a terminal. Text that is only
// for people is shown only then, so that scripts see no difference.
func (a *App) interactiveOutput() bool {
	return isTerminalWriter(a.stdout()) && isTerminalWriter(a.stderr())
}

// readTypedText asks for the text of a new secret.
func (a *App) readTypedText(in *os.File) ([]byte, error) {
	text, err := ttyinput.ReadText(in, a.stderr(), textMessages, crypto.MaxTextBytes)
	switch {
	case err == nil:
	case errors.Is(err, ttyinput.ErrNoTextInput):
		return nil, &Error{Code: ExitUsage, Message: err.Error() + "; save the text in a file and use --message-file <path>" + nothingCreated, Err: err}
	case errors.Is(err, ttyinput.ErrTextTooLong):
		return nil, &Error{Code: ExitUsage, Message: "secret text exceeds maximum allowed size (12,000 bytes)" + nothingCreated, Err: err}
	case errors.Is(err, ttyinput.ErrLineTooLong):
		return nil, &Error{Code: ExitUsage, Message: "one of the lines is too long to type or paste; save the text in a file and use --message-file <path>" + nothingCreated, Err: err}
	case errors.Is(err, ttyinput.ErrCanceled), errors.Is(err, ttyinput.ErrInputEnded):
		return nil, &Error{Code: ExitUsage, Message: err.Error() + nothingCreated, Err: err}
	default:
		return nil, &Error{Code: ExitFile, Message: "failed to read the text" + nothingCreated, Err: err}
	}
	if len(bytes.TrimSpace(text)) == 0 {
		crypto.Wipe(text)
		return nil, &Error{Code: ExitUsage, Message: "no text was entered" + nothingCreated}
	}
	return text, nil
}
