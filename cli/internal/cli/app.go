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
}

// NewApp creates a CLI App backed by the given Transport (or CurlTransport if nil).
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
		return a.handleResult(a.runKeygen(ctx, rest, env))
	case "key":
		return a.handleResult(a.runKey(ctx, rest, env))
	case "token":
		return a.handleResult(a.runToken(rest))
	case "status":
		return a.handleResult(a.runStatus(ctx, rest, env))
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
	fmt.Fprintf(a.stderr(), "error: %s\n%s", err.Error(), skewHint(err))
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
	case "token":
		a.printTokenHelp(a.stdout())
		return ExitOK
	case "status":
		a.printStatusHelp(a.stdout())
		return ExitOK
	case "version":
		a.printVersionHelp(a.stdout())
		return ExitOK
	default:
		fmt.Fprintf(a.stderr(), "error: unknown help topic (use init, send, inbox, receive, status, token, key, keygen, end, revoke, or version)\n")
		return ExitUsage
	}
}

func parseFlags(fs *flag.FlagSet, args []string, subcmd string) error {
	fs.SetOutput(io.Discard)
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
		case "status", "version":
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
	oidcRule := fs.String("oidc-rule", "", "")
	var toKeys, toGitHub stringListFlag
	fs.Var(&toKeys, "to-key", "")
	fs.Var(&toGitHub, "to-github", "")
	var toCodes, toEmails stringListFlag
	fs.Var(&toCodes, "to-code", "")
	fs.Var(&toEmails, "to", "")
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
	recipients := recipientKeys{keys: toKeys, github: toGitHub}
	fromServer := serverKeys{codes: toCodes, emails: toEmails}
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
	if len(messages) == 0 && *messageFile == "" && len(attachPaths) == 0 {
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
		if publicKeySet, err = recipients.readLocal(a); err != nil {
			return err
		}
	}

	// Resolve the credentials before reading any input. A broken token file must not fall back to guest.
	var token sendToken
	oidc, err := resolveOIDC(origin, *oidcRule, flagGiven(fs, "oidc-rule"), env)
	if err != nil {
		return err
	}
	if oidc == nil {
		if token, err = a.resolveToken(origin, env.token, nothingCreated); err != nil {
			return err
		}
	}
	if oidc == nil && token.value == "" {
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
	encryptForPublicKeys := func() error {
		var err error
		if fromServer.given() {
			if publicKeySet, err = fromServer.fetch(ctx, a, origin, token); err != nil {
				return err
			}
		}
		if publicKeySet == nil {
			return nil
		}
		kind = publicKeys
		if err := recipients.addGitHub(ctx, a, publicKeySet); err != nil {
			return err
		}
		if master, envelope, err = publicKeySet.NewEnvelope(); err != nil {
			return &Error{Code: ExitUsage, Message: err.Error() + nothingCreated, Err: err}
		}
		return nil
	}
	// The public keys are complete and known to fit before any content is read. The exception is --to with OIDC: the
	// lookup needs the short-lived token, which is exchanged only once and after all content was read, because it expires
	// soon.
	lookupAfterSignIn := oidc != nil && fromServer.email != ""
	if !lookupAfterSignIn {
		if err := encryptForPublicKeys(); err != nil {
			return err
		}
	}

	var textBytes []byte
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

	if typedInput != nil {
		// Find every problem that can be known now before the user types the text.
		if _, err := crypto.NormalizeTitle(string(titleBytes)); err != nil {
			return err
		}
		if err := filesafe.ProbeOutputFiles(*urlOut, *passwordOut, *revokeOut); err != nil {
			return &Error{Code: ExitFile, Message: "cannot write output file " + err.Error(), Err: err}
		}
		textBytes, err = a.readTypedText(typedInput)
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

	if oidc != nil {
		if token, err = a.signInWithOIDC(ctx, *oidc); err != nil {
			return err
		}
	}
	if lookupAfterSignIn {
		if err := encryptForPublicKeys(); err != nil {
			return err
		}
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
	switch {
	case inboxAttempted:
		fmt.Fprintf(a.stdout(), "Inbox:    Queued if recipient has an active account with a published key.\n")
		if emailTo == "" {
			fmt.Fprintf(a.stdout(), "Email:    not sent (add --email to email the ID)\n")
		}
	case fromServer.email != "":
		fmt.Fprintf(a.stdout(), "Inbox:    Not queued (anonymous send). Share this ID with the recipient.\n")
		fmt.Fprintf(a.stdout(), "Email:    not sent (no API token or --oidc-rule)\n")
	}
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

func (a *App) runReceive(ctx context.Context, args []string, env secretEnv) error {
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
	var b bytes.Buffer
	b.WriteString("secrex - End-to-end encrypted one-time secret CLI\n\n")
	b.WriteString("Usage:\n")
	b.WriteString("  secrex <command> [flags]\n")
	b.WriteString("  secrex help [command]\n\n")
	b.WriteString("Commands:\n")
	b.WriteString("  init     Set up this computer with a one-time setup code (closed-source server only)\n")
	b.WriteString("  send     Encrypt and create a new one-time secret\n")
	b.WriteString("  inbox    List secrets waiting for your account (closed-source server only)\n")
	b.WriteString("  receive  Open a secret by its ID, or wait for one with a code\n")
	b.WriteString("\n")
	b.WriteString("Examples:\n")
	b.WriteString("  secrex init                                 Save an API token, create a key pair, and publish its public key\n")
	b.WriteString("  secrex send --to sam@example.com --email    Send to an account, and email the ID\n")
	b.WriteString("  secrex inbox                                List what is waiting for you\n")
	b.WriteString("  secrex receive <ID>                         Open a secret by its ID\n")
	b.WriteString("\n")
	b.WriteString("  secrex send                                 Type a text and send it with a password\n")
	b.WriteString("  secrex receive --wait                       Get a code, and wait for a secret sent with it\n")
	b.WriteString("  secrex send --to-code ABCD-EFGH-2345        Send to the recipient who waits with this code\n")
	b.WriteString("\n")
	b.WriteString("Manual / advanced:\n")
	b.WriteString("  status   Check the server, your credential, and the public key of this computer\n")
	b.WriteString("  token    Save, check, or delete an API token (closed-source server only)\n")
	b.WriteString("  key      Publish, list, or delete public keys of your account (closed-source server only)\n")
	b.WriteString("  keygen   Create a post-quantum key pair to receive secrets without a password\n")
	b.WriteString("           Without an account, 'key publish' and 'keygen --publish' can deliver a public key to someone who has one,\n")
	b.WriteString("           with --to <their email> --from <your email>\n")
	b.WriteString("  end      End and destroy an active claimed reading session\n")
	b.WriteString("  revoke   Revoke an unopened secret using your private revoke code\n")
	b.WriteString("  version  Show the version of this CLI (also: secrex --version)\n")
	b.WriteString("\n")
	b.WriteString("Run 'secrex help <command>' or 'secrex <command> --help' for all options of a command.\n")
	b.WriteString("\n")
	b.WriteString("'init', 'inbox', 'key', 'token', 'send --to', 'send --email-to', 'keygen --publish', preset keys, and GitHub Actions\n")
	b.WriteString("OIDC work only with the closed-source server secrex.scaletag.top, not with the open-source server. Everything\n")
	b.WriteString("else works with both.\n")
	b.WriteString("\n")
	b.WriteString("Security model:\n")
	b.WriteString("  - Connects over HTTPS port 443 via curl (default: https://secrex.scaletag.top; override with --host).\n")
	b.WriteString("  - Only 'send --to-github' connects to another server: it gets public keys from https://github.com.\n")
	b.WriteString("  - Keys, tokens, setup codes, and revoke codes are typed when asked or read from files or stdin, never CLI arguments.\n")
	b.WriteString("  - SECREX_TOKEN, SECREX_SETUP_TOKEN, SECREX_KEY, and SECREX_IDENTITY can hold an API token, a setup code, an extraction\n")
	b.WriteString("    key, and a private key. Child processes do not get them.\n")
	b.WriteString("  - With 'send --to-code' and 'send --to', the public key comes from the Secrex server. The CLI cannot check whose key it is.\n")
	b.WriteString("  - Only the text to send can be an argument (send --message), besides public keys, codes, and email addresses. Arguments stay in the shell history, and other processes may see them.\n")
	b.WriteString("  - An API token, saved or in SECREX_TOKEN, is sent only by 'send', 'inbox', 'key', 'keygen --publish', and 'status', and only to the host it belongs to.\n")
	b.WriteString("    'key publish' and 'keygen --publish' with --to and --from never use one.\n")
	b.WriteString("  - Private output files are created with mode 0600 without overwriting existing files or symlinks.\n\n")
	b.WriteString("Exit codes:\n")
	b.WriteString(fmt.Sprintf("  %d  Success\n", ExitOK))
	b.WriteString(fmt.Sprintf("  %d  Usage, argument, input format, URL/origin, or payload size limit error\n", ExitUsage))
	b.WriteString(fmt.Sprintf("  %d  Network, curl execution, TLS/certificate, redirect, or timeout error\n", ExitNetwork))
	b.WriteString(fmt.Sprintf("  %d  Server business/state error (not found, expired, already claimed, API token or preset key rejected, rate limit, capacity)\n", ExitServer))
	b.WriteString(fmt.Sprintf("  %d  Cryptographic authentication/decryption or bundle integrity failure\n", ExitCrypto))
	b.WriteString(fmt.Sprintf("  %d  Local file I/O, permission, output collision, or attachment path-safety error\n", ExitFile))
	b.WriteString(fmt.Sprintf("  %d  Secret created, but its email was not sent or could not be confirmed\n", ExitEmail))
	b.WriteString(fmt.Sprintf("  %d  'receive --wait' stopped with Ctrl+C\n", ExitInterrupted))
	_, _ = w.Write(b.Bytes())
}

func (a *App) printSendHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  secrex send [flags]

Encrypts text and/or one file or folder locally with AES-256-GCM and uploads only
ciphertext to the server.

Without --message, --message-file, and --attach, you can type or paste the text in the
terminal. Press Ctrl+D to send it (twice if not on a new line), or Ctrl+C to
cancel. Backspace corrects the current line. The arrow keys do nothing.

API tokens, preset keys, --oidc-rule, --email-to, --email, and --to work only with the closed-source server
secrex.scaletag.top, not with the open-source server. Everything else works with both.

--attach can be given once, with a file or a folder, which is sent with everything in it. Limits: 5 MiB
after compression, 50 MiB before, and 1,000 files and folders. Symbolic links and special files in a
folder are left out, and you are told how many. File permissions and times are not kept. Names that
Windows cannot store, or that differ only in upper and lower case, are refused. An older CLI of the
recipient or an older self-hosted server needs an update for this.

If an API token is saved for the host (see 'secrex token --help'), it is sent with the
request. Otherwise the secret is sent as a guest. A rejected token is an error; the
command never retries as a guest.

For CI, set the environment variable SECREX_TOKEN instead of saving a token. It is used before
a saved one and belongs to secrex.scaletag.top. For another host, also set SECREX_TOKEN_HOST to
that host. SECREX_TOKEN is never sent to a different host.

A GitHub Actions job can do without a token: give the ID of a rule from the website with --oidc-rule
or SECREX_OIDC_RULE, and give the job 'permissions: id-token: write'. The rule is used instead of
a saved token and cannot be combined with SECREX_TOKEN.

Text given with --message stays in the shell history, and other processes on this computer may
see it. For sensitive text, use --message-file -, or in CI a variable filled from a CI secret.

With --to-key and --to-github, the secret is encrypted for public keys. There is no password: the
recipient opens it with the ID and a private key. Every one of the keys can open it, but only the first
to do so gets it. Both flags can be given more than once.
  --to-key      A value that starts with "age1", or with an SSH key type such as "ssh-ed25519" and a
                space, is a public key. Anything else is the path of a file with one public key per
                line, where empty lines and lines that start with "#" are ignored. For a file whose name
                starts like a key, write ./ in front of it. Supported: age1pq1... (post-quantum, from
                'secrex keygen'), age1..., ssh-ed25519, and ssh-rsa.
  --to-github   Gets the keys from https://github.com/<user name>.keys and uses all ssh-ed25519 and
                ssh-rsa keys.
SSH keys of other types are left out, and you are told how many. Keys that start with age1pq1 cannot be
used together with any other type. Neither flag can be used with --key-file, SECREX_KEY, or
--password-out. An older server needs an update for this.

With --to-code and --to, the Secrex server provides the public key, always a post-quantum one (age1pq1...).
The command encrypts for the key that it receives and cannot check whose key it is.
  --to-code     Sends to the recipient who runs 'secrex receive --wait', which shows the code. Upper and
                lower case and hyphens do not matter. A code works for one secret. The recipient's
                command receives the secret by itself. If the code was used or cancelled, or has
                expired, no secret is created.
  --to          Sends to all public keys that the account with this email address has published with
                'secrex init', 'secrex keygen --publish', or 'secrex key publish'. The recipient opens the secret with
                the ID and the private key. The secret expires after 1 day at most, which is also the default.
                Needs no API token. With one, or with --oidc-rule, the token is also sent to get the public keys. If
                your account has confirmed a public key for this address, the server returns only that one (see
                'secrex key --help'). The server can then also list the secret in 'secrex inbox' of the recipient.
                The output is the same whether or not the address has an account. Without --email or --email-to, no
                email is sent, and the output says so.
Neither can be given more than once, or together with the other, --to-key, --to-github, --key-file,
SECREX_KEY, or --password-out. --to-code cannot be used together with --email or --email-to.

Otherwise the secret is encrypted with an extraction key, which the recipient must enter. By default it is a
random password, new for every secret and shown only to you. Give it to the recipient by phone or
chat, never by email.

To use a preset key of your account instead, set the environment variable SECREX_KEY or use --key-file,
which comes first. The key must already be on the website. It is never shown or sent to the server.
It must have 16 to 256 characters (English letters, digits, spaces, and ASCII symbols), no space at
either end, and not only repeat 1 to 8 characters. The server could try to guess a weak key, so use
a long random one, for example from: openssl rand -base64 24

With --email or --email-to, the recipient gets an email with the ID and instructions, but not the key. If the
secret is created but its email is not sent or cannot be confirmed, the details are still shown
and the command exits with code 7.

Recipient mode (choose one):
  --to <email>            Encrypt for the public keys of the account with this email address, or for the one
                          that your account has confirmed for it (closed-source server only)
  --to-key <key|path>     Encrypt for a public key, or for those in a file
  --to-github <user name> Encrypt for the public SSH keys of a GitHub user
                          --to-key and --to-github can be used together, and each more than once
  --to-code <code>        Encrypt for the recipient who waits with this code
  Without any of them, the secret is encrypted with a random password, or with a preset key

Notification (optional):
  --email                 Email the ID to the address given with --to. --to alone sends no email
                          (closed-source server only, requires an API token or --oidc-rule)
  --email-to <address>    Email the ID to this address, for every mode but --to-code (closed-source server
                          only, requires an API token or --oidc-rule)

Content:
  --message <text>        Send this text as it is, in quotes (max 12,000 bytes)
  --message-file <path|-> Read UTF-8 secret text from file or '-' for stdin (max 12,000 bytes)
  --title-file <path|->   Read optional UTF-8 secret title from file or '-' for stdin (max 120 chars / 480 bytes)
  --attach <path>         Attach one local file or folder (only once, max 5 MiB after compression)

Other flags:
  --host <host>           Secrex HTTPS host (default: secrex.scaletag.top)
  --expires <ttl>         Unread link lifetime: 15m (15), 1h (60), 1d (1440), or 7d (10080, default).
                          With --to, at most 1d (default)
  --url-out <file>        Save share URL to a new 0600 file
  --key-file <path|->     Read a preset key from file or '-' for stdin, where it is hidden if you type it
  --password-out <file>   Save the random password to a new 0600 file (omitted from stdout)
  --revoke-out <file>     Save private revoke JSON record to a new 0600 file (omitted from stdout)
  --oidc-rule <sxg_...>   Sign in with GitHub Actions OIDC and this rule (see above)
  --json                  Write machine-readable JSON summary to stdout
  -h, --help              Show this help
`)
}

func (a *App) printReceiveHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  secrex receive <ID> [flags]          Uses your private key, or asks for the password
  secrex receive <share link> [flags]  The same
  secrex receive [flags]               For scripts: --url-file
  secrex receive --wait [flags]        Shows a code and waits for a secret sent with it

Claims a single-read Secrex session, authenticates and decrypts the bundle in memory,
and writes the contents to the targets you choose. Nothing is printed or written if
decryption fails.

The argument is an ID, 22 letters, digits, "-" and "_", even if the first character is "-", or a
share link. The host of a link must be the default host or the one given with --host. A link that
contains the password (#...) is refused, because arguments stay in the shell history; use --url-file
for it. Only one argument is accepted, before or after the flags, and not together with --url-file.
After "--", nothing is read as a flag.

With an argument and none of --out, --stdout, --title-out, --attachments-dir, and --session-out,
the text is shown as with --stdout. Without an argument, at least one of them is required.
In a terminal, control characters in the text are shown as codes such as \x1b; use --out to
get the exact text.

Without a password from --key-file, SECREX_KEY, or the link, the server is asked first whether the secret
was sent to a public key. If so, it is opened with a private key, and no password is asked for. The
private key is read with --identity, then from the environment variable SECREX_IDENTITY, which holds the
key itself and not a path. Without either, these files are tried:
  secrex/identity.txt in your configuration directory (see 'secrex keygen --help')
  ~/.ssh/id_ed25519
  ~/.ssh/id_rsa
A private key is an age key (AGE-SECRET-KEY-PQ-1... or AGE-SECRET-KEY-1...) or an SSH key of the type
ssh-ed25519 or ssh-rsa. If an SSH key has a passphrase, it is asked for only if the key matches the secret,
with up to 3 tries. If no private key matches, the secret stays unread and is not deleted. --identity and
SECREX_IDENTITY cannot be used together with a password.

The extraction key is the password or preset key that you got from the sender. It is never an argument.
It is read with --key-file, then from the environment variable SECREX_KEY, both with one try, and
otherwise typed at a hidden prompt, with up to 3 tries. A wrong key does not use up the secret.

Text, title, and attachment without a target of their own are saved in a new folder in the
current folder, named after the local time: secrex-YYYYMMDD-HHMMSS. Its location is shown;
delete it when you are done. Use --stdout if you do not want the text written to disk.

An attached file or folder is unpacked with its name, and existing files are never overwritten.
Once everything is saved, a secret with an attachment is destroyed on the server at once, as with
--end, unless you use --session-out. Files of a secret from an older version of Secrex are renamed
if their name is taken or not allowed, and that secret is destroyed only with --end.

If the server knows the sender, stderr has the line "From: <sender>" once the secret is decrypted. When the
server has deleted the secret, stderr has the line "Deleted from server."

Local problems are reported before the secret is claimed. If something still cannot be
saved, the rest is saved, the secret is not destroyed (even with --end), and the exit code is 6.

With --wait, the command creates a post-quantum key pair in memory, sends the public key to the server, and
shows a code on stderr with the command for the sender: secrex send --to-code <code>. It asks the server every
2 seconds whether a secret has arrived, opens it, writes it to the targets above, and destroys it on the
server. Without a target, the text is written to stdout. The code works for one secret and expires after 15
minutes, or 1 hour with --expires 1h.
  - The private key is never saved. If the content does not arrive or cannot be saved, it cannot be
    received again, and the sender must send it again.
  - Network errors do not end the wait before the code expires.
  - Ctrl+C cancels the code and ends the command with exit code 130. A second Ctrl+C ends it at once.
  - The exit code is 4 if the code expires without a secret.
--wait cannot be used together with an ID or share link, --url-file, --key-file, --password-file, --identity,
--session-file, --session-out, SECREX_KEY, or SECREX_IDENTITY. An older server needs an update for this.

Flags:
  --wait                   Show a code and wait for a secret (see above)
  --expires <ttl>          How long the code works: 15m (15, default) or 1h (60) (only with --wait)
  --url-file <path|->      Read share URL (https://secrex.scaletag.top/secrex/<id>) from file or stdin
  --key-file <path|->      Read the extraction key from file or stdin (default: SECREX_KEY, then hidden
                           prompt; omit if the URL file contains #<password>)
  --password-file <path|-> The same as --key-file
  --identity <path|->      Read the private key from file or stdin (default: SECREX_IDENTITY, then the
                           files above)
  --session-file <path|->  Reuse an existing reading session file or raw session token
  --host <host>            Expected Secrex HTTPS host (default: secrex.scaletag.top)
  --out <file>             Write decrypted text to a new 0600 file (mutually exclusive with --stdout)
  --stdout                 Write decrypted text to stdout (mutually exclusive with --out)
  --title-out <file>       Write decrypted title to a new 0600 file (default: automatic folder)
  --attachments-dir <dir>  Save the attachment into this directory, which is created if it does not exist
                           and must not be a symlink (default: automatic folder)
  --session-out <file>     Save active session record to a new 0600 file for later 'secrex end', and
                           keep the session
  --end                    End and destroy the server session once everything has been saved
  -h, --help               Show this help
`)
}

func (a *App) printEndHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  secrex end [flags]

Ends and immediately destroys an active claimed Secrex reading session on the server.

Flags:
  --session-file <path|->  Read JSON session file (from receive --session-out) or raw session token
  --url-file <path|->      Read share URL from file or stdin (required if --session-file is a raw token)
  --host <host>            Expected Secrex HTTPS host (default: secrex.scaletag.top)
  -h, --help               Show this help
`)
}

func (a *App) printRevokeHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  secrex revoke [flags]

Revokes an unopened Secrex secret using the sender's private revoke code.

Flags:
  --revoke-file <path|->   Read JSON revoke file (from send --revoke-out) or '<id>.<secret>' code
  --host <host>            Secrex HTTPS host (default: secrex.scaletag.top)
  -h, --help               Show this help
`)
}
