package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const (
	maxControlFileBytes int64 = 4096
	maxTitleFileBytes   int64 = 4096
	// maxSessionFileBytes has room for a recipient envelope.
	maxSessionFileBytes int64 = 65536
)

// App encapsulates the Secrex CLI command dispatcher and I/O streams.
type App struct {
	Client *client.Client
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	// menu says that the command was started from the menu of 'secrex -it'.
	menu bool
	// plainInput says that the menu cannot read single keys from the terminal. Esc then has no function, and text cannot
	// be typed.
	plainInput bool
	// typedPaths are the paths that the user typed in the menu. They are never shown.
	typedPaths []string
	// sendOnlySeen says that 'secrex status' found a token that can only send.
	sendOnlySeen bool
}

// NewApp creates a CLI App backed by the given Transport (or transport.New if nil).
func NewApp(t transport.Transport) *App {
	return &App{
		Client: client.New(t),
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
}

func (a *App) stdout() io.Writer {
	if a != nil && a.Stdout != nil {
		return a.Stdout
	}
	return os.Stdout
}

func (a *App) stderr() io.Writer {
	if a != nil && a.Stderr != nil {
		return a.Stderr
	}
	return os.Stderr
}

func (a *App) stdin() io.Reader {
	if a != nil && a.Stdin != nil {
		return a.Stdin
	}
	return os.Stdin
}

func (a *App) client() *client.Client {
	if a != nil && a.Client != nil {
		return a.Client
	}
	return client.New(nil)
}

type stringListFlag []string

func (s *stringListFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringListFlag) Set(val string) error {
	*s = append(*s, val)
	return nil
}

// Run executes the CLI command specified by args and returns a documented exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		a.printRootHelp(a.stderr())
		return ExitUsage
	}
	if args[0] == interactiveCommand {
		return a.runInteractive(ctx, args[1:])
	}

	if args[0] == updateFlag || args[0] == "update" { // which reads no credential
		return a.handleResult(a.runUpdate(ctx, args[1:]))
	}

	env := takeSecretEnv()

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help":
		a.printRootHelp(a.stdout())
		return ExitOK
	case "help":
		return a.runHelp(rest)
	case "init":
		return a.handleResult(a.runInit(ctx, rest, env))
	case "inbox":
		return a.handleResult(a.runInbox(ctx, rest, env))
	case "send":
		return a.handleResult(a.runSend(ctx, rest, env))
	case "receive":
		return a.handleResult(a.runReceive(ctx, rest, env))
	case "end":
		return a.handleResult(a.runEnd(ctx, rest))
	case "revoke":
		return a.handleResult(a.runRevoke(ctx, rest))
	case "keygen":
		return a.handleResult(a.runKeygen(ctx, rest))
	case "key":
		return a.handleResult(a.runKey(ctx, rest, env))
	case "pin":
		return a.handleResult(a.runPin(rest))
	case "token":
		return a.handleResult(a.runToken(rest))
	case "status":
		return a.handleResult(a.runStatus(ctx, rest, env))
	case "verify-release":
		return a.handleResult(a.runVerifyRelease(rest))
	case "version", "--version":
		return a.handleResult(a.runVersion(rest))
	default:
		fmt.Fprintf(a.stderr(), "error: unknown command (run 'secrex --help' for usage)\n")
		return ExitUsage
	}
}

func (a *App) handleResult(err error) int {
	if err == nil {
		return ExitOK
	}
	code := ClassifyError(err)
	fmt.Fprintf(a.stderr(), "error: %s\n%s", a.hidePaths(err.Error()), skewHint(err))
	return code
}

func (a *App) runHelp(args []string) int {
	if len(args) == 0 {
		a.printRootHelp(a.stdout())
		return ExitOK
	}
	if len(args) > 1 {
		fmt.Fprintf(a.stderr(), "error: help accepts at most one subcommand\n")
		return ExitUsage
	}
	switch args[0] {
	case "init":
		a.printInitHelp(a.stdout())
		return ExitOK
	case "inbox":
		a.printInboxHelp(a.stdout())
		return ExitOK
	case "send":
		a.printSendHelp(a.stdout())
		return ExitOK
	case "receive":
		a.printReceiveHelp(a.stdout())
		return ExitOK
	case "end":
		a.printEndHelp(a.stdout())
		return ExitOK
	case "revoke":
		a.printRevokeHelp(a.stdout())
		return ExitOK
	case "keygen":
		a.printKeygenHelp(a.stdout())
		return ExitOK
	case "key":
		a.printKeyHelp(a.stdout())
		return ExitOK
	case "pin":
		a.printPinHelp(a.stdout())
		return ExitOK
	case "token":
		a.printTokenHelp(a.stdout())
		return ExitOK
	case "status":
		a.printStatusHelp(a.stdout())
		return ExitOK
	case "verify-release":
		a.printVerifyReleaseHelp(a.stdout())
		return ExitOK
	case "update":
		a.printUpdateHelp(a.stdout())
		return ExitOK
	case "version":
		a.printVersionHelp(a.stdout())
		return ExitOK
	case interactiveCommand:
		a.printInteractiveHelp(a.stdout())
		return ExitOK
	default:
		fmt.Fprintf(a.stderr(), "error: unknown help topic (use init, send, inbox, receive, status, token, key, pin, keygen, end, revoke, verify-release, update, version, or -it)\n")
		return ExitUsage
	}
}

func parseFlags(fs *flag.FlagSet, args []string, subcmd string) error {
	fs.SetOutput(io.Discard)
	fs.Var(&refusedFlag{message: oidcRuleFlag + " is not accepted anymore" + removedOIDC}, strings.TrimLeft(oidcRuleFlag, "-"), "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		message := fmt.Sprintf("invalid flags for %s (run 'secrex %s --help' for usage)", subcmd, subcmd)
		fs.VisitAll(func(f *flag.Flag) {
			if refused, ok := f.Value.(*refusedFlag); ok && refused.used {
				message = refused.message
			}
		})
		return &Error{Code: ExitUsage, Message: message, Err: err}
	}
	switch subcmd {
	case "version", "verify-release", "update": // which use no credential
	default:
		if err := checkRemovedOIDC(); err != nil {
			return err
		}
	}
	if fs.NArg() > 0 {
		// Never echo the arguments: they may be a part of the secret.
		if subcmd == "send" {
			return &Error{Code: ExitUsage, Message: "send does not accept positional arguments; put the text for --message in quotes"}
		}
		switch subcmd {
		case "init":
			return &Error{Code: ExitUsage, Message: "init does not accept positional arguments; the setup code is typed when asked, or read from " + setupCodeEnv + " or stdin"}
		case "keygen":
			return &Error{Code: ExitUsage, Message: "keygen does not accept positional arguments; the text for --message is typed when asked, or read from stdin"}
		case "inbox":
			return &Error{Code: ExitUsage, Message: "inbox does not accept positional arguments; use --from <text> to filter by sender"}
		case interactiveCommand:
			return &Error{Code: ExitUsage, Message: "secrex -it accepts only --host (run 'secrex -it --help' for usage)"}
		case "status", "version", "update":
			return &Error{Code: ExitUsage, Message: subcmd + " does not accept positional arguments"}
		}
		return &Error{
			Code:    ExitUsage,
			Message: fmt.Sprintf("%s does not accept positional arguments; pass sensitive values via --*-file or stdin", subcmd),
		}
	}
	return nil
}

