package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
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
	}
	defer crypto.Wipe(data)
	keys, err := recipient.ParsePrivateKeys(data)
	if err != nil {
		return nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("%s cannot be used: %v%s", s.name(), err, notOpened), Err: err}
	}
	return keys, nil
}

// triedKey is a default private key file, and why it did not help.
type triedKey struct {
	path   string
	reason string
}

// defaultIdentities reads the private key in the default place. tried says where that is. The reason is empty for a key that
// was read.
func defaultIdentities() (keys []*recipient.PrivateKeys, tried []triedKey) {
	path, err := defaultIdentityPath()
	if err != nil {
		return nil, nil
	}
	key, reason := defaultIdentity(path)
	if key != nil {
		keys = append(keys, key)
	}
	return keys, []triedKey{{path: path, reason: reason}}
}

func defaultIdentity(path string) (*recipient.PrivateKeys, string) {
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
	keys, err := recipient.ParsePrivateKeys(data)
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
		keys, tried = defaultIdentities()
		defer func() {
			for _, key := range keys {
				key.Wipe()
			}
		}()
	}
	master, err := recipient.OpenEnvelope(envelope, keys)
	switch {
	case err == nil:
		input.Master, input.RecipientEnvelope = master, envelope
		return nil
	case !errors.Is(err, recipient.ErrNoMatch):
		return failed(err.Error()+notOpened, ExitCrypto, err)
	case chosen != nil:
		return failed(source.name()+" does not match any public key that this secret was sent to"+notOpened, ExitCrypto, err)
	}
	fmt.Fprintln(a.stderr(), "This secret was sent to a public key. Private key in the default place:")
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
