package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/tokenstore"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const (
	maxControlFileBytes int64 = 4096
	maxTitleFileBytes   int64 = 4096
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

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help":
		a.printRootHelp(a.stdout())
		return ExitOK
	case "help":
		return a.runHelp(rest)
	case "send":
		return a.handleResult(a.runSend(ctx, rest))
	case "receive":
		return a.handleResult(a.runReceive(ctx, rest))
	case "end":
		return a.handleResult(a.runEnd(ctx, rest))
	case "revoke":
		return a.handleResult(a.runRevoke(ctx, rest))
	case "token":
		return a.handleResult(a.runToken(rest))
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
	fmt.Fprintf(a.stderr(), "error: %s\n", err.Error())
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
	case "token":
		a.printTokenHelp(a.stdout())
		return ExitOK
	default:
		fmt.Fprintf(a.stderr(), "error: unknown help topic (use send, receive, end, revoke, or token)\n")
		return ExitUsage
	}
}

func parseFlags(fs *flag.FlagSet, args []string, subcmd string) error {
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return &Error{
			Code:    ExitUsage,
			Message: fmt.Sprintf("invalid flags for %s (run 'secrex %s --help' for usage)", subcmd, subcmd),
			Err:     err,
		}
	}
	if fs.NArg() > 0 {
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

func (a *App) runSend(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	messageFile := fs.String("message-file", "", "")
	titleFile := fs.String("title-file", "", "")
	expiresFlag := fs.String("expires", "7d", "")
	urlOut := fs.String("url-out", "", "")
	passwordOut := fs.String("password-out", "", "")
	revokeOut := fs.String("revoke-out", "", "")
	jsonOut := fs.Bool("json", false, "")
	var attachFiles stringListFlag
	fs.Var(&attachFiles, "attach", "")
	var emailFlags stringListFlag
	fs.Var(&emailFlags, "email-to", "")

	if err := parseFlags(fs, args, "send"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printSendHelp(a.stdout())
			return nil
		}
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
	if *messageFile == "" && len(attachFiles) == 0 {
		return &Error{Code: ExitUsage, Message: "provide --message-file <path|-> and/or at least one --attach <path>"}
	}
	if len(attachFiles) > crypto.MaxFiles {
		return &Error{Code: ExitUsage, Message: fmt.Sprintf("at most %d files may be attached", crypto.MaxFiles)}
	}
	if err := checkSingleStdin(*messageFile, *titleFile); err != nil {
		return err
	}
	if err := validateDistinctOutputPaths(*urlOut, *passwordOut, *revokeOut); err != nil {
		return err
	}
	emailTo, err := parseEmailTo(emailFlags)
	if err != nil {
		return err
	}

	// Resolve the token before reading any input. A broken token file must not fall back to guest.
	apiToken, err := tokenstore.Load(origin)
	if err != nil {
		return tokenFileError(origin, "read", err)
	}
	if emailTo != "" && apiToken == "" {
		return &Error{
			Code:    ExitUsage,
			Message: fmt.Sprintf("--email-to requires an API token, but none is saved for %s; run 'secrex token set%s' first", hostOf(origin), hostArg(origin)),
		}
	}

	var textBytes []byte
	if *messageFile != "" {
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

	bundleFiles := make([]crypto.BundleFileInput, 0, len(attachFiles))
	defer func() {
		for i := range bundleFiles {
			crypto.Wipe(bundleFiles[i].Bytes)
		}
	}()
	for _, attachPath := range attachFiles {
		if attachPath == "-" {
			return &Error{Code: ExitUsage, Message: "--attach requires a local file path, not stdin ('-')"}
		}
		data, readErr := filesafe.ReadLimitedInput(attachPath, nil, crypto.MaxFileBytes)
		if readErr != nil {
			if errors.Is(readErr, filesafe.ErrInputTooLarge) {
				return &Error{Code: ExitUsage, Message: "each attached file must be 1 MiB or smaller", Err: readErr}
			}
			return &Error{Code: ExitFile, Message: "failed to read attachment file", Err: readErr}
		}
		baseName := filepath.Base(attachPath)
		mimeType := mime.TypeByExtension(filepath.Ext(baseName))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		bundleFiles = append(bundleFiles, crypto.BundleFileInput{
			Name:  baseName,
			Type:  mimeType,
			Bytes: data,
		})
	}

	if emailTo != "" {
		var stop context.CancelFunc
		ctx, stop = catchTermination(ctx)
		defer stop()
	}

	res, err := a.client().Send(ctx, client.SendInput{
		Origin:           origin,
		Title:            string(titleBytes),
		Text:             string(textBytes),
		Files:            bundleFiles,
		ExpiresInMinutes: lifetime,
		APIToken:         apiToken,
	})
	if err != nil {
		var serverErr *client.ServerError
		if apiToken != "" && errors.As(err, &serverErr) && serverErr.StatusCode == 401 {
			return &Error{
				Code: ExitServer,
				Message: fmt.Sprintf(
					"server error (HTTP 401): the saved API token is invalid or has been revoked, so no secret was created; save a valid token with 'secrex token set%s', or send as a guest after 'secrex token delete%s'",
					hostArg(origin), hostArg(origin),
				),
				Err: err,
			}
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
			// Present only with --email-to; the attachment password only if the email may have been sent.
			Email              *client.EmailStatus `json:"email,omitempty"`
			AttachmentPassword *string             `json:"attachmentPassword,omitempty"`
		}{
			URL:       res.ShareURL,
			ID:        res.ID,
			ExpiresAt: res.ExpiresAt,
			Revocable: res.Revocable,
		}
		if !saved.password {
			outObj.Password = res.Password
		}
		if !saved.revoke && res.Revocable {
			outObj.RevokeCode = res.RevokeCode
		}
		var outcome emailOutcome
		if emailTo != "" {
			outcome = a.emailShare(ctx, res, emailTo, apiToken, saveErr)
			outObj.Email = &outcome.status
			if outcome.status != client.EmailFailed {
				outObj.AttachmentPassword = &outcome.attachmentPassword
			}
		}
		enc := json.NewEncoder(a.stdout())
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(outObj); err != nil {
			if emailTo != "" {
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
	if saved.password {
		fmt.Fprintf(a.stdout(), "Password:    saved to %s (0600)\n", *passwordOut)
	} else {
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
	if emailTo == "" {
		return nil
	}
	// The secret's details are already shown, so nothing that happens to the email can lose them.
	outcome := a.emailShare(ctx, res, emailTo, apiToken, saveErr)
	a.printEmailOutcome(emailTo, outcome)
	return outcome.err
}

func (a *App) runReceive(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("receive", flag.ContinueOnError)
	urlFile := fs.String("url-file", "", "")
	passwordFile := fs.String("password-file", "", "")
	sessionFile := fs.String("session-file", "", "")
	hostFlag := fs.String("host", "", "")
	outFile := fs.String("out", "", "")
	useStdout := fs.Bool("stdout", false, "")
	titleOut := fs.String("title-out", "", "")
	attachmentsDir := fs.String("attachments-dir", "", "")
	sessionOut := fs.String("session-out", "", "")
	endAfter := fs.Bool("end", false, "")
	attachmentFile := fs.String("attachment", "", "")
	attachmentPasswordFile := fs.String("attachment-password-file", "", "")

	if err := parseFlags(fs, args, "receive"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printReceiveHelp(a.stdout())
			return nil
		}
		return err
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
	if *attachmentFile != "" {
		if *urlFile != "" || *passwordFile != "" {
			return &Error{Code: ExitUsage, Message: "--attachment already contains the share URL and password; do not combine it with --url-file or --password-file"}
		}
		if *attachmentFile == "-" {
			return &Error{Code: ExitUsage, Message: "--attachment requires a local file path, not stdin ('-')"}
		}
		if *sessionFile == "-" && *attachmentPasswordFile == "" {
			return &Error{Code: ExitUsage, Message: "--session-file - requires --attachment-password-file <path>, because stdin is already in use"}
		}
	} else if *attachmentPasswordFile != "" {
		return &Error{Code: ExitUsage, Message: "--attachment-password-file requires --attachment <file>"}
	}
	if *urlFile == "" && *sessionFile == "" && *attachmentFile == "" {
		return &Error{Code: ExitUsage, Message: "--url-file <path|-> or --attachment <file> is required"}
	}
	if err := checkSingleStdin(*urlFile, *passwordFile, *sessionFile, *attachmentPasswordFile); err != nil {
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

	if err := validateDistinctOutputPaths(*outFile, *titleOut, *sessionOut); err != nil {
		return err
	}
	if *attachmentsDir != "" {
		if _, err := filesafe.PrepareAttachmentWrites(*attachmentsDir, nil); err != nil {
			return &Error{Code: ExitFile, Message: err.Error(), Err: err}
		}
	}

	var origin, id, password, session string

	if *attachmentFile != "" {
		link, secretPassword, err := a.openAttachment(*attachmentFile, *attachmentPasswordFile)
		if err != nil {
			return err
		}
		origin = link.Origin
		id = link.ID
		password = secretPassword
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
		password = link.FragmentPassword
	}

	if *sessionFile != "" {
		rawSession, err := filesafe.ReadLimitedInput(*sessionFile, a.stdin(), maxControlFileBytes)
		if err != nil {
			return &Error{Code: ExitFile, Message: "failed to read session file", Err: err}
		}
		rec, fromJSON, err := protocol.ParseSessionInput(rawSession)
		crypto.Wipe(rawSession)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
		}
		session = rec.Session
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

	if *passwordFile != "" {
		if password != "" {
			return &Error{Code: ExitUsage, Message: "password was provided in both share URL fragment and --password-file; provide only one"}
		}
		rawPW, err := filesafe.ReadLimitedInput(*passwordFile, a.stdin(), maxControlFileBytes)
		if err != nil {
			return &Error{Code: ExitFile, Message: "failed to read password file", Err: err}
		}
		pwStr := strings.TrimSpace(string(rawPW))
		crypto.Wipe(rawPW)
		if !crypto.IsValidPassword(pwStr) {
			return &Error{Code: ExitUsage, Message: "invalid share password format"}
		}
		password = pwStr
	}

	if password == "" {
		return &Error{Code: ExitUsage, Message: "--password-file <path|-> is required when share URL has no password fragment"}
	}

	res, err := a.client().Receive(ctx, client.ReceiveInput{
		Origin:   origin,
		ID:       id,
		Password: password,
		Session:  session,
	})
	if err != nil {
		return err
	}
	defer res.Bundle.Wipe()

	// Pre-validate all attachment filenames and paths BEFORE writing any file or stdout.
	var attachmentInputs []filesafe.Attachment
	if *attachmentsDir != "" && len(res.Bundle.Files) > 0 {
		attachmentInputs = make([]filesafe.Attachment, 0, len(res.Bundle.Files))
		for _, f := range res.Bundle.Files {
			attachmentInputs = append(attachmentInputs, filesafe.Attachment{
				RawName: f.RawName,
				Bytes:   f.Bytes,
			})
		}
		if _, err := filesafe.PrepareAttachmentWrites(*attachmentsDir, attachmentInputs); err != nil {
			return &Error{Code: ExitFile, Message: err.Error(), Err: err}
		}
	}

	// Re-verify single output targets immediately before writing.
	if err := validateDistinctOutputPaths(*outFile, *titleOut, *sessionOut); err != nil {
		return err
	}

	if *outFile != "" {
		textData := []byte(res.Bundle.Text)
		writeErr := filesafe.WritePrivateFile(*outFile, textData)
		crypto.Wipe(textData)
		if writeErr != nil {
			return &Error{Code: ExitFile, Message: "failed to write decrypted text file", Err: writeErr}
		}
	}

	if *titleOut != "" {
		titleData := []byte(res.Bundle.Title)
		writeErr := filesafe.WritePrivateFile(*titleOut, titleData)
		crypto.Wipe(titleData)
		if writeErr != nil {
			return &Error{Code: ExitFile, Message: "failed to write decrypted title file", Err: writeErr}
		}
	}

	savedAttachments := 0
	if *attachmentsDir != "" && len(attachmentInputs) > 0 {
		writtenPaths, err := filesafe.WriteAttachments(*attachmentsDir, attachmentInputs)
		if err != nil {
			return &Error{Code: ExitFile, Message: err.Error(), Err: err}
		}
		savedAttachments = len(writtenPaths)
	}

	if *sessionOut != "" {
		recBytes, err := json.MarshalIndent(protocol.SessionRecord{
			Origin:    res.Origin,
			ID:        res.ID,
			Session:   res.Session,
			ExpiresAt: res.ExpiresAt,
		}, "", "  ")
		if err != nil {
			return &Error{Code: ExitFile, Message: "failed to encode session file", Err: err}
		}
		recBytes = append(recBytes, '\n')
		writeErr := filesafe.WritePrivateFile(*sessionOut, recBytes)
		crypto.Wipe(recBytes)
		if writeErr != nil {
			return &Error{Code: ExitFile, Message: "failed to write session file", Err: writeErr}
		}
	}

	if *useStdout {
		if _, err := io.WriteString(a.stdout(), res.Bundle.Text); err != nil {
			return &Error{Code: ExitFile, Message: "failed to write decrypted text to stdout", Err: err}
		}
	}

	if *endAfter {
		if err := a.client().End(ctx, client.EndInput{
			Origin:  res.Origin,
			ID:      res.ID,
			Session: res.Session,
		}); err != nil {
			return err
		}
		fmt.Fprintf(
			a.stderr(),
			"Decrypted secret (text: %d bytes, attachments: %d, saved: %d). Reading session ended and destroyed.\n",
			len(res.Bundle.Text),
			len(res.Bundle.Files),
			savedAttachments,
		)
		return nil
	}

	fmt.Fprintf(
		a.stderr(),
		"Decrypted secret (text: %d bytes, attachments: %d, saved: %d). Session expires at %s.\n",
		len(res.Bundle.Text),
		len(res.Bundle.Files),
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

	rawSession, err := filesafe.ReadLimitedInput(*sessionFile, a.stdin(), maxControlFileBytes)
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
	b.WriteString("  send     Encrypt and create a new one-time secret\n")
	b.WriteString("  receive  Claim a reading session and decrypt a secret\n")
	b.WriteString("  end      End and destroy an active claimed reading session\n")
	b.WriteString("  revoke   Revoke an unopened secret using your private revoke code\n")
	b.WriteString("  token    Save, check, or delete the API token used by send\n")
	b.WriteString("  help     Show help for a command\n\n")
	b.WriteString("Security model:\n")
	b.WriteString("  - Connects over HTTPS port 443 via curl (default: https://secrex.scaletag.top; override with --host).\n")
	b.WriteString("  - Plaintext, passwords, tokens, and revoke codes are read from files or stdin, never CLI flags.\n")
	b.WriteString("  - A saved API token is sent only by 'send', and only to the host it was saved for.\n")
	b.WriteString("  - Private output files are created with mode 0600 without overwriting existing files or symlinks.\n\n")
	b.WriteString("Exit codes:\n")
	b.WriteString(fmt.Sprintf("  %d  Success\n", ExitOK))
	b.WriteString(fmt.Sprintf("  %d  Usage, argument, input format, URL/origin, or payload size limit error\n", ExitUsage))
	b.WriteString(fmt.Sprintf("  %d  Network, curl execution, TLS/certificate, redirect, or timeout error\n", ExitNetwork))
	b.WriteString(fmt.Sprintf("  %d  Server business/state error (not found, expired, already claimed, API token rejected, rate limit, capacity)\n", ExitServer))
	b.WriteString(fmt.Sprintf("  %d  Cryptographic authentication/decryption or bundle integrity failure\n", ExitCrypto))
	b.WriteString(fmt.Sprintf("  %d  Local file I/O, permission, output collision, or attachment path-safety error\n", ExitFile))
	b.WriteString(fmt.Sprintf("  %d  Secret created, but its email was not sent or could not be confirmed\n", ExitEmail))
	_, _ = w.Write(b.Bytes())
}

func (a *App) printSendHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  secrex send [flags]

Encrypts text and/or up to 3 files (max 1 MiB each) locally with AES-256-GCM
and uploads only ciphertext to Secrex_server.

If an API token is saved for the host (see 'secrex token --help'), it is sent with the
request. Otherwise the secret is sent as a guest. A rejected token is an error; the
command never retries as a guest.

With --email-to, the attachment password is shown only to you. Give it to the recipient by
phone or chat, never by email. If the secret is created but its email is not sent or cannot
be confirmed, the details are still shown and the command exits with code 7.

Flags:
  --host <host>           Secrex HTTPS host (default: secrex.scaletag.top)
  --message-file <path|-> Read UTF-8 secret text from file or '-' for stdin (max 12,000 bytes)
  --title-file <path|->   Read optional UTF-8 secret title from file or '-' for stdin (max 120 chars / 480 bytes)
  --attach <path>         Attach a local file (repeatable, up to 3 files, max 1 MiB each)
  --expires <ttl>         Unread link lifetime: 15m (15), 1h (60), 1d (1440), or 7d (10080, default)
  --url-out <file>        Save share URL to a new 0600 file
  --password-out <file>   Save share password to a new 0600 file (omitted from stdout)
  --revoke-out <file>     Save private revoke JSON record to a new 0600 file (omitted from stdout)
  --email-to <address>    Email an encrypted attachment with the URL and password to one recipient
                          (requires a saved API token; see below)
  --json                  Write machine-readable JSON summary to stdout
  -h, --help              Show this help
`)
}

func (a *App) printReceiveHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  secrex receive [flags]

Claims a single-read Secrex session, authenticates and decrypts the bundle in memory,
and writes plaintext/attachments only to user-specified targets. On decryption or
attachment path-safety failure, nothing is printed or written to disk.

Flags:
  --url-file <path|->      Read share URL (https://secrex.scaletag.top/secrex/<id>) from file or stdin
  --password-file <path|-> Read share password from file or stdin (omit if URL file contains #<password>)
  --attachment <file>      Open an emailed secrex-share.tar.gz.enc instead of --url-file and --password-file
  --attachment-password-file <path|->
                           Read the attachment password from file or stdin (default: hidden prompt)
  --session-file <path|->  Reuse an existing reading session file or raw session token
  --host <host>            Expected Secrex HTTPS host (default: secrex.scaletag.top)
  --out <file>             Write decrypted text to a new 0600 file (mutually exclusive with --stdout)
  --stdout                 Write decrypted text to stdout (mutually exclusive with --out)
  --title-out <file>       Write decrypted title to a new 0600 file
  --attachments-dir <dir>  Save decrypted attachments into an existing non-symlink directory (0600)
  --session-out <file>     Save active session record to a new 0600 file for later 'secrex end'
  --end                    Immediately end and destroy the server session after saving outputs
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
