package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/tokenstore"
)

const identityFileName = "identity.txt"

// defaultIdentityPath is where keygen saves a private key and where receive looks for one.
func defaultIdentityPath() (string, error) {
	dir, err := tokenstore.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, identityFileName), nil
}

func (a *App) runKeygen(ctx context.Context, args []string, env secretEnv) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	out := fs.String("out", "", "")
	useStdout := fs.Bool("stdout", false, "")
	publish := fs.Bool("publish", false, "")
	nameFlag := fs.String("name", "", "")
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	toOther := addDeliveryFlags(fs)
	const noKey = "; no key was created"
	if err := refuseMessageValue(fs, args, noKey); err != nil {
		return err
	}
	if err := parseFlags(fs, args, "keygen"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printKeygenHelp(a.stdout())
			return nil
		}
		return err
	}
	switch {
	case *publish && *useStdout:
		return &Error{Code: ExitUsage, Message: "--publish and --stdout cannot be used together" + noKey}
	case !*publish && flagGiven(fs, "name"):
		return &Error{Code: ExitUsage, Message: "keygen accepts --name only together with --publish" + noKey}
	case !*publish && flagGiven(fs, "host"):
		return &Error{Code: ExitUsage, Message: "keygen accepts --host only together with --publish" + noKey}
	case !*publish && toOther.given():
		return &Error{Code: ExitUsage, Message: "keygen accepts --to, --from, and --message only together with --publish" + noKey}
	}
	path := *out
	if flagGiven(fs, "out") {
		switch {
		case *useStdout:
			return &Error{Code: ExitUsage, Message: "--out and --stdout cannot be used together" + noKey}
		case path == "" || path == "-":
			return &Error{Code: ExitUsage, Message: "--out requires the path of a new file; use --stdout for standard output" + noKey}
		}
	} else if !*useStdout {
		var err error
		if path, err = defaultIdentityPath(); err != nil {
			return &Error{Code: ExitFile, Message: err.Error() + "; use --out <file>" + noKey, Err: err}
		}
	}

	var origin, name string
	var token sendToken
	var d *delivery
	if *publish {
		var err error
		if name, err = parseKeyName(fs, *nameFlag, noKey); err != nil {
			return err
		}
		if origin, err = protocol.ValidateHost(*hostFlag); err != nil {
			return &Error{Code: ExitUsage, Message: err.Error() + noKey, Err: err}
		}
		if d, err = toOther.parse(fs, origin, noKey); err != nil {
			return err
		}
		if d == nil {
			if token, err = a.accountToken(origin, env, "keygen --publish", noKey); err != nil {
				return err
			}
		} else {
			// Nobody should type a message for nothing. Creating the file checks this again.
			if _, err := os.Lstat(path); err == nil {
				return existingKeyFileError(path, noKey, filesafe.ErrFileExists)
			}
			if err := d.readMessage(a, noKey); err != nil {
				return err
			}
		}
	}

	file, publicKey, err := recipient.GeneratePrivateKey(time.Now())
	if err != nil {
		return &Error{Code: ExitCrypto, Message: err.Error(), Err: err}
	}
	defer crypto.Wipe(file)

	if *useStdout {
		if _, err := a.stdout().Write(file); err != nil {
			return &Error{Code: ExitFile, Message: "failed to write the private key to stdout", Err: err}
		}
		fmt.Fprintf(a.stderr(), "Public key: %s\n", publicKey)
		return nil
	}

	saved, err := filesafe.CreatePrivateFile(path, file)
	if errors.Is(err, filesafe.ErrFileExists) {
		return existingKeyFileError(path, noKey, err)
	}
	if err != nil {
		return &Error{Code: ExitFile, Message: fmt.Sprintf("cannot save the private key in %s: %v%s", path, err, noKey), Err: err}
	}
	fmt.Fprintf(a.stderr(), "Private key: saved to %s (0600)\nPublic key:\n", saved)
	// afterwards adds to an error how to submit the public key of the new pair.
	afterwards := func(err error) error {
		argument := ""
		if flagGiven(fs, "out") {
			argument = publicKey
		}
		return &Error{
			Code: ClassifyError(err),
			Message: fmt.Sprintf("%v. The key pair was created, and the private key is saved in %s. This command submits the public key without creating a new pair:\n  %s",
				err, saved, d.retryCommand(argument)),
			Err: err,
		}
	}
	if _, err := fmt.Fprintln(a.stdout(), publicKey); err != nil {
		message := "failed to write the public key to stdout; it is also in the file with the private key"
		if d != nil {
			return afterwards(&Error{Code: ExitFile, Message: message + notSubmitted, Err: err})
		}
		if *publish {
			message += notPublished
		}
		return &Error{Code: ExitFile, Message: message, Err: err}
	}
	if !*publish {
		return nil
	}
	if d != nil {
		if err := d.submit(ctx, a, publicKey, a.stderr()); err != nil {
			return afterwards(err)
		}
		return nil
	}
	key, err := a.publishKey(ctx, origin, token, publicKey, name)
	if err != nil {
		argument := ""
		if flagGiven(fs, "out") {
			argument = " <public key>"
		}
		return &Error{
			Code: ClassifyError(err),
			Message: fmt.Sprintf("%v. The key pair was created, and the private key is saved in %s. 'secrex key publish%s%s' publishes the public key without creating a new pair",
				err, saved, argument, hostArg(origin)),
			Err: err,
		}
	}
	fmt.Fprintf(a.stderr(), "Published for your account on %s:\n", hostOf(origin))
	a.printAccountKey(a.stderr(), key)
	return nil
}

