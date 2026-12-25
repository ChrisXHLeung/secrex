package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// parseEmailTo returns the single --email-to recipient, or "" if the flag was not used.
func parseEmailTo(values []string) (string, error) {
	if len(values) == 0 {
		return "", nil
	}
	if len(values) > 1 {
		return "", &Error{Code: ExitUsage, Message: "--email-to accepts only one recipient"}
	}
	if err := protocol.ValidateEmail(values[0]); err != nil {
		return "", &Error{Code: ExitUsage, Message: "--email-to requires one plain email address, such as name@example.com", Err: err}
	}
	return values[0], nil
}

// catchTermination returns a context canceled by termination signals. The signals stay caught until
// the process exits, so that an interrupt can stop a request but never discards the output that
// describes a secret already created.
func catchTermination(ctx context.Context) (context.Context, context.CancelFunc) {
	sigs := transport.TerminationSignals()
	if len(sigs) == 0 {
		return context.WithCancel(ctx)
	}
	signal.Notify(make(chan os.Signal, 1), sigs...)
	return signal.NotifyContext(ctx, sigs...)
}

// savedOutputs records which values of a created secret were written to files.
type savedOutputs struct {
	url      bool
	password bool
	revoke   bool
}

// saveSendOutputs writes the requested output files, stopping at the first failure.
func saveSendOutputs(res client.SendResult, urlOut, passwordOut, revokeOut string) (savedOutputs, error) {
	var saved savedOutputs
	if urlOut != "" {
		if err := filesafe.WritePrivateFile(urlOut, []byte(res.ShareURL+"\n")); err != nil {
			return saved, &Error{Code: ExitFile, Message: "failed to write share URL file", Err: err}
		}
		saved.url = true
	}
	if passwordOut != "" {
		pwBytes := []byte(res.Password + "\n")
		err := filesafe.WritePrivateFile(passwordOut, pwBytes)
		crypto.Wipe(pwBytes)
		if err != nil {
			return saved, &Error{Code: ExitFile, Message: "failed to write password file", Err: err}
		}
		saved.password = true
	}
	if revokeOut != "" && res.Revocable && res.RevokeCode != "" {
		recBytes, err := json.MarshalIndent(protocol.RevokeRecord{
			Origin:     res.Origin,
			ID:         res.ID,
			RevokeCode: res.RevokeCode,
		}, "", "  ")
		if err != nil {
			return saved, &Error{Code: ExitFile, Message: "failed to encode revoke record", Err: err}
		}
		recBytes = append(recBytes, '\n')
		err = filesafe.WritePrivateFile(revokeOut, recBytes)
		crypto.Wipe(recBytes)
		if err != nil {
			return saved, &Error{Code: ExitFile, Message: "failed to write revoke file", Err: err}
		}
		saved.revoke = true
	}
	return saved, nil
}

// keyKind says how a new secret is encrypted, and so what the recipient needs besides its ID.
type keyKind int

const (
	randomPassword keyKind = iota
	presetKey
	publicKeys // the recipient's private key opens it
)

// emailOutcome is the result of the email step for a secret that was already created.
type emailOutcome struct {
	status client.EmailStatus
	err    error
}

// emailShare asks the server to email the ID of the secret. The email never contains the key. If an output
// file could not be saved (saveErr), nothing is emailed.
func (a *App) emailShare(ctx context.Context, res client.SendResult, to string, token sendToken, key keyKind, saveErr error) emailOutcome {
	if saveErr != nil {
		return emailOutcome{status: client.EmailFailed, err: emailError(client.EmailFailed, key, saveErr)}
	}
	status, err := a.client().Email(ctx, client.EmailInput{
		Origin:    res.Origin,
		ID:        res.ID,
		To:        to,
		APIToken:  token.value,
		TokenName: token.name,
	})
	if status != client.EmailSent {
		return emailOutcome{status: status, err: emailError(status, key, err)}
	}
	return emailOutcome{status: status}
}

func emailError(status client.EmailStatus, key keyKind, cause error) error {
	handover := "give the ID and the key to the recipient yourself in two different ways"
	if key == publicKeys {
		handover = "give the ID to the recipient yourself"
	}
	msg := fmt.Sprintf("the secret was created, but the email was not sent: %v; %s", cause, handover)
	if status == client.EmailUnconfirmed {
		msg = fmt.Sprintf("the secret was created, but it could not be confirmed whether the email was sent: %v; it may already have been sent, so check with the recipient before sending it again", cause)
	}
	return &Error{Code: ExitEmail, Message: msg, Err: cause}
}

