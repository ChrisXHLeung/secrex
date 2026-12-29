package releaseverify

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
)

// Exit codes of a CommandError. They are the same as in package cli.
const (
	ExitUsage   = 2
	ExitInvalid = 5
	ExitFile    = 6
)

const (
	publicKeyFlag = "--public-key"
	fileFlag      = "--file"
	// An ML-DSA-65 public key in PEM form has less than 3 KiB.
	maxPublicKeyFileBytes = 16 * 1024
	notVerified           = "the release was not verified: "
)

// CommandError is an error for the user with the exit code that belongs to it.
type CommandError struct {
	Code    int
	Message string
	Err     error
}

func (e *CommandError) Error() string { return e.Message }
func (e *CommandError) Unwrap() error { return e.Err }

// Command is what 'secrex verify-release' and 'secrex-verify' have in common. The slices have the values of flags that were
// given, so that an empty value or a second one can be refused.
type Command struct {
	Tag        string
	Folder     string
	PublicKeys []string // --public-key
	Files      []string // --file
}

// Run checks the release and writes the result to stdout. It uses no network. Every error is a *CommandError.
func (c Command) Run(stdout io.Writer) error {
	for _, file := range c.Files {
		if strings.TrimSpace(file) == "" {
			return &CommandError{Code: ExitUsage, Message: fileFlag + " requires the name of a file in SHA256SUMS.txt"}
		}
	}
	publicKey := PublicKeyPEM()
	if len(c.PublicKeys) > 0 {
		var err error
		if publicKey, err = readPublicKey(c.PublicKeys); err != nil {
			return err
		}
	}
	names, err := VerifyFiles(publicKey, c.Folder, c.Tag, c.Files)
	switch {
	case errors.Is(err, ErrTag):
		return &CommandError{Code: ExitUsage, Message: "--tag: " + err.Error(), Err: err}
	case errors.Is(err, ErrPublicKey) && len(c.PublicKeys) > 0:
		return &CommandError{Code: ExitInvalid, Message: notVerified + publicKeyFlag + ": " + err.Error() + "; the file must have exactly one PEM block (BEGIN PUBLIC KEY)", Err: err}
	case errors.Is(err, ErrUnreadable):
		return &CommandError{Code: ExitFile, Message: notVerified + err.Error(), Err: err}
	case err != nil:
		return &CommandError{Code: ExitInvalid, Message: err.Error(), Err: err}
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Signature: valid (ML-DSA-65)\nTag:       %s\n", c.Tag)
	for _, name := range names {
		fmt.Fprintf(&text, "SHA-256:   matches %s\n", name)
	}
	if _, err := io.WriteString(stdout, text.String()); err != nil {
		return &CommandError{Code: ExitFile, Message: "everything matches, but the result could not be written", Err: err}
	}
	return nil
}

// readPublicKey returns the content of the file given with --public-key.
func readPublicKey(files []string) ([]byte, error) {
	switch {
	case len(files) > 1:
		return nil, &CommandError{Code: ExitUsage, Message: publicKeyFlag + " can be given only once"}
	case strings.TrimSpace(files[0]) == "":
		return nil, &CommandError{Code: ExitUsage, Message: publicKeyFlag + " requires the path of a file"}
	case files[0] == "-":
		return nil, &CommandError{Code: ExitUsage, Message: publicKeyFlag + " does not read stdin; give the path of a file"}
	}
	data, err := filesafe.ReadLimitedInput(files[0], nil, maxPublicKeyFileBytes)
	if errors.Is(err, filesafe.ErrInputTooLarge) {
		return nil, &CommandError{Code: ExitFile, Message: fmt.Sprintf("%sthe file given with %s is larger than %d bytes", notVerified, publicKeyFlag, maxPublicKeyFileBytes), Err: err}
	}
	if err != nil {
		return nil, &CommandError{Code: ExitFile, Message: fmt.Sprintf("%scannot read the file given with %s: %v", notVerified, publicKeyFlag, err), Err: err}
	}
	return data, nil
}
