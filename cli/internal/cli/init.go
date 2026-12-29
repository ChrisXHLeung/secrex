package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/tokenstore"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

const (
	setupCodeEnv = "SECREX_SETUP_TOKEN"

	nothingSaved = "; nothing was sent or saved"
)

// localKey is the key pair in the default place, whose public key init publishes.
type localKey struct {
	path      string
	publicKey string
	// created is the content of the file if this command created it, and nil otherwise.
	created []byte
}

func (a *App) runInit(ctx context.Context, args []string, env secretEnv) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	nameFlag := fs.String("name", "", "")
	sendOnly := fs.Bool("send-only", false, "")
	if err := parseFlags(fs, args, "init"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printInitHelp(a.stdout())
			return nil
		}
		return err
	}
	// A setup code works only once, so everything that can be checked without the server comes before the request.
	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error() + nothingSaved, Err: err}
	}
	name, err := parseKeyName(fs, *nameFlag, nothingSaved)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.stderr(), "Server: %s\n", origin)
	code, err := a.readSetupCode(env.setupCode)
	if err != nil {
		return err
	}
	defer crypto.Wipe(code)

	oldToken, err := tokenstore.Prepare(origin)
	if err != nil {
		return &Error{Code: ExitFile, Message: fmt.Sprintf("cannot save an API token for %s: %v%s", hostOf(origin), err, nothingSaved), Err: err}
	}
	// From here on, an interrupt cancels the request, but cannot stop the command between the answer and saving the token.
	ctx, stop := catchTermination(ctx)
	defer stop()
	var key localKey
	if !*sendOnly {
		if key, err = a.prepareLocalKey(); err != nil {
			return err
		}
		defer crypto.Wipe(key.created)
	}

	answer, err := a.client().Init(ctx, client.InitInput{Origin: origin, SetupCode: code, Name: name, PublicKey: key.publicKey})
	crypto.Wipe(code)
	if err != nil {
		return initFailure(err, key)
	}
	if err := tokenstore.Save(origin, answer.Token); err != nil {
		message := fmt.Sprintf("the server accepted the setup code, but the API token could not be saved: %v. The setup code is used up, and the token is lost. "+
			"Create a new setup code on the website and run 'secrex init' again", err)
		if key.publicKey != "" {
			message += ". The private key stays in " + key.path
		}
		return &Error{Code: ExitFile, Message: message, Err: err}
	}
	return a.reportInit(origin, oldToken, answer, key)
}

// readSetupCode returns a setup code of valid form. No error repeats the input.
func (a *App) readSetupCode(env envValue) ([]byte, error) {
	source := ""
	var raw []byte
	if env.set {
		fmt.Fprintf(a.stderr(), "Reading setup code from %s\n", setupCodeEnv)
		source = " in " + setupCodeEnv
		raw = []byte(env.value)
	} else {
		var err error
		if raw, err = a.readSetupCodeInput(); err != nil {
			return nil, err
		}
	}
	defer crypto.Wipe(raw)
	code := bytes.TrimSpace(raw)
	switch {
	case len(code) == 0 && env.set:
		return nil, &Error{Code: ExitUsage, Message: setupCodeEnv + " is empty" + nothingSaved + "; set it to a setup code, or unset it to type the code"}
	case len(code) == 0:
		return nil, &Error{Code: ExitUsage, Message: "no setup code was entered" + nothingSaved}
	case !protocol.IsValidSetupCode(code):
		return nil, &Error{Code: ExitUsage, Message: "invalid setup code format" + source + " (expected sxu_ followed by 43 characters)" + nothingSaved}
	}
	return bytes.Clone(code), nil
}

func (a *App) readSetupCodeInput() ([]byte, error) {
	if f, ok := a.stdin().(*os.File); ok && ttyinput.IsTerminal(f) {
		prompt := "Setup code (input hidden): "
		if a.menu {
			prompt = "Setup code (input is hidden): "
		}
		raw, err := a.readHidden(f, prompt, "the setup code", true)
		if err != nil {
			return nil, hiddenInputError(err,
				"cannot hide typed input in this terminal; pass the setup code through stdin or "+setupCodeEnv+" instead"+nothingSaved,
				"nothing was sent or saved",
				"failed to read the setup code"+nothingSaved)
		}
		return raw, nil
	}
	raw, err := readLine(a.stdin(), maxControlFileBytes)
	if errors.Is(err, filesafe.ErrInputTooLarge) {
		return nil, &Error{Code: ExitUsage, Message: "the setup code from stdin is too long" + nothingSaved, Err: err}
	}
	if err != nil {
		return nil, &Error{Code: ExitFile, Message: "failed to read the setup code from stdin" + nothingSaved, Err: err}
	}
	return raw, nil
}

