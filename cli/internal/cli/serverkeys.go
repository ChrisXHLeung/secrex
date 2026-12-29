package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const (
	toCodeFlag = "--to-code"
	toFlag     = "--to"
)

// serverKeys holds the values of --to-code and --to. With both, the public key comes from the Secrex server. After
// check, at most one of them is set.
type serverKeys struct {
	codes  []string
	emails []string
	expect []string // the values of --expect-fingerprint

	code  string // in the form of protocol.ParseWaitCode
	email string // in the form of protocol.NormalizeEmail
	// fingerprint belongs to code. It never leaves this computer.
	fingerprint string
	expected    []string // expect in the form of protocol.Fingerprint
}

func (s *serverKeys) given() bool {
	return len(s.codes) > 0 || len(s.emails) > 0
}

// check finds values that cannot be used and combinations with other flags, and sets code or email. No error repeats
// a value.
func (s *serverKeys) check(fs *flag.FlagSet, others recipientKeys, keys keySource) error {
	usage := func(message string) error {
		return &Error{Code: ExitUsage, Message: message + nothingCreated}
	}
	if len(s.expect) > 0 && len(s.emails) == 0 {
		return usage(expectFlag + " requires " + toFlag + " <email>")
	}
	if !s.given() {
		return nil
	}
	name := toCodeFlag
	if len(s.codes) == 0 {
		name = toFlag
	}
	if len(s.codes) > 0 && len(s.emails) > 0 || others.given() {
		return &Error{Code: ExitUsage, Message: "Choose one recipient mode: --to, --to-key, or --to-code."}
	}
	other := ""
	switch {
	case keys.fileGiven:
		other = keyFlag
	case keys.env.set:
		other = "the environment variable " + keyEnv
	case flagGiven(fs, "password-out"):
		other = "--password-out"
	case len(s.codes) > 0 && flagGiven(fs, "email-to"):
		other = "--email-to"
	}
	switch {
	case other != "":
		return usage(name + " cannot be used together with " + other)
	case len(s.codes) > 1 || len(s.emails) > 1:
		return usage(name + " can be given only once")
	case len(s.codes) == 1:
		address, err := protocol.ParseWaitAddress(s.codes[0])
		if err != nil {
			return &Error{Code: ExitUsage, Message: toCodeFlag + ": " + err.Error() + nothingCreated, Err: err}
		}
		s.code, s.fingerprint = address.Code, address.Fingerprint
		return nil
	}
	if err := protocol.ValidateEmail(s.emails[0]); err != nil {
		return &Error{Code: ExitUsage, Message: toFlag + " requires one plain email address, such as name@example.com" + nothingCreated, Err: err}
	}
	// The same form goes into every request, also for the inbox and the email.
	s.email = protocol.NormalizeEmail(s.emails[0])
	var err error
	s.expected, err = parseFingerprints(s.expect)
	return err
}

// lifetime returns the lifetime of a secret. With --to, it is at most 1 day, which is also the default then.
func (s *serverKeys) lifetime(minutes int, given bool) (int, error) {
	switch {
	case s.email == "" || given && minutes <= protocol.Lifetime1Day:
		return minutes, nil
	case !given:
		return protocol.Lifetime1Day, nil
	}
	return 0, &Error{Code: ExitUsage, Message: "--expires can be at most 1d with " + toFlag + nothingCreated}
}

// fetch gets the public keys from the server and checks that they are the ones the user means: with --to-code, by the
// fingerprint in the code, and with --to, with confirmKeys. Every key must be a valid post-quantum key. With --to, token is
// sent if it is not empty, and a rejected token never falls back to a guest.
func (s *serverKeys) fetch(ctx context.Context, a *App, origin string, token sendToken) (*recipient.PublicKeys, error) {
	var keys []string
	var err error
	source := "the recipient with this code"
	if s.code != "" {
		var key string
		key, err = a.client().WaitKey(ctx, origin, s.code)
		keys = []string{key}
		if client.IsCodeUnavailable(err) {
			return nil, unavailableCodeError(err)
		}
		if err == nil && protocol.Fingerprint(key) != s.fingerprint {
			return nil, &Error{
				Code: ExitCrypto,
				Message: "the server returned a public key that does not belong to this code" + nothingCreated +
					"; compare the whole code with the one on the screen of the recipient",
			}
		}
	} else {
		source = s.email
		keys, err = a.client().LookupPublicKeys(ctx, origin, token.value, s.email)
		if token.value != "" && isRejectedToken(err) {
			return nil, rejectedTokenError(token, err)
		}
	}
	if err != nil {
		return nil, &Error{Code: ClassifyError(err), Message: fmt.Sprintf("could not get the public key of %s: %v%s", source, err, nothingCreated), Err: err}
	}
	if len(keys) == 0 {
		return nil, &Error{Code: ExitServer, Message: fmt.Sprintf("no public key is published for %s on %s%s", s.email, hostOf(origin), nothingCreated)}
	}
	set := &recipient.PublicKeys{}
	for _, key := range keys {
		if err := set.AddPostQuantum(key); err != nil {
			return nil, &Error{Code: ExitServer, Message: "the server returned an invalid public key for " + source + nothingCreated, Err: err}
		}
	}
	if s.email != "" {
		if err := a.confirmKeys(origin, s.email, s.expected, set); err != nil {
			return nil, err
		}
	}
	return set, nil
}

func unavailableCodeError(err error) error {
	return &Error{
		Code: ExitServer,
		Message: "this code was already used or cancelled, or has expired, or it was never valid on this server" + nothingCreated +
			"; the recipient gets a new code with 'secrex receive --wait'",
		Err: err,
	}
}

// explainRefused describes why the server did not create a secret for its own public keys. inbox says whether the request
// had the address of the recipient.
func (s *serverKeys) explainRefused(err error, attachment, inbox bool) error {
	var transportErr *transport.Error
	var serverErr *client.ServerError
	switch {
	case s.code != "" && client.IsCodeUnavailable(err):
		return unavailableCodeError(err)
	case s.code != "" && errors.As(err, &transportErr) && !transportErr.NotSent:
		return &Error{Code: ExitNetwork, Message: err.Error() + "; it is not known whether the secret was created. If it was, the waiting recipient gets it", Err: err}
	case inbox && errors.As(err, &serverErr) && serverErr.StatusCode == 400:
		return &Error{
			Code: ExitServer,
			Message: err.Error() + " This server may be an older version that does not support " + toFlag +
				" with an API token. If so, it must be updated first. No secret was created.",
			Err:  err,
			Skew: client.ServerWithoutAccounts,
		}
	case attachment:
		return explainRefusedAttachment(err)
	}
	return err
}

// printCodeHandover is printHandover for a recipient who waits with a code.
func (a *App) printCodeHandover(res client.SendResult) {
	if !a.interactiveOutput() {
		return
	}
	printCodeHandover(a.stderr(), res.Revocable)
}

func printCodeHandover(w io.Writer, revocable bool) {
	fmt.Fprintf(w, "\nThe waiting 'secrex receive --wait' of the recipient receives the secret by itself. The recipient does not need the ID.\n")
	if revocable {
		fmt.Fprintf(w, "The revoke code cancels the secret as long as nobody has opened it.\n")
	}
}
