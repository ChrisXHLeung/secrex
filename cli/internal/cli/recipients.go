package cli

import (
	"errors"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
)

const (
	toKeyFlag = "--to-key"

	removedToGitHub = "--to-github was removed, because the public keys on GitHub are SSH keys, which are not post-quantum; use " +
		toKeyFlag + " with a public key that starts with age1pq1" + nothingCreated

	maxPublicKeyFileBytes int64 = 256 * 1024
)

// recipientKeys holds the values of --to-key.
type recipientKeys []string

func (r recipientKeys) given() bool { return len(r) > 0 }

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
		return usage(toKeyFlag + " encrypts for public keys, without a password or preset key, and cannot be used together with " + other)
	}
	for _, value := range r {
		switch value {
		case "":
			return usage(toKeyFlag + " requires a public key or the path of a file with public keys")
		case "-":
			return usage(toKeyFlag + " does not read stdin; give a public key or the path of a file")
		}
	}
	return nil
}

// read returns the keys given with --to-key. No error repeats a value, which may be a private key given by mistake.
func (r recipientKeys) read() (*recipient.PublicKeys, error) {
	set := &recipient.PublicKeys{}
	for _, value := range r {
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
					Code:    ExitFile,
					Message: "the value of " + toKeyFlag + " is not a post-quantum public key (age1pq1...), and no file with this name can be read" + nothingCreated,
				}
			}
		}
		added, err := set.AddLines(text)
		clear(text)
		if err != nil {
			return nil, publicKeyError(source, err)
		}
		if added == 0 {
			return nil, publicKeyError(source, recipient.ErrNoKeys)
		}
	}
	return set, nil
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
		Message: err.Error() + " This server may be an older version that does not support " + toKeyFlag +
			". If so, it must be updated first. No secret was created.",
		Err:  err,
		Skew: client.ServerOutdated,
	}
}
