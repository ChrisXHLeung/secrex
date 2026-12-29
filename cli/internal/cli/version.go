package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
)

// version names the release. Nothing outside this package can change it at run time. A release sets it with
// -ldflags "-X github.com/ChrisXHLeung/secrex/cli/internal/cli.version=<tag>".
var version = "dev"

// releaseSeq is the sequence number of the release, which grows with every release. 'secrex --update' never installs a
// release with a lower one. A release sets it with
// -ldflags "-X github.com/ChrisXHLeung/secrex/cli/internal/cli.releaseSeq=<number>".
var releaseSeq = "0"

const updateCommand = "curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash"

// skewHint says which side needs an update after an error that a version difference may have caused, or "" for any other
// error. It ends with the command that updates the CLI.
func skewHint(err error) string {
	hint := ""
	switch client.SkewOf(err) {
	case client.CLIOutdated:
		hint = "This CLI (version %s) needs an update. The server does not."
	case client.ServerOutdated:
		hint = "If the server is an older version, the server needs an update, not this CLI (version %s)."
	case client.ServerWithoutAccounts:
		hint = "Only the closed-source server has this feature. If the server is an older version of it, the server needs an update, not this CLI (version %s)."
	default:
		return ""
	}
	return fmt.Sprintf(hint, version) + "\nCommand that updates the CLI: " + updateCommand + "\n"
}

func (a *App) runVersion(args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	if err := parseFlags(fs, args, "version"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printVersionHelp(a.stdout())
			return nil
		}
		return err
	}
	if _, err := fmt.Fprintf(a.stdout(), "secrex %s\n", version); err != nil {
		return &Error{Code: ExitFile, Message: "failed to write the version", Err: err}
	}
	return nil
}

func (a *App) printVersionHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex version
  secrex --version

Shows the version of this CLI ("dev" for a build that is not a release).
Does not contact the server.

'secrex --update' installs the latest release. This command does it without
an installed version:
  `+updateCommand+`

Flags:
  -h, --help  Show this help

Exit codes:
  0  Shown
  2  Wrong arguments
  6  The output cannot be written
`)
}