func checkSingleStdin(paths ...string) error {
	count := 0
	for _, p := range paths {
		if p == "-" {
			count++
		}
	}
	if count > 1 {
		return &Error{
			Code:    ExitUsage,
			Message: "at most one input flag may read from stdin ('-')",
		}
	}
	return nil
}

func validateDistinctOutputPaths(paths ...string) error {
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		abs, err := filesafe.ValidatePrivateOutputPath(p)
		if err != nil {
			return &Error{Code: ExitFile, Message: err.Error(), Err: err}
		}
		key := strings.ToLower(abs)
		if _, dup := seen[key]; dup {
			return &Error{Code: ExitUsage, Message: "output file flags must specify distinct destination paths"}
		}
		seen[key] = struct{}{}
	}
	return nil
}

func formatExpiryISO(unixMs int64) string {
	if unixMs <= 0 {
		return "unknown"
	}
	return time.UnixMilli(unixMs).UTC().Format(time.RFC3339)
}

func (a *App) runSend(ctx context.Context, args []string, env secretEnv) error {
	return a.send(ctx, args, env, nil)
}

// send runs 'secrex send'. The menu passes a text that was already typed, which is then the text of the secret.
func (a *App) send(ctx context.Context, args []string, env secretEnv, typedText []byte) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	var messages stringListFlag
	fs.Var(&messages, "message", "")
	messageFile := fs.String("message-file", "", "")
	titleFile := fs.String("title-file", "", "")
	expiresFlag := fs.String("expires", "7d", "")
	urlOut := fs.String("url-out", "", "")
	passwordOut := fs.String("password-out", "", "")
	revokeOut := fs.String("revoke-out", "", "")
	jsonOut := fs.Bool("json", false, "")
	var attachPaths stringListFlag
	fs.Var(&attachPaths, "attach", "")
	var emailFlags stringListFlag
	fs.Var(&emailFlags, "email-to", "")
	emailRecipient := fs.Bool("email", false, "")
	keyFile := fs.String("key-file", "", "")
	var toKeys stringListFlag
	fs.Var(&toKeys, "to-key", "")
	fs.Var(&refusedFlag{message: removedToGitHub}, "to-github", "")
	var toCodes, toEmails stringListFlag
	fs.Var(&toCodes, "to-code", "")
	fs.Var(&toEmails, "to", "")
	var expect stringListFlag
	fs.Var(&expect, "expect-fingerprint", "")
	refuseKeyFlag(fs)

	if err := parseFlags(fs, args, "send"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printSendHelp(a.stdout())
			return nil
		}
		return err
	}
	if err := env.checkRemoved(); err != nil {
		return err
	}

	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}
	lifetime, err := protocol.ParseLifetimeMinutes(*expiresFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}
	if len(messages) > 0 {
		switch {
		case len(messages) > 1:
			return &Error{Code: ExitUsage, Message: "--message can be given only once"}
		case *messageFile != "":
			return &Error{Code: ExitUsage, Message: "--message and --message-file cannot be used together"}
		case messages[0] == "":
			return &Error{Code: ExitUsage, Message: "the text given with --message is empty; no secret was created"}
		case len(messages[0]) > crypto.MaxTextBytes:
			return &Error{Code: ExitUsage, Message: "secret text exceeds maximum allowed size (12,000 bytes)"}
		}
	}
	keys := keySource{file: *keyFile, fileGiven: flagGiven(fs, "key-file"), env: env.key, consequence: nothingCreated}
	recipients := recipientKeys(toKeys)
	fromServer := serverKeys{codes: toCodes, emails: toEmails, expect: expect}
	switch {
	case *emailRecipient && len(emailFlags) > 0:
		return &Error{Code: ExitUsage, Message: "Use either --email or --email-to, not both."}
	case *emailRecipient && len(toEmails) == 0:
		return &Error{Code: ExitUsage, Message: "--email requires --to <email>. Use --email-to <address> for other modes."}
	}
	if err := fromServer.check(fs, recipients, keys); err != nil {
		return err
	}
	if lifetime, err = fromServer.lifetime(lifetime, flagGiven(fs, "expires")); err != nil {
		return err
	}
	if err := recipients.check(keys, flagGiven(fs, "password-out")); err != nil {
		return err
	}
	if keys.given() && *passwordOut != "" {
		return &Error{Code: ExitUsage, Message: "--password-out is only for the random password and cannot be used together with " + keys.name() + nothingCreated}
	}
	if len(attachPaths) > 1 {
		return &Error{Code: ExitUsage, Message: "--attach can be given only once; to send several files, put them in a folder and attach the folder" + nothingCreated}
	}
	if len(attachPaths) == 1 && (attachPaths[0] == "" || attachPaths[0] == "-") {
		return &Error{Code: ExitUsage, Message: "--attach requires the path of a local file or folder" + nothingCreated}
	}
	// Without any content, a user at a terminal can type the text.
	var typedInput *os.File
	if len(messages) == 0 && *messageFile == "" && len(attachPaths) == 0 && typedText == nil {
		if *keyFile == "-" {
			return &Error{Code: ExitUsage, Message: keyFlag + " - uses stdin, so the text cannot come from there; use --message-file <path>, --message, or --attach as well" + nothingCreated}
		}
		if *titleFile != "-" {
			typedInput = a.interactiveInput()
		}
		if typedInput == nil {
			return &Error{Code: ExitUsage, Message: "provide --message-file <path|-> and/or --attach <path>"}
		}
	}
	if err := checkSingleStdin(*messageFile, *titleFile, *keyFile); err != nil {
		return err
	}
	if err := validateDistinctOutputPaths(*urlOut, *passwordOut, *revokeOut); err != nil {
		return err
	}
	emailTo, err := parseEmailTo(emailFlags)
	if err != nil {
		return err
	}
	emailFlag := "--email-to"
	if *emailRecipient {
		emailTo, emailFlag = fromServer.email, "--email"
	}

	var publicKeySet *recipient.PublicKeys
	if recipients.given() {
		if publicKeySet, err = recipients.read(); err != nil {
			return err
		}
	}

	// Resolve the credentials before reading any input. A broken token file must not fall back to guest.
	var token sendToken
	if !env.guest {
		if token, err = a.resolveToken(origin, env.token, nothingCreated); err != nil {
			return err
		}
	}
	if token.value == "" {
		if emailTo != "" {
			return needsAccountError(emailFlag+" requires an API token", origin)
		}
		if keys.given() {
			return needsAccountError(keys.name()+" is a preset key, which requires an API token", origin)
		}
	}

	var key []byte
	if keys.given() {
		if key, err = a.readPresetKey(keys); err != nil {
			return err
		}
		defer crypto.Wipe(key)
	}

	kind := randomPassword
	if key != nil {
		kind = presetKey
	}
	var master, envelope []byte
	defer func() { crypto.Wipe(master) }()
	// The public keys are complete and known to fit before any content is read.
	if fromServer.given() {
		if publicKeySet, err = fromServer.fetch(ctx, a, origin, token); err != nil {
			return err
		}
	}
	if publicKeySet != nil {
		kind = publicKeys
		if master, envelope, err = publicKeySet.NewEnvelope(); err != nil {
			return &Error{Code: ExitUsage, Message: err.Error() + nothingCreated, Err: err}
		}
	}

	textBytes := typedText
	if len(messages) > 0 {
		textBytes = []byte(messages[0])
		defer crypto.Wipe(textBytes)
	} else if *messageFile != "" {
		textBytes, err = filesafe.ReadLimitedInput(*messageFile, a.stdin(), crypto.MaxTextBytes)
		if err != nil {
			if errors.Is(err, filesafe.ErrInputTooLarge) {
				return &Error{Code: ExitUsage, Message: "secret text exceeds maximum allowed size (12,000 bytes)", Err: err}
			}
			return &Error{Code: ExitFile, Message: "failed to read message file", Err: err}
		}
		defer crypto.Wipe(textBytes)
	}

	var titleBytes []byte
	if *titleFile != "" {
		titleBytes, err = filesafe.ReadLimitedInput(*titleFile, a.stdin(), maxTitleFileBytes)
		if err != nil {
			if errors.Is(err, filesafe.ErrInputTooLarge) {
				return &Error{Code: ExitUsage, Message: "title exceeds maximum allowed length", Err: err}
			}
			return &Error{Code: ExitFile, Message: "failed to read title file", Err: err}
		}
		defer crypto.Wipe(titleBytes)
	}

	if typedInput != nil || a.menu {
		// Find every problem that can be known now before the user types the text. The menu does not show a password that
		// was to be saved in a file.
		if _, err := crypto.NormalizeTitle(string(titleBytes)); err != nil {
			return err
		}
		if err := filesafe.ProbeOutputFiles(*urlOut, *passwordOut, *revokeOut); err != nil {
			return &Error{Code: ExitFile, Message: "cannot write output file " + err.Error(), Err: err}
		}
	}
	if typedInput != nil {
		textBytes, err = a.readTypedText(typedInput, textPrompt, false)
		if err != nil {
			return err
		}
		defer crypto.Wipe(textBytes)
	}

	var attachment []byte
	if len(attachPaths) > 0 {
		if attachment, err = a.packAttachment(attachPaths[0]); err != nil {
			return err
		}
		defer crypto.Wipe(attachment)
	}

	if emailTo != "" {
		var stop context.CancelFunc
		ctx, stop = catchTermination(ctx)
		defer stop()
	}

	keyCheck := ""
	if key != nil {
		if keyCheck, err = a.presetKeyCheck(ctx, origin, token, key); err != nil {
			return err
		}
	}

	// The server can list the secret in the inbox of the recipient only if it knows the sender.
	inboxEmail := ""
	if token.value != "" {
		inboxEmail = fromServer.email
	}
	inboxAttempted := inboxEmail != ""

	res, err := a.client().Send(ctx, client.SendInput{
		Origin:           origin,
		Title:            string(titleBytes),
		Text:             string(textBytes),
		Archive:          attachment,
		ExpiresInMinutes: lifetime,
		APIToken:         token.value,
		Key:              key,
		KeyCheck:         keyCheck,

		Master:            master,
		RecipientEnvelope: envelope,
		WaitCode:          fromServer.code,
		RecipientEmail:    inboxEmail,
	})
	if err != nil {
		if key != nil && client.IsPresetKeyMismatch(err) {
			return presetKeyMismatchError(keys, err)
		}
		if token.value != "" && isRejectedToken(err) {
			return rejectedTokenError(token, err)
		}
		if client.IsPresetKeyLimit(err) {
			return &Error{Code: ExitServer, Message: err.Error() + nothingCreated, Err: err}
		}
		if fromServer.given() {
			return fromServer.explainRefused(err, attachment != nil, inboxAttempted)
		}
		if kind == publicKeys {
			return explainRefusedRecipients(err, attachment != nil)
		}
		if attachment != nil {
			return explainRefusedAttachment(err)
		}
		return err
	}

	saved, saveErr := saveSendOutputs(res, *urlOut, *passwordOut, *revokeOut)
	if a.menu {
		return a.finishSend(ctx, createdSecret{
			res: res, saved: saved, saveErr: saveErr, passwordToFile: *passwordOut != "", revokeWanted: *revokeOut != "", kind: kind, token: token, emailTo: emailTo,
			inboxAttempted: inboxAttempted, toEmail: fromServer.email != "", toCode: fromServer.code != "",
		})
	}
	if saveErr != nil && emailTo == "" {
		return saveErr
	}

	if *jsonOut {
		outObj := struct {
			URL        string `json:"url"`
			ID         string `json:"id"`
			ExpiresAt  int64  `json:"expiresAt"`
			Revocable  bool   `json:"revocable"`
			Password   string `json:"password,omitempty"`
			RevokeCode string `json:"revokeCode,omitempty"`
			// Present instead of the password if the sender provided the key.
			KeyProvided bool `json:"keyProvided,omitempty"`
			// Present instead of the password if the secret was encrypted for public keys: how many of each type.
			// Not present with --to, because the number of keys would show whether the address has an account.
			PublicKeys map[string]int `json:"publicKeys,omitempty"`
			// Present only with --to: whether the server was asked to list the secret in the inbox of the recipient.
			// It says nothing about the result, which the server does not tell.
			InboxAttempted *bool `json:"inboxAttempted,omitempty"`
			// Present only with --email-to or --email.
			Email *client.EmailStatus `json:"email,omitempty"`
		}{
			URL:       res.ShareURL,
			ID:        res.ID,
			ExpiresAt: res.ExpiresAt,
			Revocable: res.Revocable,

			KeyProvided: key != nil,
		}
		switch {
		case fromServer.email != "":
			outObj.InboxAttempted = &inboxAttempted
		case kind == publicKeys:
			outObj.PublicKeys = publicKeySet.Counts()
		}
		if !saved.password {
			outObj.Password = res.Password
		}
		if !saved.revoke && res.Revocable {
			outObj.RevokeCode = res.RevokeCode
		}
		var outcome emailOutcome
		if emailTo != "" {
			outcome = a.emailShare(ctx, res, emailTo, token, kind, saveErr)
			outObj.Email = &outcome.status
		}
		enc := json.NewEncoder(a.stdout())
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(outObj); err != nil {
			if emailTo != "" {
				// Elsewhere, stderr may be a log that others can read.
				if !isTerminalWriter(a.stderr()) {
					return lostOutputError(outcome, kind, saved.password, err)
				}
				// Do not lose the only copy of the secret's link, password, and revoke code.
				enc = json.NewEncoder(a.stderr())
				enc.SetEscapeHTML(false)
				_ = enc.Encode(outObj)
				return &Error{Code: ExitEmail, Message: "failed to write JSON output to stdout; it was written to stderr instead", Err: err}
			}
			return &Error{Code: ExitFile, Message: "failed to write JSON output", Err: err}
		}
		return outcome.err
	}

	if saved.url {
		fmt.Fprintf(a.stdout(), "Share URL:   saved to %s (0600)\n", *urlOut)
	} else {
		fmt.Fprintf(a.stdout(), "Share URL:   %s\n", res.ShareURL)
	}
	fmt.Fprintf(a.stdout(), "Expires at:  %s\n", formatExpiryISO(res.ExpiresAt))
	switch {
	case fromServer.email != "":
		// The number of keys would show whether the address has an account.
		fmt.Fprintf(a.stdout(), "Public keys: provided by the server (%s)\n", recipient.TypePostQuantum)
	case kind == publicKeys:
		fmt.Fprintf(a.stdout(), "Public keys: %s\n", publicKeySet.Summary())
	case key != nil:
		fmt.Fprintf(a.stdout(), "Key: the one you provided\n")
	case saved.password:
		fmt.Fprintf(a.stdout(), "Password:    saved to %s (0600)\n", *passwordOut)
	default:
		fmt.Fprintf(a.stdout(), "Password:    %s\n", res.Password)
	}
	if res.Revocable {
		if saved.revoke {
			fmt.Fprintf(a.stdout(), "Revoke code: saved to %s (0600)\n", *revokeOut)
		} else {
			fmt.Fprintf(a.stdout(), "Revoke code: %s\n", res.RevokeCode)
		}
	} else {
		fmt.Fprintf(a.stdout(), "Revoke code: unavailable on server\n")
	}
	fmt.Fprintf(a.stdout(), "Secret ID:   %s\n", res.ID)
	a.printInboxResult(inboxAttempted, fromServer.email != "", emailTo != "")
	if fromServer.code != "" {
		a.printCodeHandover(res)
		return nil
	}
	if emailTo == "" {
		a.printHandover(res, saved, *passwordOut, "", kind)
		return nil
	}
	// The secret's details are already shown, so nothing that happens to the email can lose them.
	outcome := a.emailShare(ctx, res, emailTo, token, kind, saveErr)
	a.printEmailOutcome(emailTo, outcome, kind)
	a.printHandover(res, saved, *passwordOut, outcome.status, kind)
	return outcome.err
}

