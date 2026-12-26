package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

const (
	fromFlag    = "--from"
	messageFlag = "--message"

	notSubmitted = "; no public key was submitted"

	messagePrompt = "Message (one line, at most 140 characters, or only Enter for none): "

	// deliveryHelp explains --to, --from, and --message in the help of keygen and key.
	deliveryHelp = `Without an account, --to and --from deliver the public key to someone who has one. The other person must confirm
it on the website within 24 hours. From then on, 'secrex send --to <your email>' with the API token or an OIDC
rule of that account encrypts for this public key. Nobody else gets it, and it is not added to the public keys that
the account has published. An account keeps at most 5 confirmed keys. Confirming another key for the same --from
address replaces the earlier one.
  - No API token is needed, read, or sent. SECREX_TOKEN is not used.
  - The server does not check the --from address. The owner of the account sees it as you typed it, in lower case.
  - The answer is the same whether or not the --to address has an account.
  - --message asks for a message of one line. If stdin is not a terminal, it is read from there until the end, up to
    1 KiB of UTF-8 text. The message can have 140 characters. It is not encrypted: the server can read it. Line breaks
    and tabs become spaces, and control characters are removed. The text cannot be an argument.
`
)

// deliveryFlags holds --to, --from, and --message of 'keygen --publish' and 'key publish'.
type deliveryFlags struct {
	to, from stringListFlag
	message  *bool
}

func addDeliveryFlags(fs *flag.FlagSet) *deliveryFlags {
	f := &deliveryFlags{}
	fs.Var(&f.to, "to", "")
	fs.Var(&f.from, "from", "")
	f.message = fs.Bool("message", false, "")
	return f
}

func (f *deliveryFlags) given() bool {
	return len(f.to) > 0 || len(f.from) > 0 || *f.message
}

// delivery is a public key on its way to the account of someone else. It needs no credentials.
type delivery struct {
	origin      string
	to, from    string // in the form of protocol.NormalizeEmail
	withMessage bool
	message     string // set by readMessage
}

// refuseMessageValue refuses --message=<text>. The flag package cannot tell --message=true from --message, so this looks
// at the arguments themselves. The error does not repeat the text.
func refuseMessageValue(fs *flag.FlagSet, args []string, consequence string) error {
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		if !looksLikeFlag(args[i]) {
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimPrefix(args[i][1:], "-"), "=")
		if hasValue {
			if name == "message" {
				return &Error{Code: ExitUsage, Message: messageFlag + " does not accept a value; the text is typed when asked, or read from stdin" + consequence}
			}
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !b.IsBoolFlag() {
			i++ // the next argument is the value
		}
	}
	return nil
}

// parse checks the flags. It returns nil if there is no --to, which means the account of the user. No error repeats a
// value.
func (f *deliveryFlags) parse(fs *flag.FlagSet, origin, consequence string) (*delivery, error) {
	usage := func(message string) error {
		return &Error{Code: ExitUsage, Message: message + consequence}
	}
	switch {
	case !f.given():
		return nil, nil
	case len(f.to) == 0 && len(f.from) == 0:
		return nil, usage(messageFlag + " requires " + toFlag + " <email> and " + fromFlag + " <email>")
	case len(f.to) == 0:
		return nil, usage(fromFlag + " requires " + toFlag + " <email>")
	case len(f.from) == 0:
		return nil, usage(toFlag + " requires " + fromFlag + " <email>")
	case len(f.to) > 1:
		return nil, usage(toFlag + " can be given only once")
	case len(f.from) > 1:
		return nil, usage(fromFlag + " can be given only once")
	case flagGiven(fs, "name"):
		return nil, usage("--name cannot be used together with " + toFlag)
	}
	d := &delivery{origin: origin, withMessage: *f.message}
	for _, address := range []struct {
		flag, value string
		result      *string
	}{{toFlag, f.to[0], &d.to}, {fromFlag, f.from[0], &d.from}} {
		value := strings.TrimSpace(address.value)
		if err := protocol.ValidateEmail(value); err != nil {
			return nil, &Error{Code: ExitUsage, Message: address.flag + " requires one plain email address, such as name@example.com" + consequence, Err: err}
		}
		*address.result = protocol.NormalizeEmail(value)
	}
	if d.to == d.from {
		return nil, usage(toFlag + " and " + fromFlag + " must be two different addresses; without them, the public key is published for your own account")
	}
	return d, nil
}

