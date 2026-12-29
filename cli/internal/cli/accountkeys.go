package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
)

const notPublished = "; no public key was published"

// accountToken returns the API token for a command that needs an account.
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

// accountKeyFailure describes a failed request. consequence ends the message.
func accountKeyFailure(err error, token sendToken, consequence string) error {
	if isRejectedToken(err) {
		return &Error{
			Code:    ExitServer,
			Message: fmt.Sprintf("server error (HTTP 401): %s is invalid, has expired, or has been revoked%s", token.name, consequence),
			Err:     err,
		}
	}
	return &Error{Code: ClassifyError(err), Message: err.Error() + consequence, Err: err}
}

// onlyOnWebsite refuses to change the public keys of the user's own account, which needs the password of the account.
func onlyOnWebsite(command, origin, consequence string) error {
	return &Error{
		Code: ExitUsage,
		Message: fmt.Sprintf("%s does not change the public keys of your own account%s; add and delete them at %s/public-keys",
			command, consequence, origin),
	}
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
	jsonOut := new(bool)
	var toOther *deliveryFlags
	switch action {
	case "publish":
		_ = fs.String("name", "", "") // refused below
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
		switch {
		case d == nil:
			return onlyOnWebsite("key publish without "+toFlag+" and "+fromFlag, origin, notPublished)
		case len(positional) > 1:
			return &Error{Code: ExitUsage, Message: "key publish accepts only one public key or file" + notSubmitted}
		}
		return a.keyDeliver(ctx, d, positional)
	case "list":
		if len(positional) > 0 {
			return &Error{Code: ExitUsage, Message: "key list does not accept arguments"}
		}
		return a.keyList(ctx, origin, env, *jsonOut)
	default:
		return onlyOnWebsite("key delete", origin, "; nothing was deleted")
	}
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
	keys, err := recipient.ParsePrivateKeys(data)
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
		return accountKeyFailure(err, token, "")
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
		key.ID, name, protocol.ShowFingerprint(key.Fingerprint), formatExpiryISO(key.CreatedAt))
}

func (a *App) printKeyHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex key list [--json] [--host <host>]
  secrex key publish [<public key or file>] --to <email> --from <your email>
                     [--message] [--host <host>]

Lists the public keys of your account (secrex.scaletag.top only, up to 5), or
delivers a public key to the account of someone else. 'secrex send --to'
encrypts for all keys of an account.

The website adds and deletes the public keys of your own account:
https://secrex.scaletag.top/public-keys. 'secrex init' also adds one. Without
--to and --from, 'key publish' and 'key delete' change nothing.

Examples:
  secrex key list
  secrex key publish --to EMAIL --from YOUR_EMAIL

Commands:
  list     Show the ID, name, SHA-256 fingerprint, and creation time. Needs an
           API token from 'secrex init', 'secrex token set', or SECREX_TOKEN
  publish  Deliver a post-quantum public key (age1pq1...), given as the key
           or as a file that contains only this key. Without an argument,
           it is the one of secrex/identity.txt in your configuration
           folder (see 'secrex keygen --help')

Publish for someone else:
`+deliveryHelp+`  - With --message, the argument of publish can only be the public key
    itself, not a file.

Flags:
  --to <email>    Deliver the public key to this account (only for publish,
                  needs --from)
  --from <email>  Your own email address (only with --to)
  --message       Ask for a message to the account owner (only with --to)
  --json          Write {"keys": [...]} to stdout. Each key has id, name,
                  fingerprint, and createdAt in milliseconds since 1970
                  (only for list)
  --host <host>   HTTPS host (default: secrex.scaletag.top)
  -h, --help      Show this help

Exit codes:
  0  Done
  2  Wrong flags or input, a change that only the website makes, or no API
     token that can be used
  3  Network error
  4  The server refused the request
  6  Local file error
`)
}
