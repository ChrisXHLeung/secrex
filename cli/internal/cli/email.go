package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/ChrisXHLeung/secrex/cli/internal/attachment"
	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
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

// emailOutcome is the result of the email step for a secret that was already created.
type emailOutcome struct {
	status             client.EmailStatus
	attachmentPassword string
	err                error
}

// emailShare encrypts the share link and password into an attachment and asks the server to email it.
// The attachment password stays in memory; only the caller shows it. If an output file could not be
// saved (saveErr), nothing is emailed.
func (a *App) emailShare(ctx context.Context, res client.SendResult, to, apiToken string, saveErr error) emailOutcome {
	if saveErr != nil {
		return failedEmail(client.EmailFailed, "", saveErr)
	}
	password, err := attachment.GeneratePassword()
	if err != nil {
		return failedEmail(client.EmailFailed, "", err)
	}
	sealed, err := attachment.Seal(res.ShareURL, res.Password, password)
	if err != nil {
		return failedEmail(client.EmailFailed, password, fmt.Errorf("failed to prepare the attachment: %w", err))
	}
	status, err := a.client().Email(ctx, client.EmailInput{
		Origin:     res.Origin,
		ID:         res.ID,
		To:         to,
		Attachment: sealed,
		APIToken:   apiToken,
	})
	if status == client.EmailSent {
		return emailOutcome{status: status, attachmentPassword: password}
	}
	return failedEmail(status, password, err)
}

func failedEmail(status client.EmailStatus, attachmentPassword string, cause error) emailOutcome {
	msg := fmt.Sprintf("the secret was created, but the email was not sent: %v; share the URL and password yourself through two different channels", cause)
	if status == client.EmailUnconfirmed {
		msg = fmt.Sprintf("the secret was created, but it could not be confirmed whether the email was sent: %v; it may already have been sent, so check with the recipient before sending it again", cause)
	}
	return emailOutcome{
		status:             status,
		attachmentPassword: attachmentPassword,
		err:                &Error{Code: ExitEmail, Message: msg, Err: cause},
	}
}

func (a *App) printEmailOutcome(to string, outcome emailOutcome) {
	switch outcome.status {
	case client.EmailSent:
		fmt.Fprintf(a.stdout(), "Email:       sent to %s\n", to)
	case client.EmailUnconfirmed:
		fmt.Fprintf(a.stdout(), "Email:       unconfirmed (it may or may not have been sent to %s)\n", to)
	default:
		fmt.Fprintf(a.stdout(), "Email:       not sent\n")
		return
	}
	fmt.Fprintf(a.stdout(), "Attachment password: %s\n", outcome.attachmentPassword)
	fmt.Fprintf(a.stdout(), "Give the attachment password to the recipient by phone or chat. Do not send it by email.\n")
}

// openAttachment reads and decrypts an emailed attachment without using the network.
func (a *App) openAttachment(path, passwordFile string) (protocol.ShareLink, string, error) {
	fail := func(err error) (protocol.ShareLink, string, error) {
		return protocol.ShareLink{}, "", err
	}
	data, err := filesafe.ReadLimitedInput(path, nil, attachment.MaxBytes)
	if err != nil {
		if errors.Is(err, filesafe.ErrInputTooLarge) {
			return fail(attachment.ErrInvalid)
		}
		return fail(&Error{Code: ExitFile, Message: "failed to read the attachment", Err: err})
	}
	if err := attachment.CheckFormat(data); err != nil {
		return fail(err)
	}

	raw, err := a.readAttachmentPassword(passwordFile)
	if err != nil {
		return fail(err)
	}
	key, err := attachment.ParsePassword(raw)
	crypto.Wipe(raw)
	if err != nil {
		return fail(&Error{Code: ExitUsage, Message: err.Error(), Err: err})
	}
	defer crypto.Wipe(key)
	return attachment.Open(data, key)
}

func (a *App) readAttachmentPassword(passwordFile string) ([]byte, error) {
	if passwordFile != "" {
		raw, err := filesafe.ReadLimitedInput(passwordFile, a.stdin(), maxControlFileBytes)
		if err != nil {
			return nil, &Error{Code: ExitFile, Message: "failed to read attachment password file", Err: err}
		}
		return raw, nil
	}
	f, ok := a.stdin().(*os.File)
	if !ok || !ttyinput.IsTerminal(f) {
		return nil, &Error{Code: ExitUsage, Message: "cannot ask for the attachment password because stdin is not a terminal; use --attachment-password-file <path|->"}
	}
	raw, err := ttyinput.ReadHidden(f, a.stderr(), "Attachment password (input is hidden): ")
	if err != nil {
		return nil, hiddenInputError(err,
			"cannot hide typed input in this terminal; use --attachment-password-file <path|-> instead",
			"the attachment was not opened",
			"failed to read the attachment password")
	}
	return raw, nil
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