// printInboxResult shows for --to whether the server was asked to list the secret in the inbox of the recipient, and why
// no email is sent.
func (a *App) printInboxResult(attempted, toEmail, emailed bool) {
	switch {
	case attempted:
		fmt.Fprintf(a.stdout(), "Inbox:    Queued if recipient has an active account with a published key.\n")
		if !emailed {
			fmt.Fprintf(a.stdout(), "Email:    not sent (add --email to email the ID)\n")
		}
	case toEmail:
		fmt.Fprintf(a.stdout(), "Inbox:    Not queued (anonymous send). Share this ID with the recipient.\n")
		fmt.Fprintf(a.stdout(), "Email:    not sent (no API token)\n")
	}
}

func (a *App) runReceive(ctx context.Context, args []string, env secretEnv) error {
	return a.receive(ctx, args, env, nil)
}

// receive runs 'secrex receive'. The menu passes the password from a link that was typed at a hidden prompt.
func (a *App) receive(ctx context.Context, args []string, env secretEnv, linkPassword []byte) error {
	fs := flag.NewFlagSet("receive", flag.ContinueOnError)
	urlFile := fs.String("url-file", "", "")
	keyFile := fs.String("key-file", "", "")
	fs.StringVar(keyFile, "password-file", "", "")
	sessionFile := fs.String("session-file", "", "")
	hostFlag := fs.String("host", "", "")
	outFile := fs.String("out", "", "")
	useStdout := fs.Bool("stdout", false, "")
	titleOut := fs.String("title-out", "", "")
	attachmentsDir := fs.String("attachments-dir", "", "")
	sessionOut := fs.String("session-out", "", "")
	endAfter := fs.Bool("end", false, "")
	identityFile := fs.String("identity", "", "")
	wait := fs.Bool("wait", false, "")
	waitExpires := fs.String("expires", "15m", "")
	fs.Var(&refusedFlag{message: "--attachment" + removedAttachment + "use the ID in the email: secrex receive <ID>"}, "attachment", "")
	refuseKeyFlag(fs)

	flagArgs, positional := splitPositional(fs, args)
	if err := parseFlags(fs, flagArgs, "receive"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printReceiveHelp(a.stdout())
			return nil
		}
		return err
	}

	if err := env.checkRemoved(); err != nil {
		return err
	}
	waitMinutes := 0
	if *wait {
		if err := checkWaitFlags(fs, positional, env); err != nil {
			return err
		}
		var err error
		if waitMinutes, err = parseWaitMinutes(*waitExpires); err != nil {
			return err
		}
		if *outFile == "" && *titleOut == "" && *attachmentsDir == "" {
			*useStdout = true
		}
	} else if flagGiven(fs, "expires") {
		return &Error{Code: ExitUsage, Message: "receive accepts --expires only together with " + waitFlag}
	}
	if flagGiven(fs, "key-file") && flagGiven(fs, "password-file") {
		return &Error{Code: ExitUsage, Message: "--password-file is another name for " + keyFlag + "; use only one of them"}
	}
	keys := keySource{
		file:        *keyFile,
		fileGiven:   flagGiven(fs, "key-file") || flagGiven(fs, "password-file"),
		env:         env.key,
		consequence: notOpened,
	}
	identity := identitySource{file: *identityFile, fileGiven: flagGiven(fs, "identity"), env: env.identity}
	if keys.given() && identity.given() {
		return &Error{Code: ExitUsage, Message: keys.name() + " and " + identity.name() + " cannot be used together; keep only one of them" + notOpened}
	}

	var origin, id string
	if len(positional) > 0 {
		if len(positional) > 1 {
			return &Error{Code: ExitUsage, Message: "receive accepts only one ID or share link"}
		}
		if *urlFile != "" {
			return &Error{Code: ExitUsage, Message: "an ID or share link given as an argument cannot be combined with --url-file"}
		}
		target, err := parseReceiveTarget(positional[0])
		if err != nil {
			return err
		}
		origin, id = target.origin, target.id
		if *outFile == "" && *titleOut == "" && *attachmentsDir == "" && *sessionOut == "" {
			*useStdout = true
		}
	}

	if *outFile != "" && *useStdout {
		return &Error{Code: ExitUsage, Message: "--out and --stdout cannot be used together"}
	}
	if *endAfter && *sessionOut != "" {
		return &Error{Code: ExitUsage, Message: "--end and --session-out cannot be used together"}
	}
	if *outFile == "" && !*useStdout && *titleOut == "" && *attachmentsDir == "" && *sessionOut == "" {
		return &Error{
			Code:    ExitUsage,
			Message: "specify at least one explicit output target (--out, --stdout, --title-out, --attachments-dir, or --session-out)",
		}
	}
	if id == "" && *urlFile == "" && *sessionFile == "" && !*wait {
		return &Error{Code: ExitUsage, Message: "give an ID or share link, or use --url-file <path|->"}
	}
	if err := checkSingleStdin(*urlFile, *keyFile, *sessionFile, *identityFile); err != nil {
		return err
	}
	// Whether the key must be typed is known only after reading a link, which may contain it, and after asking
	// the server, because a private key may open the secret.
	stdinUsed := *urlFile == "-" || *sessionFile == "-"
	stdinError := &Error{Code: ExitUsage, Message: "cannot ask for the key, because stdin is already in use; use " + keyFlag + " <path> or " + keyEnv}

	var err error
	expectedOrigin := protocol.DefaultOrigin
	if *hostFlag != "" {
		expectedOrigin, err = protocol.ValidateHost(*hostFlag)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
		}
	}

	if err := validateDistinctOutputPaths(*outFile, *titleOut, *sessionOut); err != nil {
		return err
	}
	createDir := false
	if *attachmentsDir != "" {
		_, err := filesafe.CheckOutputDir(*attachmentsDir)
		if createDir = errors.Is(err, os.ErrNotExist); err != nil && !createDir {
			return &Error{Code: ExitFile, Message: "cannot use --attachments-dir: " + err.Error(), Err: err}
		}
	}

	if *wait {
		targets := receiveTargets{
			out:            *outFile,
			stdout:         *useStdout,
			titleOut:       *titleOut,
			attachmentsDir: *attachmentsDir,
			createDir:      createDir,
			once:           true,
		}
		// Find local problems before anyone can send a secret, which can then be received only once.
		if err := targets.check(); err != nil {
			return err
		}
		return a.receiveWait(ctx, expectedOrigin, waitMinutes, targets)
	}

	if id != "" && origin == "" {
		origin = expectedOrigin
	}

	var key []byte
	defer func() { crypto.Wipe(key) }()
	if len(linkPassword) > 0 {
		key = bytes.Clone(linkPassword)
	}
	if *urlFile != "" {
		rawURL, err := filesafe.ReadLimitedInput(*urlFile, a.stdin(), maxControlFileBytes)
		if err != nil {
			return &Error{Code: ExitFile, Message: "failed to read share URL file", Err: err}
		}
		link, err := protocol.ParseShareLink(string(rawURL))
		crypto.Wipe(rawURL)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
		}
		origin = link.Origin
		id = link.ID
		if link.FragmentPassword != "" {
			key = []byte(link.FragmentPassword)
		}
	}

	session := ""
	var envelope []byte
	if *sessionFile != "" {
		rawSession, err := filesafe.ReadLimitedInput(*sessionFile, a.stdin(), maxSessionFileBytes)
		if err != nil {
			return &Error{Code: ExitFile, Message: "failed to read session file", Err: err}
		}
		rec, fromJSON, err := protocol.ParseSessionInput(rawSession)
		crypto.Wipe(rawSession)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
		}
		session = rec.Session
		if rec.RecipientEnvelope != "" {
			if envelope, err = crypto.DecodeBase64URL(rec.RecipientEnvelope); err != nil {
				return &Error{Code: ExitUsage, Message: "invalid session file", Err: err}
			}
		}
		if fromJSON {
			if origin == "" {
				origin = rec.Origin
				id = rec.ID
			} else if origin != rec.Origin || id != rec.ID {
				return &Error{Code: ExitUsage, Message: "session file does not match share URL origin or secret id"}
			}
		}
	}

	if origin == "" || id == "" {
		return &Error{Code: ExitUsage, Message: "--url-file <path|-> is required to identify the secret"}
	}
	if origin != expectedOrigin {
		if *hostFlag != "" {
			return &Error{Code: ExitUsage, Message: "--host does not match the share URL host"}
		}
		return &Error{
			Code:    ExitUsage,
			Message: fmt.Sprintf("share URL host does not match default host (%s); pass --host <hostname> to target another HTTPS Secrex server", protocol.DefaultHost),
		}
	}

	if key != nil && keys.given() {
		return &Error{Code: ExitUsage, Message: "the share URL already contains the password; do not provide " + keys.name() + " as well"}
	}
	if key != nil && identity.given() {
		return &Error{Code: ExitUsage, Message: "the share URL already contains the password; do not provide " + identity.name() + " as well"}
	}
	askKey := key == nil && (!keys.given() || (*keyFile == "-" && a.stdinIsTerminal()))
	tryIdentity := key == nil && !keys.given()
	if askKey && stdinUsed && !tryIdentity {
		return stdinError
	}
	if keys.given() && !askKey {
		if key, err = a.readKey(keys); err != nil {
			return err
		}
	}

	var chosenIdentity *recipient.PrivateKeys
	if identity.given() {
		if chosenIdentity, err = a.readIdentity(identity); err != nil {
			return err
		}
		defer chosenIdentity.Wipe()
	}

	targets := receiveTargets{
		out:            *outFile,
		stdout:         *useStdout,
		titleOut:       *titleOut,
		attachmentsDir: *attachmentsDir,
		createDir:      createDir,
		sessionOut:     *sessionOut,
		sessionFile:    *sessionFile,
		end:            *endAfter,
	}
	// The secret can be read only once, so find local problems before claiming it.
	if err := targets.check(); err != nil {
		return err
	}

	input := client.ReceiveInput{
		Origin:  origin,
		ID:      id,
		Key:     key,
		Session: session,
	}
	if tryIdentity {
		if err := a.openWithIdentity(ctx, &input, envelope, identity, chosenIdentity); err != nil {
			return err
		}
		defer crypto.Wipe(input.Master)
		askKey = input.Master == nil
		if askKey && stdinUsed {
			return stdinError
		}
	}
	var res client.ReceiveResult
	if askKey {
		res, err = a.receiveWithTypedKey(ctx, input)
	} else {
		res, err = a.client().Receive(ctx, input)
		if client.IsUnavailable(err) && keys.given() && !keys.fileGiven {
			err = &Error{Code: ExitServer, Message: err.Error() + " The key came from " + keyEnv + "; unset it to type the key instead.", Err: err}
		}
		if client.IsUnavailable(err) && input.Master != nil {
			err = &Error{Code: ExitServer, Message: err.Error() + " Your private key matches, so the secret was opened or cancelled, or has expired.", Err: err}
		}
	}
	if err != nil {
		if res.Session != "" {
			return a.keepUnreadSession(res, targets, err)
		}
		return explainUnopened(err)
	}
	defer res.Bundle.Wipe()
	a.printSender(res.From)

	attachments := len(res.Bundle.Files)
	if res.Bundle.Archive != nil {
		attachments = 1
		// The server keeps the attachment only until it has been read, unless the user wants the session.
		if *sessionOut == "" {
			targets.end = true
		}
	}
	savedAttachments, err := a.saveReceived(ctx, res, targets)
	if err != nil {
		return err
	}

	if targets.end {
		err := a.client().End(ctx, client.EndInput{
			Origin:  res.Origin,
			ID:      res.ID,
			Session: res.Session,
		})
		if err != nil && *endAfter {
			return err
		}
		if err == nil {
			fmt.Fprintf(
				a.stderr(),
				"Decrypted secret (text: %d bytes, attachments: %d, saved: %d). Reading session ended and destroyed.\n",
				len(res.Bundle.Text),
				attachments,
				savedAttachments,
			)
			fmt.Fprintln(a.stderr(), deletedFromServer)
			return nil
		}
		fmt.Fprintf(a.stderr(), "Note: everything was saved, but the server could not be told to delete the secret now: %v. It deletes the secret by itself when the session expires.\n", err)
	}

	fmt.Fprintf(
		a.stderr(),
		"Decrypted secret (text: %d bytes, attachments: %d, saved: %d). Session expires at %s.\n",
		len(res.Bundle.Text),
		attachments,
		savedAttachments,
		formatExpiryISO(res.ExpiresAt),
	)
	return nil
}

