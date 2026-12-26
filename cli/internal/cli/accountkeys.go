package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const notPublished = "; no public key was published"

// accountToken returns the API token for a command that manages the public keys of an account.
func (a *App) accountToken(origin string, env secretEnv, command, consequence string) (sendToken, error) {
	token, err := a.resolveToken(origin, env.token, consequence)
	if err != nil {
		return sendToken{}, err
	}
	if token.value == "" {
		variables := tokenEnv
		if origin != protocol.DefaultOrigin {
			variables = fmt.Sprintf("%s together with %s=%s", tokenEnv, tokenHostEnv, hostOf(origin))
		}
		return sendToken{}, &Error{
			Code: ExitUsage,
			Message: fmt.Sprintf("%s requires an API token, but none is saved for %s%s; run 'secrex token set%s' first, or set %s",
				command, hostOf(origin), consequence, hostArg(origin), variables),
		}
	}
	return token, nil
}

// accountKeyFailure describes a failed request. uncertain says what may have happened if the result is not known.
func accountKeyFailure(err error, token sendToken, origin, consequence, uncertain string) error {
	var transportErr *transport.Error
	var serverErr *client.ServerError
	switch {
	case isRejectedToken(err):
		return &Error{
			Code:    ExitServer,
			Message: fmt.Sprintf("server error (HTTP 401): %s is invalid or has been revoked%s", token.name, consequence),
			Err:     err,
		}
	case errors.As(err, &transportErr) && !transportErr.NotSent, errors.As(err, &serverErr) && serverErr.StatusCode >= 500:
		if uncertain != "" {
			return &Error{
				Code:    ClassifyError(err),
				Message: fmt.Sprintf("%v; %s; 'secrex key list%s' shows the published keys", err, uncertain, hostArg(origin)),
				Err:     err,
			}
		}
	}
	return &Error{Code: ClassifyError(err), Message: err.Error() + consequence, Err: err}
}

func (a *App) publishKey(ctx context.Context, origin string, token sendToken, publicKey, name string) (protocol.AccountKey, error) {
	key, err := a.client().PublishKey(ctx, origin, token.value, publicKey, name)
	if err != nil {
		return key, accountKeyFailure(err, token, origin, notPublished, "the public key may have been published")
	}
	return key, nil
}

func parseKeyName(fs *flag.FlagSet, raw, consequence string) (string, error) {
	if !flagGiven(fs, "name") {
		return "", nil
	}
	name, err := protocol.ParseAccountKeyName(raw)
	if err != nil {
		return "", &Error{Code: ExitUsage, Message: "--name: " + err.Error() + consequence, Err: err}
	}
	return name, nil
}

func (a *App) runKey(ctx context.Context, args []string, env secretEnv) error {
	if len(args) == 0 {
		return &Error{Code: ExitUsage, Message: "key requires a subcommand: publish, list, or delete (run 'secrex key --help' for usage)"}
	}
	action := args[0]
	switch action {
	case "-h", "--help":
		a.printKeyHelp(a.stdout())
		return nil
	case "publish", "list", "delete":
	default:
		// Never echo the argument: it may be a key typed by mistake.
		return &Error{Code: ExitUsage, Message: "unknown key subcommand (use publish, list, or delete)"}
	}

	fs := flag.NewFlagSet("key "+action, flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	name, jsonOut := new(string), new(bool)
	var toOther *deliveryFlags
	switch action {
	case "publish":
		fs.StringVar(name, "name", "", "")
		toOther = addDeliveryFlags(fs)
		if err := refuseMessageValue(fs, args[1:], notSubmitted); err != nil {
			return err
		}
	case "list":
		fs.BoolVar(jsonOut, "json", false, "")
	}
	flagArgs, positional := splitPositional(fs, args[1:])
	if err := parseFlags(fs, flagArgs, "key "+action); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printKeyHelp(a.stdout())
			return nil
		}
		return err
	}
	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}

	switch action {
	case "publish":
		d, err := toOther.parse(fs, origin, notSubmitted)
		if err != nil {
			return err
		}
		if d != nil && d.withMessage {
			return a.keyDeliver(ctx, d, positional)
		}
		if len(positional) > 1 {
			consequence := notPublished
			if d != nil {
				consequence = notSubmitted
			}
			return &Error{Code: ExitUsage, Message: "key publish accepts only one public key or file" + consequence}
		}
		keyName, err := parseKeyName(fs, *name, notPublished)
		if err != nil {
			return err
		}
		if d != nil {
			return a.keyDeliver(ctx, d, positional)
		}
		return a.keyPublish(ctx, origin, env, positional, keyName)
	case "list":
		if len(positional) > 0 {
			return &Error{Code: ExitUsage, Message: "key list does not accept arguments"}
		}
		return a.keyList(ctx, origin, env, *jsonOut)
	default:
		if len(positional) != 1 || !protocol.IsValidAccountKeyID(positional[0]) {
			return &Error{Code: ExitUsage, Message: "key delete requires one ID from 'secrex key list' (sxp_ followed by 16 hexadecimal digits); nothing was deleted"}
		}
		return a.keyDelete(ctx, origin, env, positional[0])
	}
}

