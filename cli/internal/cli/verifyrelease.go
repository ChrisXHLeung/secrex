package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/ChrisXHLeung/secrex/cli/internal/releaseverify"
)

// runVerifyRelease checks files on this computer, like the program secrex-verify. It uses no network.
func (a *App) runVerifyRelease(args []string) error {
	fs := flag.NewFlagSet("verify-release", flag.ContinueOnError)
	tag := fs.String("tag", "", "")
	var keyFiles, files stringListFlag
	fs.Var(&keyFiles, "public-key", "")
	fs.Var(&files, "file", "")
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
	err := releaseverify.Command{Tag: *tag, Folder: positional[0], PublicKeys: keyFiles, Files: files}.Run(a.stdout())
	var failed *releaseverify.CommandError
	if errors.As(err, &failed) {
		return &Error{Code: failed.Code, Message: failed.Message, Err: failed.Err}
	}
	return err
}

func (a *App) printVerifyReleaseHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex verify-release --tag <tag> [--public-key <file>] [--file <name>]...
                        <folder>

Checks the downloaded files of a release of this CLI. The public key
(ML-DSA-65) is part of this program, or comes from --public-key. Does not use
the network. The program secrex-verify does the same without the rest of the
CLI.

Examples (replace TAG, FOLDER, and NAME):
  secrex verify-release --tag TAG FOLDER
  secrex verify-release --tag TAG --file NAME FOLDER

The folder needs SHA256SUMS.txt, SHA256SUMS.txt.mldsa65.sig, release.txt, and
every file that SHA256SUMS.txt lists, or only those given with --file. In this
order:
  1  The signature of SHA256SUMS.txt must be valid
  2  SHA256SUMS.txt must list only files of a release, and release.txt with its
     SHA-256. The commit in release.txt must start with the digits of the tag
  3  Every file, or every one given with --file, must have the SHA-256 in the
     list
The first problem ends the command.

Flags:
  --tag <tag>          Tag of the release, such as secrex-0123456789ab
                       (required)
  --file <name>        Check only this file, by its name in SHA256SUMS.txt. Can
                       be used more than once
  --public-key <file>  Use the ML-DSA-65 public key in this PEM file instead of
                       the one in this program (at most 16,384 bytes)
  -h, --help           Show this help

Exit codes:
  0  Everything matches
  2  Wrong flags or input
  5  The signature, a SHA-256, or the tag does not match, a file of --file is
     not in SHA256SUMS.txt, or the file of --public-key has no valid
     ML-DSA-65 public key
  6  A file is missing or cannot be read
`)
}