func (a *App) runEnd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("end", flag.ContinueOnError)
	sessionFile := fs.String("session-file", "", "")
	urlFile := fs.String("url-file", "", "")
	hostFlag := fs.String("host", "", "")

	if err := parseFlags(fs, args, "end"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printEndHelp(a.stdout())
			return nil
		}
		return err
	}

	if *sessionFile == "" {
		return &Error{Code: ExitUsage, Message: "--session-file <path|-> is required"}
	}
	if err := checkSingleStdin(*sessionFile, *urlFile); err != nil {
		return err
	}

	expectedOrigin := protocol.DefaultOrigin
	if *hostFlag != "" {
		var err error
		expectedOrigin, err = protocol.ValidateHost(*hostFlag)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
		}
	}

	rawSession, err := filesafe.ReadLimitedInput(*sessionFile, a.stdin(), maxSessionFileBytes)
	if err != nil {
		return &Error{Code: ExitFile, Message: "failed to read session file", Err: err}
	}
	rec, fromJSON, err := protocol.ParseSessionInput(rawSession)
	crypto.Wipe(rawSession)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}

	origin := rec.Origin
	id := rec.ID

	if *urlFile != "" {
		rawURL, err := filesafe.ReadLimitedInput(*urlFile, a.stdin(), maxControlFileBytes)
		if err != nil {
			return &Error{Code: ExitFile, Message: "failed to read share URL file", Err: err}
		}
		link, err := protocol.ParseShareLink(string(rawURL))
		crypto.Wipe(rawURL)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
		}
		if fromJSON && (origin != link.Origin || id != link.ID) {
			return &Error{Code: ExitUsage, Message: "session file does not match share URL origin or secret id"}
		}
		origin = link.Origin
		id = link.ID
	} else if !fromJSON {
		return &Error{Code: ExitUsage, Message: "--url-file <path|-> is required when --session-file contains only a raw session token"}
	}

	if origin != expectedOrigin {
		if *hostFlag != "" {
			return &Error{Code: ExitUsage, Message: "--host does not match the resolved secret host"}
		}
		return &Error{
			Code:    ExitUsage,
			Message: fmt.Sprintf("secret host does not match default host (%s); pass --host <hostname> to target another HTTPS Secrex server", protocol.DefaultHost),
		}
	}

	if err := a.client().End(ctx, client.EndInput{
		Origin:  origin,
		ID:      id,
		Session: rec.Session,
	}); err != nil {
		return err
	}

	fmt.Fprintf(a.stdout(), "Secret reading session ended and destroyed.\n")
	return nil
}

