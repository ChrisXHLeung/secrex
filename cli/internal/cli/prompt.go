package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

// passwordTries is how often a password can be typed before the command fails. The servers do not count
// or limit wrong passwords, so this only keeps the prompt from repeating forever.
const passwordTries = 3

var textMessages = ttyinput.TextMessages{
	Prompt: "Type or paste the text, then press Ctrl+D twice to send it or Ctrl+C to cancel.\n",
	Again:  "Press Ctrl+D again to send.\n",
	Lost:   "The character at the cursor could not be read. Check the line below, then press Ctrl+D twice to send.\n",
}

// passwordPrompt describes one hidden prompt and its messages.
type passwordPrompt struct {
	label       string
	name        string
	fileFlag    string
	consequence string
}

var (
	sharePasswordPrompt = passwordPrompt{
		label:       "Password (input is hidden): ",
		name:        "password",
		fileFlag:    "--password-file",
		consequence: "the secret was not opened",
	}
	attachmentPasswordPrompt = passwordPrompt{
		label:       "Attachment password (input is hidden): ",
		name:        "attachment password",
		fileFlag:    "--attachment-password-file",
		consequence: "the attachment was not opened",
	}
)

// read asks for the password once. It never waits for input that does not come from a terminal.
func (p passwordPrompt) read(a *App) ([]byte, error) {
	f, ok := a.stdin().(*os.File)
	if !ok || !ttyinput.IsTerminal(f) {
		return nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("cannot ask for the %s because stdin is not a terminal; use %s <path|->", p.name, p.fileFlag)}
	}
	raw, err := ttyinput.ReadHidden(f, a.stderr(), p.label)
	if err != nil {
		return nil, hiddenInputError(err,
			fmt.Sprintf("cannot hide typed input in this terminal; use %s <path|-> instead", p.fileFlag),
			p.consequence,
			"failed to read the "+p.name)
	}
	if raw == nil {
		return nil, &Error{Code: ExitUsage, Message: "input ended; " + p.consequence}
	}
	return raw, nil
}

// ask passes typed passwords to try until one is accepted. After a failure, try returns a hint if typing
// the password again can help; without one, the error is final.
func (p passwordPrompt) ask(a *App, try func(raw []byte) (hint string, err error)) error {
	for left := passwordTries - 1; ; left-- {
		raw, err := p.read(a)
		if err != nil {
			return err
		}
		hint, err := try(raw)
		crypto.Wipe(raw)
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
	const consequence = "; no secret was created"
	switch {
	case err == nil:
	case errors.Is(err, ttyinput.ErrNoTextInput):
		return nil, &Error{Code: ExitUsage, Message: err.Error() + "; save the text in a file and use --message-file <path>" + consequence, Err: err}
	case errors.Is(err, ttyinput.ErrTextTooLong):
		return nil, &Error{Code: ExitUsage, Message: "secret text exceeds maximum allowed size (12,000 bytes)" + consequence, Err: err}
	case errors.Is(err, ttyinput.ErrLineTooLong):
		return nil, &Error{Code: ExitUsage, Message: "one of the lines is too long to type or paste; save the text in a file and use --message-file <path>" + consequence, Err: err}
	case errors.Is(err, ttyinput.ErrCanceled), errors.Is(err, ttyinput.ErrInputEnded):
		return nil, &Error{Code: ExitUsage, Message: err.Error() + consequence, Err: err}
	default:
		return nil, &Error{Code: ExitFile, Message: "failed to read the text" + consequence, Err: err}
	}
	if len(bytes.TrimSpace(text)) == 0 {
		crypto.Wipe(text)
		return nil, &Error{Code: ExitUsage, Message: "no text was entered" + consequence}
	}
	return text, nil
}
