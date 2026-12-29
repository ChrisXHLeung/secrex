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

func (a *App) runKeygen(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	out := fs.String("out", "", "")
	useStdout := fs.Bool("stdout", false, "")
	publish := fs.Bool("publish", false, "")
	_ = fs.String("name", "", "") // refused below
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	preset := fs.Bool("preset", false, "")
	replace := fs.Bool("replace", false, "")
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
	case *preset && (*publish || *replace || toOther.given() || flagGiven(fs, "name") || flagGiven(fs, "host")):
		return &Error{Code: ExitUsage, Message: "--preset can be used only with --out or --stdout" + noKey}
	case *publish && *useStdout:
		return &Error{Code: ExitUsage, Message: "--publish and --stdout cannot be used together" + noKey}
	case !*publish && flagGiven(fs, "name"):
		return &Error{Code: ExitUsage, Message: "keygen does not accept --name; the website names the public keys of your own account" + noKey}
	case !*publish && flagGiven(fs, "host"):
		return &Error{Code: ExitUsage, Message: "keygen accepts --host only together with --publish" + noKey}
	case !*publish && *replace:
		return &Error{Code: ExitUsage, Message: "keygen accepts " + replaceFlag + " only together with --publish" + noKey}
	case *replace && flagGiven(fs, "out"):
		return &Error{Code: ExitUsage, Message: replaceFlag + " and --out cannot be used together" + noKey}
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
	} else if !*useStdout && !*preset {
		var err error
		if path, err = defaultIdentityPath(); err != nil {
			return &Error{Code: ExitFile, Message: err.Error() + "; use --out <file>" + noKey, Err: err}
		}
	}

	if *preset {
		return a.generatePresetKey(path, noKey)
	}

	var d *delivery
	var existing *existingKey
	if *publish {
		origin, err := protocol.ValidateHost(*hostFlag)
		if err != nil {
			return &Error{Code: ExitUsage, Message: err.Error() + noKey, Err: err}
		}
		if d, err = toOther.parse(fs, origin, noKey); err != nil {
			return err
		}
		if d == nil {
			return onlyOnWebsite("keygen --publish without "+toFlag+" and "+fromFlag, origin, noKey)
		}
		consequence := noKey
		if flagGiven(fs, "out") {
			// Nobody should type a message for nothing. Creating the file checks this again.
			if _, err := os.Lstat(path); err == nil {
				return existingKeyFileError(path, noKey, filesafe.ErrFileExists)
			}
		} else if existing, err = findExistingKey(path); err != nil {
			return err
		} else if existing != nil {
			defer crypto.Wipe(existing.data)
			consequence = nothingWithExisting
			if existing.replace = *replace; !*replace {
				if err := a.chooseExistingKey(existing); err != nil {
					return err
				}
			}
		}
		if err := d.readMessage(a, consequence); err != nil {
			return err
		}
		if existing != nil {
			return a.publishExisting(ctx, existing, d)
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
		exists := existingKeyFileError(path, noKey, err)
		if d == nil && !flagGiven(fs, "out") {
			exists.Message += ". This command submits its public key to someone else:\n  secrex key publish --to <their email> --from <your email>"
		}
		return exists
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
		return &Error{Code: ExitFile, Message: message, Err: err}
	}
	if d == nil {
		return nil
	}
	if err := d.submit(ctx, a, publicKey, a.stderr()); err != nil {
		return afterwards(err)
	}
	return nil
}

// publishExisting submits the public key of the existing key pair, or of a new one that takes its place.
func (a *App) publishExisting(ctx context.Context, existing *existingKey, d *delivery) error {
	if !existing.unchanged() {
		return existing.changedError()
	}
	publicKey, backup := existing.publicKey, ""
	result := "The private key in " + existing.path + " was not changed. This command submits its public key again:"
	if existing.replace {
		var err error
		if publicKey, backup, err = existing.replaceWithNew(time.Now()); err != nil {
			return err
		}
		result = fmt.Sprintf("The new private key is saved in %s, and the old one in %s. This command submits the new public key without creating another pair:", existing.path, backup)
		fmt.Fprintf(a.stderr(), "Old private key: saved to %s (0600)\nPrivate key: saved to %s (0600)\nPublic key:\n", backup, existing.path)
	} else {
		fmt.Fprintf(a.stderr(), "Private key: kept in %s (not changed)\nPublic key:\n", existing.path)
	}
	var err error
	if _, writeErr := fmt.Fprintln(a.stdout(), publicKey); writeErr != nil {
		err = &Error{Code: ExitFile, Message: "failed to write the public key to stdout" + notSubmitted, Err: writeErr}
	} else {
		err = d.submit(ctx, a, publicKey, a.stderr())
	}
	if backup != "" {
		a.printReplaced(d, backup)
	}
	if err != nil {
		return &Error{Code: ClassifyError(err), Message: fmt.Sprintf("%v. %s\n  %s", err, result, d.retryCommand("")), Err: err}
	}
	return nil
}