func (a *App) runRevoke(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("revoke", flag.ContinueOnError)
	revokeFile := fs.String("revoke-file", "", "")
	hostFlag := fs.String("host", "", "")

	if err := parseFlags(fs, args, "revoke"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printRevokeHelp(a.stdout())
			return nil
		}
		return err
	}

	if *revokeFile == "" {
		return &Error{Code: ExitUsage, Message: "--revoke-file <path|-> is required"}
	}

	expectedOrigin := protocol.DefaultOrigin
	if *hostFlag != "" {
		var err error
		expectedOrigin, err = protocol.ValidateHost(*hostFlag)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
		}
	}

	rawRevoke, err := filesafe.ReadLimitedInput(*revokeFile, a.stdin(), maxControlFileBytes)
	if err != nil {
		return &Error{Code: ExitFile, Message: "failed to read revoke file", Err: err}
	}
	origin, id, secret, fromJSON, err := protocol.ParseRevokeInput(rawRevoke, expectedOrigin)
	crypto.Wipe(rawRevoke)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}
	if fromJSON && origin != expectedOrigin {
		if *hostFlag != "" {
			return &Error{Code: ExitUsage, Message: "--host does not match the revoke file host"}
		}
		return &Error{
			Code:    ExitUsage,
			Message: fmt.Sprintf("revoke file host does not match default host (%s); pass --host <hostname> to target another HTTPS Secrex server", protocol.DefaultHost),
		}
	}

	if err := a.client().Revoke(ctx, client.RevokeInput{
		Origin: origin,
		ID:     id,
		Secret: secret,
	}); err != nil {
		return err
	}

	fmt.Fprintf(a.stdout(), "Unopened secret revoked.\n")
	return nil
}

