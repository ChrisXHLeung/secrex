package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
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

func (a *App) runKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	out := fs.String("out", "", "")
	useStdout := fs.Bool("stdout", false, "")
	if err := parseFlags(fs, args, "keygen"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printKeygenHelp(a.stdout())
			return nil
		}
		return err
	}
	const noKey = "; no key was created"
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
		return &Error{
			Code:    ExitFile,
			Message: fmt.Sprintf("%s already exists and was not changed%s; use --out <file> to save a new key somewhere else", path, noKey),
			Err:     err,
		}
	}
	if err != nil {
		return &Error{Code: ExitFile, Message: fmt.Sprintf("cannot save the private key in %s: %v%s", path, err, noKey), Err: err}
	}
	fmt.Fprintf(a.stderr(), "Private key: saved to %s (0600)\nPublic key:\n", saved)
	if _, err := fmt.Fprintln(a.stdout(), publicKey); err != nil {
		return &Error{Code: ExitFile, Message: "failed to write the public key to stdout; it is also in the file with the private key", Err: err}
	}
	return nil
}

func (a *App) printKeygenHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex keygen [--out <file> | --stdout]

Creates a key pair to receive secrets without a password. The sender uses the public key with
'secrex send --to-key', and 'secrex receive' opens the secret with the private key.

The keys are post-quantum hybrid keys (ML-KEM-768 with X25519) in the age format. The public key starts
with age1pq1 and the private key with AGE-SECRET-KEY-PQ-1.

By default, the private key is saved in secrex/identity.txt in your configuration directory
($XDG_CONFIG_HOME or ~/.config on Linux, ~/Library/Application Support on macOS, %AppData% on Windows),
where 'secrex receive' finds it by itself. An existing file is never overwritten.

Output:
  With a file    stdout has only the public key, on one line. stderr has the path of the file.
  With --stdout  stdout has the content of a private key file: the lines "# created: ..." and
                 "# public key: ...", then the private key. stderr has "Public key: " and the public key.

Flags:
  --out <file>  Save the private key in this new 0600 file. A missing folder is created
  --stdout      Write the private key to stdout and save nothing
  -h, --help    Show this help
`)
}