func (a *App) keyPublish(ctx context.Context, origin string, env secretEnv, args []string, name string) error {
	var publicKey string
	var err error
	if len(args) == 0 {
		publicKey, err = a.defaultPublicKey(notPublished, "'secrex keygen --publish' creates and publishes a key, and 'secrex key publish <public key or file>' publishes another one")
	} else {
		publicKey, err = readPublicKey(args[0], notPublished)
	}
	if err != nil {
		return err
	}
	token, err := a.accountToken(origin, env, "key publish", notPublished)
	if err != nil {
		return err
	}
	key, err := a.publishKey(ctx, origin, token, publicKey, name)
	if err != nil {
		return err
	}
	a.printAccountKey(a.stdout(), key)
	return nil
}

// readPublicKey returns the public key that arg is, or that the file arg contains. No error repeats arg, which may be
// a private key given by mistake. consequence says in every error what did not happen.
func readPublicKey(arg, consequence string) (string, error) {
	const source = "key publish"
	text := []byte(arg)
	switch {
	case recipient.ContainsPrivateKey(text):
		return "", &Error{Code: ExitUsage, Message: source + ": " + recipient.ErrPrivateKey.Error() + consequence, Err: recipient.ErrPrivateKey}
	case arg == "" || arg == "-":
		return "", &Error{Code: ExitUsage, Message: source + " requires a public key (age1pq1...) or the path of a file with one" + consequence}
	case !recipient.LooksLikeKey(arg):
		var err error
		text, err = filesafe.ReadLimitedInput(arg, nil, maxPublicKeyFileBytes)
		if errors.Is(err, filesafe.ErrInputTooLarge) {
			return "", &Error{Code: ExitUsage, Message: source + ": the file is too large" + consequence, Err: err}
		}
		if err != nil {
			return "", &Error{Code: ExitFile, Message: source + ": the argument is not a public key (age1pq1...), and no file with this name can be read" + consequence}
		}
		defer crypto.Wipe(text)
	}
	publicKey, err := recipient.SinglePostQuantum(text)
	if err != nil {
		message := source + ": " + err.Error() + consequence
		if errors.Is(err, recipient.ErrPrivateKey) {
			message += "; without an argument, the command uses the public key that belongs to " + identityFileName
		}
		return "", &Error{Code: ExitUsage, Message: message, Err: err}
	}
	return publicKey, nil
}

// defaultPublicKey computes the public key from the private key that keygen saved in the default place. consequence
// says in every error what did not happen, and hint ends the message if there is no such file.
func (a *App) defaultPublicKey(consequence, hint string) (string, error) {
	path, err := defaultIdentityPath()
	if err != nil {
		return "", &Error{Code: ExitFile, Message: err.Error() + consequence, Err: err}
	}
	data, err := filesafe.ReadLimitedInput(path, nil, maxIdentityFileBytes)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", &Error{Code: ExitFile, Message: path + " does not exist" + consequence + "; " + hint, Err: err}
	case errors.Is(err, filesafe.ErrInputTooLarge):
		return "", &Error{Code: ExitUsage, Message: path + " is too large for a private key" + consequence, Err: err}
	case err != nil:
		return "", &Error{Code: ExitFile, Message: path + " cannot be read" + consequence, Err: err}
	}
	defer crypto.Wipe(data)
	keys, err := recipient.ParsePrivateKeys(data, func() []byte { return nil }, a.passphraseFor(path))
	if err != nil {
		return "", &Error{Code: ExitUsage, Message: fmt.Sprintf("%s cannot be used: %v%s", path, err, consequence), Err: err}
	}
	defer keys.Wipe()
	publicKey, err := keys.PostQuantumPublicKey()
	if err != nil {
		return "", &Error{Code: ExitUsage, Message: fmt.Sprintf("%s cannot be used: %v%s; give the public key as an argument", path, err, consequence), Err: err}
	}
	return publicKey, nil
}