// readLine returns the first line that is not blank, or nothing at the end of the input. It does not wait for more input
// after that line.
func readLine(r io.Reader, maxBytes int64) ([]byte, error) {
	line := make([]byte, 0, maxBytes)
	next := make([]byte, 1)
	for total := int64(0); ; {
		n, err := r.Read(next)
		if n > 0 {
			if total++; total > maxBytes {
				crypto.Wipe(line)
				return nil, filesafe.ErrInputTooLarge
			}
			if next[0] == '\n' && len(bytes.TrimSpace(line)) > 0 {
				return line, nil
			}
			line = append(line, next[0])
		}
		if errors.Is(err, io.EOF) {
			return line, nil
		}
		if err != nil {
			crypto.Wipe(line)
			return nil, err
		}
	}
}

// prepareLocalKey reads the private key in the default place, or creates one there if there is none. An existing file is
// never changed.
func (a *App) prepareLocalKey() (localKey, error) {
	fail := func(message string, err error) (localKey, error) {
		return localKey{}, &Error{Code: ExitFile, Message: message + nothingSaved, Err: err}
	}
	path, err := defaultIdentityPath()
	if err != nil {
		return fail(err.Error(), err)
	}
	data, err := filesafe.ReadLimitedInput(path, nil, maxIdentityFileBytes)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return createLocalKey(path)
	case errors.Is(err, filesafe.ErrInputTooLarge):
		return fail(path+" is too large for a private key and was not changed", err)
	case err != nil:
		return fail(path+" cannot be read and was not changed", err)
	}
	defer crypto.Wipe(data)
	publicKey := ""
	keys, err := recipient.ParsePrivateKeys(data)
	if err == nil {
		defer keys.Wipe()
		publicKey, err = keys.PostQuantumPublicKey()
	}
	if err != nil {
		return fail(fmt.Sprintf("%s cannot be used and was not changed: %v", path, err), err)
	}
	return localKey{path: path, publicKey: publicKey}, nil
}

func createLocalKey(path string) (localKey, error) {
	file, publicKey, err := recipient.GeneratePrivateKey(time.Now())
	if err != nil {
		return localKey{}, &Error{Code: ExitCrypto, Message: err.Error() + nothingSaved, Err: err}
	}
	if _, err := filesafe.CreatePrivateFile(path, file); err != nil {
		crypto.Wipe(file)
		return localKey{}, &Error{Code: ExitFile, Message: fmt.Sprintf("cannot save the private key in %s: %v%s", path, err, nothingSaved), Err: err}
	}
	return localKey{path: path, publicKey: publicKey, created: file}, nil
}

// discard removes the file if this command created it and nobody has changed it since. It reports whether no new file is
// left.
func (k localKey) discard() bool {
	if k.created == nil {
		return true
	}
	dir, name := filepath.Split(k.path)
	dir = filepath.Clean(dir)
	data, err := filesafe.ReadPrivateFile(dir, name, maxIdentityFileBytes)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	defer crypto.Wipe(data)
	if !bytes.Equal(data, k.created) {
		return false
	}
	_, err = filesafe.RemovePrivateFile(dir, name)
	return err == nil
}

// initFailure describes a request without a token as its result. If the server certainly did not accept the code, a key
// pair created for it is removed again. Otherwise the key may have been published, so it stays.
func initFailure(err error, key localKey) error {
	var transportErr *transport.Error
	var serverErr *client.ServerError
	uncertain := errors.As(err, &transportErr) && !transportErr.NotSent ||
		errors.As(err, &serverErr) && (serverErr.StatusCode == 408 || serverErr.StatusCode >= 500)
	if uncertain {
		message := err.Error() + ". It is not known whether the server accepted the setup code. No API token was saved on this computer."
		if key.created != nil {
			message += " The new private key stays in " + key.path + "."
		}
		return &Error{Code: ClassifyError(err), Message: message + " If the setup code no longer works, create a new one on the website", Err: err}
	}

	saved := "Nothing was saved."
	if !key.discard() {
		saved = "No API token was saved. The new private key stays in " + key.path + "."
	}
	if client.IsSetupCodeInvalid(err) {
		return &Error{Code: ExitServer, Message: "Setup code expired, already used, or invalid. " + saved, Err: err}
	}
	return &Error{Code: ClassifyError(err), Message: err.Error() + retryHint(err) + ". " + saved, Err: err}
}