func (a *App) printRootHelp(w io.Writer) {
	fmt.Fprint(w, `secrex - End-to-end encrypted one-time secrets

Usage:
  secrex <command> [flags]
  secrex help [command]
  secrex -it             Menu for people at a terminal, with the same groups

1 Send:
  send     Send text, a file, or a folder

2 Receive:
  receive  Open a secret by its ID or link, or wait with a code
  inbox    List the unread secrets for your account *

3 Account:
  status   Check the server, your API token, and this computer's key
  token    Save, check, or delete an API token *
  init     Connect this computer with a setup code from the website *
  key      List the public keys of your account *
  pin      Show or delete the fingerprints saved for send --to *
  keygen   Create a key pair to receive without a password, or a preset key

4 More:
  revoke   Cancel an unread secret
  end      Close a saved reading session
  version  Show the version of this CLI (also: secrex --version)
  update   Install the latest release of this CLI (also: secrex --update)
  verify-release  Check downloaded files of a release, without the network

* Only with secrex.scaletag.top, the default host, which has accounts. The
  same goes for send --to, --email, --email-to, and preset keys. For your own
  open-source server, add --host HOST to each command.

Menu modes:
  Basic  Without an API token, or with --host HOST. Send with a password,
         a code, or a public key. Open and wait for secrets
  Full   With an API token for secrex.scaletag.top. Also send by email
         address, browse the inbox, and list public keys
  Esc goes back one screen. b does the same in a numbered list

Examples (replace the words in capitals):
  secrex send --to EMAIL --email --message-file FILE
  secrex receive SECREX_ID
  secrex receive --wait

Keys, tokens, setup codes, and cancel codes are typed when asked, or read
from files, stdin, or SECREX_TOKEN, SECREX_SETUP_TOKEN, SECREX_KEY, and
SECREX_IDENTITY. They are never accepted as arguments.

Exit codes:
  0    Success
  2    Wrong command, flag, input format, or host, or input too large
  3    Network error, or the server did not answer in time
  4    The server refused: not found, expired, already opened, or not allowed
  5    Decryption or verification failed, or the content is damaged
  6    A local file cannot be read or written
  7    Secret created, but its email was not sent or not confirmed
  130  'receive --wait', '-it', or '--update' stopped with Ctrl+C

Run 'secrex help <command>' for all options of a command.
`)
}

