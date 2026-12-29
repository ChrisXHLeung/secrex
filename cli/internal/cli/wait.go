package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const (
	waitFlag = "--wait"

	pollTimeout  = 30 * time.Second
	maxPollDelay = 30 * time.Second
	// pollGrace is how long polling goes on after the code has expired. A secret that arrives in the last moment
	// can still be fetched then.
	pollGrace = time.Minute
	// cleanupTimeout keeps an interrupted command from staying open. Windows allows 5 seconds for a closed console.
	cleanupTimeout = 4 * time.Second
	endTimeout     = 15 * time.Second
	// firstRetryDelay doubles after every try, up to lastRetryDelay: 4 tries in all.
	firstRetryDelay = time.Second
	lastRetryDelay  = 4 * time.Second
	// repeatedSignal is the time in which a second signal counts as the same key press. Git Bash and the console
	// may both report one Ctrl+C.
	repeatedSignal = 300 * time.Millisecond

	noCode     = "; no code was created"
	keyIsGone  = "It cannot be received again, because its private key existed only in this command."
	askForMore = " Ask the sender to send it again, with the code of a new 'secrex receive --wait'."
)

// waitPollInterval is the time between two requests that ask whether a secret has arrived. Nothing outside this
// package can change it at run time. Tests set it in a Go test of this package, or build a binary of their own with
// -ldflags "-X github.com/ChrisXHLeung/secrex/cli/internal/cli.waitPollInterval=100ms".
var waitPollInterval = "2s"

func pollInterval() time.Duration {
	if d, err := time.ParseDuration(waitPollInterval); err == nil && d > 0 {
		return d
	}
	return 2 * time.Second
}

// errInterrupted reports a termination signal while waiting.
var errInterrupted = &Error{Code: ExitInterrupted, Message: "interrupted; no secret was opened"}

// checkWaitFlags finds flags and variables that make no sense for a secret that does not exist yet.
func checkWaitFlags(fs *flag.FlagSet, positional []string, env secretEnv) error {
	other := ""
	for _, name := range []string{"url-file", "identity", "key-file", "password-file", "session-file", "session-out"} {
		if flagGiven(fs, name) {
			other = "--" + name
			break
		}
	}
	switch {
	case other != "":
	case len(positional) > 0:
		other = "an ID or share link"
	case env.key.set:
		other = "the environment variable " + keyEnv
	case env.identity.set:
		other = "the environment variable " + identityEnv
	default:
		return nil
	}
	return &Error{Code: ExitUsage, Message: waitFlag + " creates its own key for a new secret and cannot be used together with " + other + noCode}
}

func parseWaitMinutes(raw string) (int, error) {
	minutes, err := protocol.ParseLifetimeMinutes(raw)
	if err != nil || minutes > protocol.Lifetime1Hour {
		return 0, &Error{Code: ExitUsage, Message: "--expires must be 15m (15) or 1h (60) with " + waitFlag + noCode, Err: err}
	}
	return minutes, nil
}