func (a *App) keyList(ctx context.Context, origin string, env secretEnv, jsonOut bool) error {
	token, err := a.accountToken(origin, env, "key list", "")
	if err != nil {
		return err
	}
	keys, err := a.client().ListAccountKeys(ctx, origin, token.value)
	if err != nil {
		return accountKeyFailure(err, token, origin, "", "")
	}
	if jsonOut {
		enc := json.NewEncoder(a.stdout())
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(protocol.AccountKeyList{Keys: keys}); err != nil {
			return &Error{Code: ExitFile, Message: "failed to write JSON output", Err: err}
		}
		return nil
	}
	if len(keys) == 0 {
		fmt.Fprintf(a.stdout(), "No public key is published for your account on %s.\n", hostOf(origin))
		return nil
	}
	for i, key := range keys {
		if i > 0 {
			fmt.Fprintln(a.stdout())
		}
		a.printAccountKey(a.stdout(), key)
	}
	return nil
}

// printAccountKey shows a published key. The name comes from the server, so control characters are shown as codes.
func (a *App) printAccountKey(w io.Writer, key protocol.AccountKey) {
	name, _ := visibleText(key.Name)
	fmt.Fprintf(w, "ID:          %s\nName:        %s\nFingerprint: %s\nCreated at:  %s\n",
		key.ID, name, key.Fingerprint, formatExpiryISO(key.CreatedAt))
}

func (a *App) keyDelete(ctx context.Context, origin string, env secretEnv, id string) error {
	const notDeleted = "; nothing was deleted"
	token, err := a.accountToken(origin, env, "key delete", notDeleted)
	if err != nil {
		return err
	}
	err = a.client().DeleteAccountKey(ctx, origin, token.value, id)
	if errors.Is(err, client.ErrNoAccountKey) {
		return &Error{Code: ExitServer, Message: err.Error() + notDeleted, Err: err}
	}
	if err != nil {
		return accountKeyFailure(err, token, origin, notDeleted, "the public key may have been deleted")
	}
	fmt.Fprintf(a.stdout(), "Public key %s deleted from your account on %s.\n", id, hostOf(origin))
	return nil
}

func (a *App) printKeyHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex key publish [<public key or file>] [--name <name>] [--host <host>]
  secrex key publish [<public key or file>] --to <email> --from <your email> [--message] [--host <host>]
  secrex key list [--json] [--host <host>]
  secrex key delete <key ID> [--host <host>]

Manages the public keys of your account. 'secrex send --to <email>' encrypts a secret for all public keys
that the account with this email address has published. An account can have up to 5. With --to and --from,
'key publish' delivers the public key to the account of someone else instead (see below).

These commands work only with the closed-source server secrex.scaletag.top, not with the open-source
server. Without --to, they need an API token: one saved with 'secrex token set', or the environment variable
SECREX_TOKEN (see 'secrex send --help'). The short-lived tokens of GitHub Actions OIDC do not work.

Commands:
  publish  Publish a post-quantum public key (age1pq1...). The argument is the key, or the path of a file
           that contains only this key, besides empty lines and lines that start with "#". Without an
           argument, the public key is computed from the private key in secrex/identity.txt in your
           configuration directory (see 'secrex keygen --help'). A private key is never sent, and it is
           refused as an argument.
  list     Show the ID, name, fingerprint, and creation time of every published key. The fingerprint is
           the SHA-256 hash of the text of the public key.
  delete   Delete a published key by its ID. The private key on your computer stays as it is.

Publish for someone else:
`+deliveryHelp+`  - With --message, the argument of publish can only be the public key itself, not a file.

Flags:
  --name <name>  Name of the published key, 1 to 64 characters (only for publish, not with --to)
  --to <email>   Deliver the public key to the account with this email address (only for publish, needs --from)
  --from <email> Your own email address (only with --to)
  --message      Ask for a message to the owner of the account, or read it from stdin (only with --to)
  --json         Write {"keys": [{"id", "name", "fingerprint", "createdAt"}]} to stdout, with createdAt in
                 milliseconds since 1970 (only for list)
  --host <host>  Secrex HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help
`)
}