// readMessage asks for the message if --message was given. No error repeats the text.
func (d *delivery) readMessage(a *App, consequence string) error {
	if !d.withMessage {
		return nil
	}
	var raw []byte
	var err error
	if in := a.interactiveInput(); in != nil {
		raw, err = ttyinput.ReadLine(in, a.stderr(), messagePrompt)
	} else {
		raw, err = filesafe.ReadLimitedInput("-", a.stdin(), protocol.MaxDeliveryMessageBytes)
	}
	defer crypto.Wipe(raw)
	switch {
	case errors.Is(err, filesafe.ErrInputTooLarge), errors.Is(err, ttyinput.ErrLineTooLong), len(raw) > protocol.MaxDeliveryMessageBytes:
		return &Error{Code: ExitUsage, Message: "the message is too long (more than 1,024 bytes)" + consequence, Err: err}
	case errors.Is(err, ttyinput.ErrCanceled), errors.Is(err, ttyinput.ErrInputEnded):
		return &Error{Code: ExitUsage, Message: err.Error() + consequence, Err: err}
	case err != nil:
		return &Error{Code: ExitFile, Message: "failed to read the message" + consequence, Err: err}
	}
	message, err := protocol.NormalizeDeliveryMessage(raw)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error() + consequence, Err: err}
	}
	if recipient.ContainsPrivateKey([]byte(message)) {
		return &Error{Code: ExitUsage, Message: "the message contains a private key" + consequence, Err: recipient.ErrPrivateKey}
	}
	d.message = message
	return nil
}

// submit sends the public key and writes the result to w. Signals stay caught afterwards, so that an interrupt cannot
// hide that the public key may have arrived.
func (d *delivery) submit(ctx context.Context, a *App, publicKey string, w io.Writer) error {
	ctx, stop := catchTermination(ctx)
	defer stop()
	err := a.client().SubmitKey(ctx, d.origin, protocol.SubmitKeyRequest{
		To: d.to, From: d.from, PublicKey: publicKey, Message: d.message,
	})
	if err != nil {
		return submitFailure(err)
	}
	fmt.Fprintf(w, "Public key submitted to %s for %s.\nFingerprint: %s\n", hostOf(d.origin), d.to, protocol.Fingerprint(publicKey))
	fmt.Fprintf(w, "It has no effect unless it is confirmed there within 24 hours. The server does not say whether this address has an account.\n")
	return nil
}

func submitFailure(err error) error {
	var transportErr *transport.Error
	var serverErr *client.ServerError
	if errors.As(err, &transportErr) && !transportErr.NotSent ||
		errors.As(err, &serverErr) && (serverErr.StatusCode == 408 || serverErr.StatusCode >= 500) {
		return &Error{Code: ClassifyError(err), Message: err.Error() + "; it is not known whether the public key was submitted", Err: err}
	}
	return &Error{Code: ClassifyError(err), Message: err.Error() + retryHint(err) + notSubmitted, Err: err}
}

// retryCommand returns a command that submits the same public key. publicKey is empty if the key is the one in the
// default place. The command never has the text of the message.
func (d *delivery) retryCommand(publicKey string) string {
	command := "secrex key publish --to " + shellAddress(d.to, "<their email>") + " --from " + shellAddress(d.from, "<your email>")
	if d.withMessage {
		command += " " + messageFlag
	}
	command += hostArg(d.origin)
	if publicKey != "" {
		command += " " + publicKey
	}
	return command
}

// shellAddress returns address if no shell gives any of its characters a special meaning, and placeholder otherwise.
func shellAddress(address, placeholder string) string {
	for i := 0; i < len(address); i++ {
		c := address[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if !isAlnum && (i == 0 || strings.IndexByte("@._+-", c) < 0) {
			return placeholder
		}
	}
	return address
}

// keyDeliver is 'key publish' with --to and --from. It never looks for an API token.
func (a *App) keyDeliver(ctx context.Context, d *delivery, args []string) error {
	// The text after --message would be read as the public key or a file name.
	if d.withMessage && len(args) > 0 &&
		(len(args) > 1 || !strings.HasPrefix(args[0], recipient.TypePostQuantum) || strings.ContainsAny(args[0], "\r\n")) {
		return &Error{Code: ExitUsage, Message: "with " + messageFlag + ", the only argument can be a public key (age1pq1...); the text of the message is typed when asked, or read from stdin" + notSubmitted}
	}
	var publicKey, argument string
	var err error
	if len(args) == 0 {
		publicKey, err = a.defaultPublicKey(notSubmitted, "'secrex keygen --publish' with "+toFlag+" and "+fromFlag+" creates and submits a key, and a public key or file as an argument submits another one")
	} else {
		publicKey, err = readPublicKey(args[0], notSubmitted)
		argument = publicKey
	}
	if err != nil {
		return err
	}
	if err := d.readMessage(a, notSubmitted); err != nil {
		return err
	}
	if err := d.submit(ctx, a, publicKey, a.stdout()); err != nil {
		var serverErr *client.ServerError
		if errors.As(err, &serverErr) && serverErr.StatusCode < 500 && serverErr.StatusCode != 408 && serverErr.StatusCode != 429 {
			return err
		}
		return &Error{Code: ClassifyError(err), Message: fmt.Sprintf("%v. This command submits it again:\n  %s", err, d.retryCommand(argument)), Err: err}
	}
	return nil
}