func (a *App) printSendHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex send [flags]

Encrypts text, one file or folder, or both on this computer and uploads only
the encrypted content. Prints the ID and what the recipient needs to open it.

Examples (replace EMAIL, CODE, FILE, FOLDER, and HOST with your values):
  # Account by email, and email the ID (secrex.scaletag.top)
  secrex send --to EMAIL --email --message-file FILE
  # Account by email, no email: with an API token, it is listed in their
  # 'secrex inbox'; without one, you give them the ID
  secrex send --to EMAIL --message-file FILE
  # Recipient who runs 'secrex receive --wait' and tells you the code
  secrex send --to-code CODE --attach FOLDER
  # Self-hosted open-source server, random password saved to a file
  secrex send --host HOST --message-file FILE --password-out pw.txt
  # At a terminal: type the text, press Ctrl+D to send, Ctrl+C to cancel
  secrex send

Recipient mode (choose one):
  --to <email>            Public keys of the account with this address
                          (secrex.scaletag.top only; at most 1d)
  --to-key <key|path>     A post-quantum public key (age1pq1...), or a
                          file with one per line. Can be repeated, up to
                          28 keys
  --to-code <code>        The recipient waiting with this code: the whole
                          text that they see, such as
                          ABCD-EFGH-2345.<64 hexadecimal digits>
                          Without any of them: a new random password,
                          or a preset key from --key-file or SECREX_KEY

Public keys that the server returns:
  --to-code  The key must match the digits after the dot in the code. The
             server gets only the part before the dot
  --to       The first time, you compare the fingerprints and confirm them.
             They are saved on this computer. Later, any unknown key stops
             the send (see 'secrex pin --help')
  --expect-fingerprint <fingerprint>
             A key that is accepted for --to: 64 hexadecimal digits, with or
             without spaces. Can be repeated. Asks and saves nothing

Notification (optional):
  --email                 Email the ID to the --to address. Without it,
                          no email is sent. The server allows 10 emails
                          in 24 hours
  --email-to <address>    Email the ID to this address (not --to-code)
                          Both need secrex.scaletag.top and an API token.
                          They cannot be combined