// retryHint says when to try again after HTTP 429, and is empty for any other error.
func retryHint(err error) string {
	var serverErr *client.ServerError
	switch {
	case !errors.As(err, &serverErr) || serverErr.StatusCode != 429:
		return ""
	case serverErr.RetryAfter <= 0:
		return "; try again later"
	case serverErr.RetryAfter <= 2*time.Minute:
		return fmt.Sprintf("; try again in %d seconds", int64(serverErr.RetryAfter/time.Second))
	}
	return fmt.Sprintf("; try again in %d minutes", int64((serverErr.RetryAfter+time.Minute-1)/time.Minute))
}

// reportInit shows the result after the token has been saved.
func (a *App) reportInit(origin, oldToken string, answer protocol.InitResponse, key localKey) error {
	w := a.stdout()
	shown := func(token string) string { return protocol.MaskAPIToken(token) + " " }
	if a.menu {
		shown = func(string) string { return "" } // the menu shows no part of a token
	}
	if oldToken != "" && oldToken != answer.Token {
		fmt.Fprintf(w, "Replaced local token: %s(still active on server until revoked at %s/tokens)\n", shown(oldToken), origin)
	}
	machine, err := protocol.ParseAccountKeyName(answer.MachineName)
	if err != nil {
		machine = "(the server sent no valid name)"
	}
	fmt.Fprintf(w, "Machine:  %s\nToken:    %s(saved, 0600)\n", machine, shown(answer.Token))
	host := hostArg(origin)
	if key.publicKey == "" {
		fmt.Fprintf(w, "Pubkey:   skipped\n\nNext:\n  secrex send --to <email> --email%s\n", host)
		return nil
	}

	state := "reused"
	if key.created != nil {
		state = "created"
	}
	fmt.Fprintf(w, "Key:      %s (0600) %s\n", state, key.path)
	fingerprint := protocol.Fingerprint(key.publicKey)
	status := answer.PubkeyStatus
	switch {
	case status == protocol.PubkeyLimitReached:
		fmt.Fprintf(w, "Pubkey:   NOT published: account limit %d/%d\nSetup code is consumed. Do not re-run 'secrex init'.\n",
			protocol.MaxAccountKeys, protocol.MaxAccountKeys)
		fmt.Fprintf(w, "Public key:\n%s\n", key.publicKey)
		return &Error{
			Code: ExitServer,
			Message: fmt.Sprintf("the API token and the private key are saved, but the public key was not published. Delete a public key at %s/public-keys, then add this one there",
				origin),
		}
	case status != protocol.PubkeyPublished && status != protocol.PubkeyExisting,
		!protocol.IsValidAccountKeyID(answer.KeyID), answer.Fingerprint != fingerprint:
		fmt.Fprintf(w, "Pubkey:   unknown\nSetup code is consumed. Do not re-run 'secrex init'.\nPublic key:\n%s\n", key.publicKey)
		return &Error{
			Code: ExitNetwork,
			Message: fmt.Sprintf("the API token and the private key are saved, but the answer of the server about the public key is not valid. 'secrex key list%s' shows the published keys, and %s/public-keys adds this one",
				host, origin),
		}
	}
	fmt.Fprintf(w, "Pubkey:   %s\n  ID:          %s\n  Fingerprint: %s\n", status, answer.KeyID, protocol.ShowFingerprint(fingerprint))
	fmt.Fprintf(w, "\nNext:\n  secrex send --to <email> --email%s\n  secrex inbox%s\n  secrex receive <ID>%s\n", host, host, host)
	return nil
}

func (a *App) printInitHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex init [--name <name>] [--send-only] [--host <host>]

Sets up this computer for your account on secrex.scaletag.top with a
one-time setup code from the website: saves an API token, creates a key
pair, and publishes the public key.

Examples:
  secrex init
  secrex init --name laptop --send-only

The setup code starts with sxu_ and works once. It is read from
SECREX_SETUP_TOKEN, a hidden prompt, or one line of stdin.

What is saved:
  API token    For the host, in place of a token saved before. The old one
               stays valid on the server until it is revoked there
  Private key  In secrex/identity.txt in your configuration folder (see
               'secrex keygen --help'). If the file exists, its key is used

Flags:
  --name <name>  Name of this computer, 1 to 64 characters (default: chosen
                 by the server)
  --send-only    Save only the API token; no key pair, nothing published
  --host <host>  HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help

Exit codes:
  0  Set up
  2  Wrong flags or input
  3  Network error; the code may be used. The request is not repeated
  4  The server refused the code, or 5 public keys are already published:
     the token and private key are saved; delete a key on the website,
     then add the public key that was shown there
  5  Key error
  6  Local file error
`)
}