// lostOutputError reports that the JSON output with the only copy of the secret's values could not be
// written. It names none of the values. If the password is not lost (passwordSaved, or another kind of key),
// the recipient of an email can open the secret, so sending it again is not always necessary.
func lostOutputError(outcome emailOutcome, key keyKind, passwordSaved bool, writeErr error) error {
	keyKnown := passwordSaved || key != randomPassword
	lost := "link, password, and revoke code"
	reading := "the secret cannot be opened without the lost password; send the secret again"
	if keyKnown {
		lost = "link and revoke code"
		reading = "the recipient can open the secret with the key that you still have"
	}
	if key == publicKeys {
		reading = "the recipient can open the secret with their private key"
	}
	email := "the email was sent, and " + reading
	switch outcome.status {
	case client.EmailFailed:
		email = fmt.Sprintf("the email was not sent: %v; send the secret again", errors.Unwrap(outcome.err))
	case client.EmailUnconfirmed:
		email = fmt.Sprintf("it could not be confirmed whether the email was sent: %v; if it arrives, %s", errors.Unwrap(outcome.err), reading)
		if keyKnown {
			email += ", so check with the recipient before sending the secret again"
		}
	}
	return &Error{
		Code: ExitEmail,
		Message: "the secret was created, but the JSON output could not be written, so the " + lost + " are lost, " +
			"except for values saved with --url-out, --password-out, or --revoke-out; " + email,
		Err: writeErr,
	}
}

func (a *App) printEmailOutcome(to string, outcome emailOutcome, key keyKind) {
	switch outcome.status {
	case client.EmailSent:
		fmt.Fprintf(a.stdout(), "Email:       sent to %s\n", to)
	case client.EmailUnconfirmed:
		fmt.Fprintf(a.stdout(), "Email:       unconfirmed (it may or may not have been sent to %s)\n", to)
	default:
		fmt.Fprintf(a.stdout(), "Email:       not sent\n")
		return
	}
	switch key {
	case publicKeys:
		return
	case presetKey:
		fmt.Fprintf(a.stdout(), "If the recipient does not have the key yet, pass it on by phone or chat. Do not send it by email.\n")
		return
	}
	fmt.Fprintf(a.stdout(), "Give the password to the recipient by phone or chat. Do not send it by email.\n")
}

// printHandover tells a user at a terminal what to give to the recipient and what the recipient runs.
// It is not shown to scripts, and it repeats only values that are already on the screen.
func (a *App) printHandover(res client.SendResult, saved savedOutputs, passwordOut string, status client.EmailStatus, key keyKind) {
	if !a.interactiveOutput() {
		return
	}
	w := a.stderr()
	if key == publicKeys {
		printPublicKeyHandover(w, res, status)
		return
	}
	keyName, password := "password", res.Password
	switch {
	case password == "":
		keyName, password = "key", "the one you provided"
	case saved.password:
		password = "saved in " + passwordOut
	}

	fmt.Fprintf(w, "\n")
	switch status {
	case client.EmailSent, client.EmailUnconfirmed:
		start := "The email tells the recipient to install Secrex, run this command, and enter the "
		if status == client.EmailUnconfirmed {
			start = "If the email arrives, it tells the recipient to install Secrex, run this command, and enter the "
		}
		fmt.Fprintf(w, "%s%s when asked:\n", start, keyName)
	default:
		if status == client.EmailFailed {
			fmt.Fprintf(w, "The recipient did not get an email. ")
		}
		fmt.Fprintf(w, "Give the recipient these two things in different ways, for example the ID by email and the %s by chat:\n\n", keyName)
		fmt.Fprintf(w, "  ID:       %s\n", res.ID)
		fmt.Fprintf(w, "  %-9s %s\n\n", strings.ToUpper(keyName[:1])+keyName[1:]+":", password)
		fmt.Fprintf(w, "The recipient installs or updates Secrex, runs this command, and enters the %s when asked:\n", keyName)
	}
	fmt.Fprintf(w, "\n  secrex receive %s%s\n\n", res.ID, hostArg(res.Origin))
	if res.Revocable {
		fmt.Fprintf(w, "Keep the revoke code for yourself. It cancels the secret as long as nobody has opened it.\n")
	}
}

// printPublicKeyHandover is printHandover for a secret that the recipient's private key opens.
func printPublicKeyHandover(w io.Writer, res client.SendResult, status client.EmailStatus) {
	fmt.Fprintf(w, "\n")
	switch status {
	case client.EmailSent, client.EmailUnconfirmed:
		fmt.Fprintf(w, "The recipient installs or updates Secrex and runs this command on the computer with the private key:\n")
	default:
		if status == client.EmailFailed {
			fmt.Fprintf(w, "The recipient did not get an email. ")
		}
		fmt.Fprintf(w, "Give the recipient the ID:\n\n  ID: %s\n\n", res.ID)
		fmt.Fprintf(w, "The recipient installs or updates Secrex and runs this command on the computer with the private key:\n")
	}
	fmt.Fprintf(w, "\n  secrex receive %s%s\n\n", res.ID, hostArg(res.Origin))
	if res.Revocable {
		fmt.Fprintf(w, "Keep the revoke code for yourself. It cancels the secret as long as nobody has opened it.\n")
	}
}