func existingKeyFileError(path, consequence string, err error) error {
	return &Error{
		Code:    ExitFile,
		Message: fmt.Sprintf("%s already exists and was not changed%s; use --out <file> to save a new key somewhere else", path, consequence),
		Err:     err,
	}
}

func (a *App) printKeygenHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex keygen [--out <file> | --stdout]
  secrex keygen --publish [--name <name>] [--host <host>] [--out <file>]
  secrex keygen --publish --to <email> --from <your email> [--message]
                [--host <host>] [--out <file>]

Creates a post-quantum key pair. Senders use the public key with
'secrex send --to-key'; 'secrex receive' finds the private key by itself.

Examples:
  secrex keygen
  secrex keygen --publish --name laptop

Output:
  The private key is saved in secrex/identity.txt in your configuration
  folder: $XDG_CONFIG_HOME or ~/.config on Linux, ~/Library/Application
  Support on macOS, %AppData% on Windows. An existing file is never
  overwritten. stdout has only the public key, which starts with age1pq1.
  With --stdout, stdout has the content of a private key file instead.

Publish for your account (secrex.scaletag.top only):
  With --publish, 'secrex send --to' finds the public key. This needs an
  API token (see 'secrex key --help'). If the key cannot be published, the
  key pair stays saved, and 'secrex key publish' publishes it later.

Publish for someone else (secrex.scaletag.top only):
`+deliveryHelp+`  - If the public key cannot be submitted, the key pair stays saved, and the
    error shows the command that submits it later.

Flags:
  --out <file>    Save the private key in this new 0600 file. A missing
                  folder is created
  --stdout        Write the private key to stdout and save nothing
  --publish       Also publish the public key
  --name <name>   Name of the published key, 1 to 64 characters (only with
                  --publish, not with --to)
  --to <email>    Deliver the public key to this account (only with
                  --publish, needs --from)
  --from <email>  Your own email address (only with --to)
  --message       Ask for a message to the account owner (only with --to)
  --host <host>   HTTPS host (only with --publish, default:
                  secrex.scaletag.top)
  -h, --help      Show this help

Exit codes:
  0  Created (and published, if asked)
  2  Wrong flags or input
  3  Network error
  4  The server refused the public key; the key pair stays saved
  5  Key error
  6  Local file error
`)
}