Content:
  --message <text>        Text given as an argument (max 12,000 bytes)
  --message-file <path|-> Text from a UTF-8 file or stdin (max 12,000
                          bytes)
  --title-file <path|->   Title from a file or stdin (max 120 chars)
  --attach <path>         One file or folder (max 5 MiB compressed,
                          50 MiB before, 1,000 entries)
                          --message and --message-file cannot be combined
                          Only one of --message-file, --title-file, and
                          --key-file can be '-'

Other flags:
  --host <host>           HTTPS host (default: secrex.scaletag.top)
  --expires <ttl>         15m, 1h, 1d, or 7d (default 7d; 1d with --to)
  --url-out <file>        Save the share URL to a new 0600 file
  --password-out <file>   Save the random password to a new 0600 file
  --revoke-out <file>     Save the cancel code to a new 0600 file, for
                          'secrex revoke'
  --key-file <path|->     Read a preset key of your account: 64 characters,
                          as the website and 'secrex keygen --preset'
                          generate them
  --json                  Write a JSON summary to stdout
  -h, --help              Show this help

Credentials:
  An API token comes from SECREX_TOKEN, or from 'secrex init' or
  'secrex token set'. SECREX_TOKEN is for secrex.scaletag.top, or for the
  host in SECREX_TOKEN_HOST. Without a token, the secret is sent as a
  guest. If the server refuses the token, nothing is created.

Connection:
  Every request needs TLS 1.3 with X25519MLKEM768 key agreement, also in a
  proxy with https://. HTTPS_PROXY, ALL_PROXY, and NO_PROXY are used.

Not together:
  --to or --to-code with each other, --to-key, --key-file, SECREX_KEY, or
  --password-out. --to-key with --key-file, SECREX_KEY, or --password-out.
  --to-code with --email or --email-to.
  --password-out with a preset key. Each output file must be different.

Exit codes:
  0  Created (and emailed, if asked)
  2  Wrong flags or input; nothing was created
  3  Network error
  4  The server refused the request
  5  A public key from the server is not the expected one; nothing was
     created
  6  Local file error, or damaged saved fingerprints
  7  Created, but the email was not sent or not confirmed. The ID is shown
`)
}

func (a *App) printReceiveHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex receive <ID> [flags]
  secrex receive <share link> [flags]
  secrex receive --url-file <path|-> [flags]
  secrex receive --wait [flags]

Opens a one-time secret: gets it from the server, decrypts it on this
computer, and writes the content where you choose. Nothing is written if
decryption fails.

Examples (replace SECREX_ID with the 22-character ID you were given):
  # Show the text on the screen; asks for the password if one is needed
  secrex receive SECREX_ID
  # Save the text to a new 0600 file
  secrex receive SECREX_ID --out secret.txt
  # Get a code, tell it to the sender, and wait for the secret
  secrex receive --wait
  # Script: URL and password from files
  secrex receive --url-file url.txt --key-file pw.txt --out secret.txt
  # Self-hosted open-source server (replace HOST)
  secrex receive SECREX_ID --host HOST

How it opens:
  A secret sent to public keys opens with your post-quantum private key
  (AGE-SECRET-KEY-PQ-1...): --identity, then SECREX_IDENTITY, then
  secrex/identity.txt in your configuration folder. Otherwise you enter the
  password or preset key: from --key-file, then SECREX_KEY, then a hidden
  prompt with 3 tries. A wrong password does not use up the secret.
  A secret in the old public key format (before this version) is not opened
  and stays on the server.

Input:
  --url-file <path|->      Read the share URL from a file or stdin. A link
                           with #password must come from here
  --key-file <path|->      Read the password or preset key
  --password-file <path|-> Another name for --key-file; give only one
  --identity <path|->      Read the private key
  --session-file <path|->  Read again with a session saved by
                           --session-out
  --host <host>            Expected HTTPS host (default:
                           secrex.scaletag.top; links must match it)

Output:
  --out <file>             Text to a new 0600 file
  --stdout                 Text to stdout (default with an ID or --wait)
  --title-out <file>       Title to a new 0600 file
  --attachments-dir <dir>  Unpack the attachment here (created if needed)
  --session-out <file>     Save the reading session. 'secrex end' closes it
  --end                    Delete the secret from the server once
                           everything is saved
                           Without a target of their own, the title and
                           attachment go to a new folder
                           secrex-YYYYMMDD-HHMMSS
  -h, --help               Show this help

Waiting:
  --wait                   Show a code; the sender runs
                           secrex send --to-code <code>
                           The digits after the dot are the fingerprint of
                           a new public key made for this code
  --expires <ttl>          How long the code works: 15m (default) or 1h

Not together:
  --out and --stdout. --end and --session-out. --key-file and
  --password-file. A password and a private key. An ID or link and
  --url-file. --wait with an ID, link, --url-file, --key-file,
  --password-file, --identity, --session-file, --session-out, SECREX_KEY,
  or SECREX_IDENTITY. --expires without --wait.

Exit codes:
  0    Opened and saved
  2    Wrong flags or input; the secret was not opened
  3    Network error
  4    Not found, expired, already opened, or the code expired
  5    Decryption failed, no private key matches, or the old format
  6    Local file error, or something could not be saved; the rest was
       saved and the secret is still on the server
  130  --wait stopped with Ctrl+C
`)
}

func (a *App) printEndHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex end [flags]

Closes a reading session that you saved with 'secrex receive --session-out'.
The server then deletes the secret.

Example:
  secrex end --session-file session.json

Flags:
  --session-file <path|->  Session file, or a raw session token (required)
  --url-file <path|->      Share link (required with a raw session token)
  --host <host>            Expected HTTPS host (default:
                           secrex.scaletag.top)
  -h, --help               Show this help

Exit codes:
  0  Closed
  2  Wrong flags or input
  3  Network error
  4  The server refused the request
  6  Local file error
`)
}

func (a *App) printRevokeHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex revoke [flags]

Cancels an unread secret that you sent. Nobody can open it afterwards. The
file with the cancel code comes from 'secrex send --revoke-out'.

Example:
  secrex revoke --revoke-file cancel.json

Flags:
  --revoke-file <path|->  File with the cancel code, or a file with the
                          'Revoke code' that 'secrex send' showed (required)
  --host <host>           HTTPS host (default: secrex.scaletag.top)
  -h, --help              Show this help

Exit codes:
  0  Canceled
  2  Wrong flags or input
  3  Network error
  4  The server refused: opened, expired, or unknown
  6  Local file error
`)
}
