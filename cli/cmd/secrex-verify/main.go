// Command secrex-verify checks the downloaded files of a release of the Secrex CLI. It has only the Go standard library and
// the packages releaseverify and filesafe of this repository, and it uses no network.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/releaseverify"
)

// version names the release. A release sets it with -ldflags "-X main.version=<tag>".
var version = "dev"

const usage = `Usage:
  secrex-verify --tag <tag> [--public-key <file>] [--file <name>]... <folder>
  secrex-verify --version

Checks the downloaded files of a release of the Secrex CLI. The public key
(ML-DSA-65) is part of this program, or comes from --public-key. Does not use
the network.

Examples (replace TAG, FOLDER, and NAME):
  secrex-verify --tag TAG FOLDER
  secrex-verify --tag TAG --file NAME FOLDER

The folder needs SHA256SUMS.txt, SHA256SUMS.txt.mldsa65.sig, release.txt, and
every file that SHA256SUMS.txt lists, or only those given with --file. In this
order:
  1  The signature of SHA256SUMS.txt must be valid
  2  SHA256SUMS.txt must list only files of a release, and release.txt with its
     SHA-256. The commit in release.txt must start with the digits of the tag
  3  Every file, or every one given with --file, must have the SHA-256 in the
     list
The first problem ends the program.

Flags:
  --tag <tag>          Tag of the release, such as secrex-0123456789ab
                       (required)
  --file <name>        Check only this file, by its name in SHA256SUMS.txt. Can
                       be used more than once
  --public-key <file>  Use the ML-DSA-65 public key in this PEM file instead of
                       the one in this program (at most 16,384 bytes)
  -v, --version        Show the version of this program
  -h, --help           Show this help

Exit codes:
  0  Everything matches
  2  Wrong flags or input
  5  The signature, a SHA-256, or the tag does not match, a file of --file is
     not in SHA256SUMS.txt, or the file of --public-key has no valid
     ML-DSA-65 public key
  6  A file is missing or cannot be read, or the output cannot be written
`

// list has all values of a flag that can be given more than once.
type list []string

func (l *list) String() string { return "" }
func (l *list) Set(value string) error {
	*l = append(*l, value)
	return nil
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fail := func(code int, message string) int {
		fmt.Fprintf(stderr, "error: %s\n", message)
		return code
	}
	show := func(text string) int {
		if _, err := io.WriteString(stdout, text); err != nil {
			return fail(releaseverify.ExitFile, "failed to write the output")
		}
		return 0
	}
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return releaseverify.ExitUsage
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		return show("secrex-verify " + version + "\n")
	}

	var command releaseverify.Command
	var folders, tags []string
	flags := flag.NewFlagSet("secrex-verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Var((*list)(&tags), "tag", "")
	flags.Var((*list)(&command.PublicKeys), "public-key", "")
	flags.Var((*list)(&command.Files), "file", "")
	// The folder can also come before a flag.
	for rest := args; len(rest) > 0; rest = flags.Args()[1:] {
		if err := flags.Parse(rest); errors.Is(err, flag.ErrHelp) {
			return show(usage)
		} else if err != nil {
			return fail(releaseverify.ExitUsage, "invalid flags (run 'secrex-verify --help' for usage)")
		}
		if flags.NArg() == 0 {
			break
		}
		folders = append(folders, flags.Arg(0))
	}
	if len(tags) != 1 || tags[0] == "" || len(folders) != 1 || folders[0] == "" {
		return fail(releaseverify.ExitUsage, "secrex-verify requires --tag <tag> and one folder (run 'secrex-verify --help' for usage)")
	}
	command.Tag, command.Folder = tags[0], folders[0]

	err := command.Run(stdout)
	var failed *releaseverify.CommandError
	switch {
	case errors.As(err, &failed):
		return fail(failed.Code, failed.Message)
	case err != nil:
		return fail(releaseverify.ExitInvalid, err.Error())
	}
	return 0
}
