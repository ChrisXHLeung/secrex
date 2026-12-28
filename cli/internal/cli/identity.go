package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

const (
	identityEnv  = "SECREX_IDENTITY"
	identityFlag = "--identity"

	maxIdentityFileBytes int64 = 64 * 1024
)

// identitySource says where a private key that the user chose comes from. The flag comes first.
type identitySource struct {
	file      string
	fileGiven bool
	env       envValue
}

func (s identitySource) given() bool {
	return s.fileGiven || s.env.set
}

func (s identitySource) name() string {
	if s.fileGiven {
		return "the private key from " + identityFlag
	}
	return "the private key in " + identityEnv
}

// readIdentity returns the private key that the user chose. Errors never repeat its content.
func (a *App) readIdentity(s identitySource) (*recipient.PrivateKeys, error) {
	data := []byte(s.env.value)
	sshPublicKey := func() []byte { return nil }
	if s.fileGiven {
		if s.file == "-" && a.stdinIsTerminal() {
			return nil, &Error{Code: ExitUsage, Message: identityFlag + " - reads the private key from a pipe or file, not from a terminal; use " + identityFlag + " <path>" + notOpened}
		}
		var err error
		data, err = filesafe.ReadLimitedInput(s.file, a.stdin(), maxIdentityFileBytes)
		if errors.Is(err, filesafe.ErrInputTooLarge) {
			return nil, &Error{Code: ExitUsage, Message: s.name() + " is too large" + notOpened, Err: err}
		}
		if err != nil {
			return nil, &Error{Code: ExitFile, Message: "failed to read the private key file" + notOpened, Err: err}
		}
		if s.file != "-" {
			sshPublicKey = sshPublicKeyOf(s.file)
		}
	}
	defer crypto.Wipe(data)
	keys, err := recipient.ParsePrivateKeys(data, sshPublicKey, a.passphraseFor(s.name()))
	if err != nil {
		return nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("%s cannot be used: %v%s", s.name(), err, notOpened), Err: err}
	}
	return keys, nil
}

// sshPublicKeyOf reads the public key that ssh-keygen saves next to a private key.
func sshPublicKeyOf(path string) func() []byte {
	return func() []byte {
		data, err := filesafe.ReadLimitedInput(path+".pub", nil, maxIdentityFileBytes)
		if err != nil {
			return nil
		}
		return data
	}
}

// passphraseFor asks for the passphrase of an SSH private key, which matches the secret already. It never waits
// for input that does not come from a terminal.
func (a *App) passphraseFor(name string) recipient.AskPassphrase {
	return func(check func([]byte) error) ([]byte, error) {
		f, ok := a.stdin().(*os.File)
		if !ok || !ttyinput.IsTerminal(f) {
			return nil, &Error{Code: ExitUsage, Message: name + " opens this secret, but it has a passphrase, which cannot be asked for because stdin is not a terminal" + notOpened}
		}
		for left := keyTries - 1; ; left-- {
			passphrase, err := ttyinput.ReadHidden(f, a.stderr(), "Passphrase for "+name+" (input is hidden): ")
			if err != nil {
				return nil, hiddenInputError(err,
					"cannot hide typed input in this terminal, so the passphrase for "+name+" cannot be asked for"+notOpened,
					"the secret was not opened",
					"failed to read the passphrase"+notOpened)
			}
			if passphrase == nil {
				return nil, &Error{Code: ExitUsage, Message: "input ended" + notOpened}
			}
			// A Windows console ends a line with CRLF, of which only the LF is removed.
			if n := len(passphrase); n > 0 && passphrase[n-1] == '\r' {
				passphrase = passphrase[:n-1]
			}
			err = check(passphrase)
			if err == nil {
				return passphrase, nil
			}
			crypto.Wipe(passphrase)
			if left == 0 {
				return nil, &Error{Code: ExitCrypto, Message: "the passphrase for " + name + " is wrong" + notOpened, Err: err}
			}
			fmt.Fprintln(a.stderr(), "The passphrase is wrong. Try again, or press Ctrl+C to stop.")
		}
	}
}

// triedKey is a default private key file, and why it did not help.
type triedKey struct {
	path   string
	reason string
}