// generatePresetKey writes a new preset key to a new file, or to stdout if path is empty.
func (a *App) generatePresetKey(path, noKey string) error {
	key, err := crypto.GeneratePresetKey()
	if err != nil {
		return &Error{Code: ExitCrypto, Message: "failed to generate a preset key" + noKey, Err: err}
	}
	line := append(make([]byte, 0, len(key)+1), key...)
	line = append(line, '\n')
	defer crypto.Wipe(line)
	crypto.Wipe(key)
	if path == "" {
		if _, err := a.stdout().Write(line); err != nil {
			return &Error{Code: ExitFile, Message: "failed to write the preset key to stdout", Err: err}
		}
		return nil
	}
	saved, err := filesafe.CreatePrivateFile(path, line)
	if errors.Is(err, filesafe.ErrFileExists) {
		return existingKeyFileError(path, noKey, err)
	}
	if err != nil {
		return &Error{Code: ExitFile, Message: fmt.Sprintf("cannot save the preset key in %s: %v%s", path, err, noKey), Err: err}
	}
	fmt.Fprintf(a.stderr(), "Preset key: saved to %s (0600)\n", saved)
	return nil
}

func existingKeyFileError(path, consequence string, err error) *Error {
	return &Error{
		Code:    ExitFile,
		Message: fmt.Sprintf("%s already exists and was not changed%s; use --out <file> to save a new key somewhere else", path, consequence),
		Err:     err,
	}
}

func (a *App) printKeygenHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex keygen [--out <file> | --stdout]
  secrex keygen --preset [--out <file> | --stdout]
  secrex keygen --publish --to <email> --from <your email> [--message]
                [--host <host>] [--out <file> | --replace]

Creates a post-quantum key pair. Senders use the public key with
'secrex send --to-key'; 'secrex receive' finds the private key by itself.
With --preset, creates a preset key instead. Without --publish, uses no
network.

Examples (replace EMAIL and YOUR_EMAIL):
  secrex keygen
  secrex keygen --preset --out preset.txt
  secrex keygen --publish --to EMAIL --from YOUR_EMAIL

Output:
  The private key is saved in secrex/identity.txt in your configuration
  folder: $XDG_CONFIG_HOME or ~/.config on Linux, ~/Library/Application
  Support on macOS, %AppData% on Windows. An existing file is never
  overwritten without a backup, and only by --publish. stdout has only the
  public key, which starts with age1pq1.
  With --stdout, stdout has the content of a private key file instead.

For your own account (secrex.scaletag.top only):
  Add the public key at https://secrex.scaletag.top/public-keys. 'secrex init'
  creates a key pair and adds its public key in one step.

Preset key:
  --preset makes 256 random bits, written as 64 characters: 13 groups of 4
  with hyphens. The key goes to stdout, or with --out to a new 0600 file. To
  send with it (secrex send --key-file), first save it at
  https://secrex.scaletag.top/preset-keys. The recipient opens the secret with
  the same key: secrex receive SECREX_ID --key-file preset.txt

Publish for someone else (secrex.scaletag.top only):
`+deliveryHelp+`  - If the public key cannot be submitted, the key pair stays saved, and the
    error shows the command that submits it later.

If secrex/identity.txt already has a private key, --publish without --out:
  - At a terminal, asks whether to submit its public key, which is the
    default, or to create a new key pair.
  - Without a terminal, submits its public key. The file is not changed.
  - With --replace, creates a new key pair without asking. The old file is
    first saved next to it as identity.txt.old-<UTC time> (0600). Secrets for
    the old public key open with 'secrex receive SECREX_ID --identity FILE'.
  A file that has no usable private key is never changed.

Flags:
  --out <file>    Save the key in this new 0600 file. A missing folder is
                  created
  --stdout        Write the private key to stdout and save nothing
  --preset        Create a preset key and no key pair
  --publish       Deliver the public key (needs --to and --from)
  --to <email>    Deliver the public key to this account (only with
                  --publish, needs --from)
  --from <email>  Your own email address (only with --to)
  --message       Ask for a message to the account owner (only with --to)
  --replace       Replace an existing private key after a backup (only with
                  --publish, not with --out)
  --host <host>   HTTPS host (only with --publish, default:
                  secrex.scaletag.top)
  -h, --help      Show this help

Exit codes:
  0  Created (and delivered, if asked), or the existing key delivered
  2  Wrong flags or input; nothing was created
  3  Network error
  4  The server refused the public key; the key pair stays saved
  5  Key error
  6  Local file error, or the existing private key cannot be used
`)
}
