package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/releaseverify"
)

const (
	publicKeyFlag = "--public-key"
	// An ML-DSA-65 public key in PEM form has less than 3 KiB.
	maxReleaseKeyFileBytes = 16 * 1024
	releaseNotVerified     = "the release was not verified: "
)

// runVerifyRelease checks files on this computer. It uses no network.
func (a *App) runVerifyRelease(args []string) error {
	fs := flag.NewFlagSet("verify-release", flag.ContinueOnError)
	tag := fs.String("tag", "", "")
	var keyFiles stringListFlag
	fs.Var(&keyFiles, "public-key", "")
	flagArgs, positional := splitPositional(fs, args)
	if err := parseFlags(fs, flagArgs, "verify-release"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printVerifyReleaseHelp(a.stdout())
			return nil
		}
		return err
	}
	if *tag == "" || len(positional) != 1 || positional[0] == "" {
		return &Error{Code: ExitUsage, Message: "verify-release requires --tag <tag> and one folder (run 'secrex verify-release --help' for usage)"}
	}
	publicKey := releaseverify.PublicKeyPEM()
	if len(keyFiles) > 0 {
		var err error
		if publicKey, err = readReleaseKey(keyFiles); err != nil {
			return err
		}
	}
	names, err := releaseverify.Verify(publicKey, positional[0], *tag)
	switch {
	case errors.Is(err, releaseverify.ErrTag):
		return &Error{Code: ExitUsage, Message: "--tag: " + err.Error(), Err: err}
	case errors.Is(err, releaseverify.ErrPublicKey) && len(keyFiles) > 0:
		return &Error{Code: ExitCrypto, Message: releaseNotVerified + publicKeyFlag + ": " + err.Error() + "; the file must have exactly one PEM block (BEGIN PUBLIC KEY)", Err: err}
	case errors.Is(err, releaseverify.ErrUnreadable):
		return &Error{Code: ExitFile, Message: releaseNotVerified + err.Error(), Err: err}
	case err != nil:
		return &Error{Code: ExitCrypto, Message: err.Error(), Err: err}
	}
	w := a.stdout()
	fmt.Fprintf(w, "Signature: valid (ML-DSA-65)\nTag:       %s\n", *tag)
	for _, name := range names {
		fmt.Fprintf(w, "SHA-256:   matches %s\n", name)
	}
	return nil
}

// readReleaseKey returns the content of the file given with --public-key.
func readReleaseKey(files []string) ([]byte, error) {
	switch {
	case len(files) > 1:
		return nil, &Error{Code: ExitUsage, Message: publicKeyFlag + " can be given only once"}
	case strings.TrimSpace(files[0]) == "":
		return nil, &Error{Code: ExitUsage, Message: publicKeyFlag + " requires the path of a file"}
	case files[0] == "-":
		return nil, &Error{Code: ExitUsage, Message: publicKeyFlag + " does not read stdin; give the path of a file"}
	}
	data, err := filesafe.ReadLimitedInput(files[0], nil, maxReleaseKeyFileBytes)
	if errors.Is(err, filesafe.ErrInputTooLarge) {
		return nil, &Error{Code: ExitFile, Message: fmt.Sprintf("%sthe file given with %s is larger than %d bytes", releaseNotVerified, publicKeyFlag, maxReleaseKeyFileBytes), Err: err}
	}
	if err != nil {
		return nil, &Error{Code: ExitFile, Message: fmt.Sprintf("%scannot read the file given with %s: %v", releaseNotVerified, publicKeyFlag, err), Err: err}
	}
	return data, nil
}

func (a *App) printVerifyReleaseHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex verify-release --tag <tag> [--public-key <file>] <folder>

Checks the downloaded files of a release of this CLI. The public key
(ML-DSA-65) is part of this program, or comes from --public-key. Does not use
the network.

Example (replace TAG and FOLDER):
  secrex verify-release --tag TAG FOLDER

The folder needs SHA256SUMS.txt, SHA256SUMS.txt.mldsa65.sig, and every archive
that SHA256SUMS.txt lists. In this order:
  1  The signature of SHA256SUMS.txt must be valid
  2  Every archive must have the SHA-256 in the list
  3  The name of every archive must start with secrex_<tag>_
The first problem ends the command.

Flags:
  --tag <tag>          Tag of the release, such as secrex-0123456789ab
                       (required)
  --public-key <file>  Use the ML-DSA-65 public key in this PEM file instead of
                       the one in this program (at most 16,384 bytes)
  -h, --help           Show this help

Exit codes:
  0  Everything matches
  2  Wrong flags or input
  5  The signature, a SHA-256, or the tag does not match, or the file of
     --public-key has no valid ML-DSA-65 public key
  6  A file is missing or cannot be read
`)
}