// defaultIdentities reads the private keys that exist in the default places. tried lists all places. The reason
// is empty for a key that was read.
func (a *App) defaultIdentities() (keys []*recipient.PrivateKeys, tried []triedKey) {
	var paths []string
	if path, err := defaultIdentityPath(); err == nil {
		paths = append(paths, path)
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		paths = append(paths, filepath.Join(home, ".ssh", "id_ed25519"), filepath.Join(home, ".ssh", "id_rsa"))
	}
	for _, path := range paths {
		key, reason := a.defaultIdentity(path)
		if key != nil {
			keys = append(keys, key)
		}
		tried = append(tried, triedKey{path: path, reason: reason})
	}
	return keys, tried
}

func (a *App) defaultIdentity(path string) (*recipient.PrivateKeys, string) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, "not found"
	case err != nil:
		return nil, "cannot be read"
	case !info.Mode().IsRegular():
		return nil, "not a file"
	}
	data, err := filesafe.ReadLimitedInput(path, nil, maxIdentityFileBytes)
	switch {
	case errors.Is(err, filesafe.ErrInputTooLarge):
		return nil, "too large for a private key"
	case err != nil:
		return nil, "cannot be read"
	}
	defer crypto.Wipe(data)
	keys, err := recipient.ParsePrivateKeys(data, sshPublicKeyOf(path), a.passphraseFor(path))
	if err != nil {
		return nil, err.Error()
	}
	return keys, ""
}

// openWithIdentity finds out whether a private key opens the secret, and sets the master secret in input if so.
// It leaves input as it is if the secret needs a password. Nothing here opens the secret on the server, so after
// any error it is still unread. envelope comes from a session file, or is nil to ask the server.
func (a *App) openWithIdentity(ctx context.Context, input *client.ReceiveInput, envelope []byte, source identitySource, chosen *recipient.PrivateKeys) error {
	// With a session, the secret was claimed before, and the server will delete it.
	unclaimed := envelope == nil && input.Session == ""
	failed := func(message string, code int, err error) error {
		if unclaimed {
			message += ". " + ciphertextNotDeleted
		}
		return &Error{Code: code, Message: message, Err: err}
	}
	if envelope == nil {
		var err error
		envelope, err = a.client().Unlock(ctx, input.Origin, input.ID)
		if err != nil {
			return &Error{Code: ClassifyError(err), Message: "could not check how to open the secret: " + err.Error() + notOpened, Err: err}
		}
		if envelope == nil {
			if chosen == nil {
				return nil
			}
			return &Error{
				Code: ExitServer,
				Message: source.name() + " cannot be used, because there is no unread secret for a public key with this ID; it may need a password instead, " +
					"was opened or cancelled, or has expired, or the server does not support public keys",
				Skew: client.ServerOutdated,
			}
		}
	}

	keys := []*recipient.PrivateKeys{chosen}
	var tried []triedKey
	if chosen == nil {
		keys, tried = a.defaultIdentities()
		defer func() {
			for _, key := range keys {
				key.Wipe()
			}
		}()
	}
	master, err := recipient.OpenEnvelope(envelope, keys)
	var cliErr *Error
	switch {
	case err == nil:
		input.Master, input.RecipientEnvelope = master, envelope
		return nil
	case errors.As(err, &cliErr):
		return failed(cliErr.Message, cliErr.Code, err)
	case !errors.Is(err, recipient.ErrNoMatch):
		return failed(err.Error()+notOpened, ExitCrypto, err)
	case chosen != nil:
		return failed(source.name()+" does not match any public key that this secret was sent to"+notOpened, ExitCrypto, err)
	}
	fmt.Fprintln(a.stderr(), "This secret was sent to a public key. Private keys in the default places:")
	for _, key := range tried {
		reason := key.reason
		if reason == "" {
			reason = "does not match this secret"
		}
		fmt.Fprintf(a.stderr(), "  %s: %s\n", key.path, reason)
	}
	return failed("no private key for this secret was found"+notOpened+"; use "+identityFlag+" <path> or "+identityEnv+" for a key in another place",
		ExitCrypto, err)
}