// catchInterrupt returns a context that the first termination signal cancels. After that, signals are no longer
// caught, so that the next one ends the process at once.
func catchInterrupt(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	sigs := transport.TerminationSignals()
	if len(sigs) == 0 {
		return ctx, cancel
	}
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, sigs...)
	go func() {
		defer signal.Stop(caught)
		select {
		case <-caught:
			cancel()
			time.Sleep(repeatedSignal)
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// sleep reports whether the whole time passed before ctx was canceled.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// isTemporary reports whether the same request may succeed later: after a network problem, 429, and 5xx.
func isTemporary(err error) bool {
	var transportErr *transport.Error
	var serverErr *client.ServerError
	switch {
	case errors.As(err, &transportErr):
		return true
	case errors.As(err, &serverErr):
		return serverErr.StatusCode == 429 || serverErr.StatusCode >= 500
	}
	return false
}

// withRetries repeats a request a few times after temporary failures.
func withRetries[T any](ctx context.Context, request func() (T, error)) (T, error) {
	for delay := firstRetryDelay; ; delay *= 2 {
		result, err := request()
		if err == nil || !isTemporary(err) || delay > lastRetryDelay || !sleep(ctx, delay) {
			return result, err
		}
	}
}

// receiveWait gets a code for a new key pair, waits until someone sends a secret with the code, and receives it.
// The private key is only in memory, so everything that fails after the secret has arrived is final.
func (a *App) receiveWait(ctx context.Context, origin string, minutes int, targets receiveTargets) error {
	key, publicKey, err := recipient.NewTemporaryKey()
	if err != nil {
		return &Error{Code: ExitCrypto, Message: err.Error() + noCode, Err: err}
	}
	defer key.Wipe()
	token, err := crypto.GenerateSessionToken()
	if err != nil {
		return &Error{Code: ExitCrypto, Message: err.Error() + noCode, Err: err}
	}
	session, err := crypto.GenerateSessionToken()
	if err != nil {
		return &Error{Code: ExitCrypto, Message: err.Error() + noCode, Err: err}
	}

	ctx, stop := catchInterrupt(ctx)
	defer stop()
	wait, err := a.client().CreateWait(ctx, origin, publicKey, token, minutes)
	if err != nil {
		if ctx.Err() != nil {
			return errInterrupted
		}
		return &Error{Code: ClassifyError(err), Message: "could not get a code: " + err.Error() + "; no secret can be received", Err: err}
	}
	deadline := time.Now().Add(time.Duration(minutes) * time.Minute)
	// The fingerprint is that of the key made above, never of anything from the server.
	address := protocol.WaitAddress{Code: wait.Code, Fingerprint: protocol.Fingerprint(publicKey)}
	fmt.Fprintf(a.stderr(), "Code: %s\nIt works for one secret, until %s. The sender runs:\n\n  secrex send --to-code %s%s\n\nWaiting for the secret. Press Ctrl+C to stop.\n",
		address, formatExpiryISO(wait.ExpiresAt), address, hostArg(origin))

	claimed := false // whether a claim was sent, with any result
	res, err := a.receiveArrived(ctx, wait, key, session, deadline, &claimed)
	if err != nil {
		return a.abandonWait(wait, address, res, claimed, err)
	}
	defer res.Bundle.Wipe()
	a.printSender(res.From)

	saved, saveErr := a.saveReceived(ctx, res, targets)
	// Nothing can open the content on the server from now on, whether everything was saved or not. An interrupt
	// must not prevent that it is deleted, but the next one ends the process.
	endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endTimeout)
	defer cancel()
	endErr := a.client().End(endCtx, client.EndInput{Origin: res.Origin, ID: res.ID, Session: res.Session})
	if endErr != nil {
		fmt.Fprintf(a.stderr(), "Note: the server could not be told to delete the secret now: %v. It deletes the secret by itself when the session expires, at %s.\n",
			endErr, formatExpiryISO(res.ExpiresAt))
	}
	if saveErr != nil {
		if endErr == nil {
			fmt.Fprintln(a.stderr(), deletedFromServer)
		}
		return saveErr
	}
	attachments := len(res.Bundle.Files)
	if res.Bundle.Archive != nil {
		attachments = 1
	}
	ending := " Reading session ended and destroyed."
	if endErr != nil {
		ending = ""
	}
	fmt.Fprintf(a.stderr(), "Decrypted secret (text: %d bytes, attachments: %d, saved: %d).%s\n", len(res.Bundle.Text), attachments, saved, ending)
	if endErr == nil {
		fmt.Fprintln(a.stderr(), deletedFromServer)
	}
	return nil
}

// receiveArrived waits for the secret, decrypts its key, and only then claims it.
func (a *App) receiveArrived(ctx context.Context, wait client.Wait, key *recipient.PrivateKeys, session string, deadline time.Time, claimed *bool) (client.ReceiveResult, error) {
	var none client.ReceiveResult
	id, err := a.pollUntilReady(ctx, wait, deadline)
	if err != nil {
		return none, err
	}
	fmt.Fprintln(a.stderr(), "The secret has arrived.")

	envelope, err := withRetries(ctx, func() ([]byte, error) { return a.client().Unlock(ctx, wait.Origin, id) })
	switch {
	case ctx.Err() != nil:
		return none, errInterrupted
	case err != nil:
		return none, &Error{Code: ClassifyError(err), Message: "the secret could not be opened: " + err.Error() + "." + askForMore, Err: err}
	case envelope == nil:
		return none, &Error{Code: ExitServer, Message: "the secret is no longer available: it was cancelled, opened, or has expired." + askForMore}
	}
	master, err := recipient.OpenEnvelope(envelope, []*recipient.PrivateKeys{key})
	if err != nil {
		reason := err.Error()
		if errors.Is(err, recipient.ErrNoMatch) {
			reason = "it was not encrypted for this command"
		}
		return none, &Error{Code: ExitCrypto, Message: "the secret cannot be decrypted: " + reason + notOpened + "." + askForMore, Err: err}
	}
	defer crypto.Wipe(master)
	if ctx.Err() != nil {
		return none, errInterrupted
	}

	// The server gives the content again to the same session, so a lost response does not lose the secret.
	*claimed = true
	res, err := withRetries(ctx, func() (client.ReceiveResult, error) {
		return a.client().Receive(ctx, client.ReceiveInput{
			Origin: wait.Origin, ID: id, Session: session, Master: master, RecipientEnvelope: envelope,
		})
	})
	if err == nil {
		return res, nil
	}
	reason, code := err.Error(), ClassifyError(err)
	if ctx.Err() != nil {
		reason, code = "interrupted", ExitInterrupted
	}
	return client.ReceiveResult{ID: id, Session: session}, &Error{
		Code:    code,
		Message: "the secret could not be received: " + reason + ". Nothing was saved. " + keyIsGone + askForMore,
		Err:     err,
	}
}

// pollUntilReady returns the ID of the secret that arrives. The server decides when the code has expired. The
// deadline is only for a server that does not answer.
func (a *App) pollUntilReady(ctx context.Context, wait client.Wait, deadline time.Time) (string, error) {
	delay := pollInterval()
	for failures := 0; ; {
		if !sleep(ctx, delay) {
			return "", errInterrupted
		}
		pollCtx, cancel := context.WithTimeout(ctx, pollTimeout)
		id, err := a.client().PollWait(pollCtx, wait)
		cancel()
		var serverErr *client.ServerError
		switch {
		case ctx.Err() != nil:
			return "", errInterrupted
		case err == nil && id != "":
			return id, nil
		case err == nil:
			failures = 0
			delay = pollInterval()
		case errors.As(err, &serverErr) && serverErr.StatusCode == 404:
			return "", &Error{Code: ExitServer, Message: "no secret was received: the code has expired or is no longer valid; run the command again for a new code", Err: err}
		case !isTemporary(err):
			return "", &Error{Code: ClassifyError(err), Message: "no secret was received: " + err.Error(), Err: err}
		default:
			if failures == 0 {
				fmt.Fprintf(a.stderr(), "Note: could not ask the server for the secret: %v. Trying again until the code expires.\n", err)
			}
			failures++
			delay = min(pollInterval()<<min(failures, 10), maxPollDelay)
			if serverErr != nil && serverErr.RetryAfter > 0 {
				delay = serverErr.RetryAfter
			}
		}
		left := time.Until(deadline.Add(pollGrace))
		if left <= 0 {
			if err == nil {
				err = &client.ServerError{StatusCode: 200, Message: "the server still reports the expired code as waiting"}
			}
			return "", &Error{Code: ClassifyError(err), Message: "no secret was received before the code expired: " + err.Error(), Err: err}
		}
		delay = min(delay, left) // a last request, even if the server asks for a longer pause
	}
}

// abandonWait makes the code useless after a failure or an interrupt, as far as that is possible in a short time.
// If the secret was claimed or may have been, it also deletes the content, which nobody can read anymore.
func (a *App) abandonWait(wait client.Wait, address protocol.WaitAddress, res client.ReceiveResult, claimed bool, cause error) error {
	var serverErr *client.ServerError
	if !claimed && errors.As(cause, &serverErr) && serverErr.StatusCode == 404 && client.IsCodeUnavailable(serverErr) {
		return cause // the server has no record of the code anymore
	}
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	if claimed {
		_ = a.client().End(ctx, client.EndInput{Origin: wait.Origin, ID: res.ID, Session: res.Session})
	}
	if err := a.client().CancelWait(ctx, wait); err != nil {
		fmt.Fprintf(a.stderr(), "Note: the code %s could not be cancelled: %v. It expires by itself.\n", address, err)
	} else {
		fmt.Fprintf(a.stderr(), "The code %s is no longer valid.\n", address)
	}
	return cause
}
