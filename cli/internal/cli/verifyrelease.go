package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/ChrisXHLeung/secrex/cli/internal/releaseverify"
)

// runVerifyRelease checks files on this computer. It uses no network.
func (a *App) runVerifyRelease(args []string) error {
	fs := flag.NewFlagSet("verify-release", flag.ContinueOnError)
	tag := fs.String("tag", "", "")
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
	names, err := releaseverify.Verify(releaseverify.PublicKeyPEM(), positional[0], *tag)
	switch {
	case errors.Is(err, releaseverify.ErrTag):
		return &Error{Code: ExitUsage, Message: "--tag: " + err.Error(), Err: err}
	case errors.Is(err, releaseverify.ErrUnreadable):
		return &Error{Code: ExitFile, Message: "the release was not verified: " + err.Error(), Err: err}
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

func (a *App) printVerifyReleaseHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex verify-release --tag <tag> <folder>

Checks the downloaded files of a release of this CLI. The public key
(ML-DSA-65) is part of this program. Does not use the network.

Example (replace TAG and FOLDER):
  secrex verify-release --tag TAG FOLDER

The folder needs SHA256SUMS.txt, SHA256SUMS.txt.mldsa65.sig, and every archive
that SHA256SUMS.txt lists. In this order:
  1  The signature of SHA256SUMS.txt must be valid
  2  Every archive must have the SHA-256 in the list
  3  The name of every archive must start with secrex_<tag>_
The first problem ends the command.

Flags:
  --tag <tag>  Tag of the release, such as secrex-0123456789ab (required)
  -h, --help   Show this help

Exit codes:
  0  Everything matches
  2  Wrong flags or input
  5  The signature, a SHA-256, or the tag does not match
  6  A file is missing or cannot be read
`)
}
