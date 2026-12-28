package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const (
	toKeyFlag    = "--to-key"
	toGitHubFlag = "--to-github"

	maxPublicKeyFileBytes int64 = 256 * 1024
)

// recipientKeys holds the values of --to-key and --to-github.
type recipientKeys struct {
	keys   []string
	github []string
}

func (r recipientKeys) given() bool {
	return len(r.keys) > 0 || len(r.github) > 0
}

// check finds values that cannot be used and combinations with a password or preset key.
func (r recipientKeys) check(keys keySource, passwordOut bool) error {
	usage := func(message string) error {
		return &Error{Code: ExitUsage, Message: message + nothingCreated}
	}
	other := ""
	switch {
	case !r.given():
		return nil
	case keys.fileGiven:
		other = keyFlag
	case keys.env.set:
		other = "the environment variable " + keyEnv
	case passwordOut:
		other = "--password-out"
	}
	if other != "" {
		return usage(toKeyFlag + " and " + toGitHubFlag + " encrypt for public keys, without a password or preset key, and cannot be used together with " + other)
	}
	for _, value := range r.keys {
		switch {
		case value == "":
			return usage(toKeyFlag + " requires a public key or the path of a file with public keys")
		case value == "-":
			return usage(toKeyFlag + " does not read stdin; give a public key or the path of a file")
		}
	}
	for _, name := range r.github {
		if !transport.IsValidGitHubUsername(name) {
			return usage(toGitHubFlag + " requires a GitHub user name: at most 39 letters, digits, hyphens, and underscores, without a hyphen at the start")
		}
	}
	return nil
}

// readLocal reads the keys given with --to-key. No error repeats a value, which may be a private key given by
// mistake.
func (r recipientKeys) readLocal(a *App) (*recipient.PublicKeys, error) {
	set := &recipient.PublicKeys{}
	for _, value := range r.keys {
		text := []byte(value)
		if recipient.ContainsPrivateKey(text) {
			return nil, publicKeyError(toKeyFlag, recipient.ErrPrivateKey)
		}
		source := toKeyFlag
		if !recipient.LooksLikeKey(value) {
			source = "the file given with " + toKeyFlag
			var err error
			text, err = filesafe.ReadLimitedInput(value, nil, maxPublicKeyFileBytes)
			if errors.Is(err, filesafe.ErrInputTooLarge) {
				return nil, &Error{Code: ExitUsage, Message: source + " is too large" + nothingCreated, Err: err}
			}
			if err != nil {
				return nil, &Error{
					Code: ExitFile,
					Message: "the value of " + toKeyFlag + " is not a supported public key (age1pq1..., age1..., ssh-ed25519 ..., ssh-rsa ...), and no file with this name can be read" +
						nothingCreated,
				}
			}
		}
		added, skipped, err := set.AddLines(text)
		clear(text)
		if err != nil {
			return nil, publicKeyError(source, err)
		}
		if added == 0 {
			return nil, publicKeyError(source, recipient.ErrNoKeys)
		}
		a.noteSkippedKeys(source, skipped)
	}
	if set.PostQuantum() && len(r.github) > 0 {
		// GitHub has only SSH keys, so there is no need to ask it.
		return nil, publicKeyError(toGitHubFlag, recipient.ErrMixed)
	}
	return set, nil
}

// addGitHub gets the keys of every user given with --to-github.
func (r recipientKeys) addGitHub(ctx context.Context, a *App, set *recipient.PublicKeys) error {
	for _, name := range r.github {
		text, err := a.client().GitHubKeys(ctx, name)
		if err != nil {
			return &Error{Code: ClassifyError(err), Message: fmt.Sprintf("could not get the public keys of the GitHub user %s: %v%s", name, err, nothingCreated), Err: err}
		}
		source := "the GitHub user " + name
		added, skipped, err := set.AddGitHub(text)
		if err != nil {
			return publicKeyError(source, err)
		}
		if added == 0 {
			return &Error{Code: ExitUsage, Message: source + " has no supported public key (ssh-ed25519 or ssh-rsa)" + nothingCreated}
		}
		a.noteSkippedKeys(source, skipped)
	}
	return nil
}

func (a *App) noteSkippedKeys(source string, skipped int) {
	if skipped > 0 {
		fmt.Fprintf(a.stderr(), "Note: public keys from %s that are not supported and not used: %d\n", source, skipped)
	}
}

func publicKeyError(source string, err error) error {
	return &Error{Code: ExitUsage, Message: source + ": " + err.Error() + nothingCreated, Err: err}
}

// explainRefusedRecipients adds what the sender can do if the server refused a secret for public keys.
func explainRefusedRecipients(err error, attachment bool) error {
	var serverErr *client.ServerError
	if !errors.As(err, &serverErr) || serverErr.StatusCode != 400 {
		if attachment {
			return explainRefusedAttachment(err)
		}
		return err
	}
	return &Error{
		Code: ExitServer,
		Message: err.Error() + " This server may be an older version that does not support " + toKeyFlag + " and " + toGitHubFlag +
			". If so, it must be updated first. No secret was created.",
		Err:  err,
		Skew: client.ServerOutdated,
	}
}
