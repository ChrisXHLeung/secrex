package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/tokenstore"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

func hostOf(origin string) string {
	return strings.TrimPrefix(origin, "https://")
}

// hostArg returns the --host argument needed to target origin in a suggested command.
func hostArg(origin string) string {
	if origin == protocol.DefaultOrigin {
		return ""
	}
	return " --host " + hostOf(origin)
}

// tokenFileError describes a token storage failure without revealing file contents.
func tokenFileError(origin, action string, err error) error {
	msg := fmt.Sprintf("failed to %s the API token for %s: ", action, hostOf(origin))
	if errors.Is(err, tokenstore.ErrCorrupt) || errors.Is(err, filesafe.ErrInputTooLarge) {
		msg += fmt.Sprintf("the token file is corrupted; run 'secrex token set%s' or 'secrex token delete%s'", hostArg(origin), hostArg(origin))
	} else {
		msg += err.Error()
	}
	return &Error{Code: ExitFile, Message: msg, Err: err}
}

func (a *App) runToken(args []string) error {
	if len(args) == 0 {
		return &Error{Code: ExitUsage, Message: "token requires a subcommand: set, status, or delete (run 'secrex token --help' for usage)"}
	}
	action := args[0]
	switch action {
	case "-h", "--help":
		a.printTokenHelp(a.stdout())
		return nil
	case "set", "status", "delete":
	default:
		// Never echo the argument: it may be a token typed by mistake.
		return &Error{Code: ExitUsage, Message: "unknown token subcommand (use set, status, or delete); tokens are never accepted as arguments"}
	}

	fs := flag.NewFlagSet("token "+action, flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	if err := parseFlags(fs, args[1:], "token "+action); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printTokenHelp(a.stdout())
			return nil
		}
		return err
	}
	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}

	switch action {
	case "set":
		return a.tokenSet(origin)
	case "status":
		return a.tokenStatus(origin)
	default:
		return a.tokenDelete(origin)
	}
}

func (a *App) readToken(origin string) ([]byte, error) {
	if f, ok := a.stdin().(*os.File); ok && ttyinput.IsTerminal(f) {
		raw, err := ttyinput.ReadHidden(f, a.stderr(), fmt.Sprintf("API token for %s (input is hidden): ", hostOf(origin)))
		switch {
		case err == nil:
			return raw, nil
		case errors.Is(err, ttyinput.ErrNoHiddenInput):
			return nil, &Error{
				Code:    ExitUsage,
				Message: fmt.Sprintf("cannot hide typed input in this terminal; pass the token through stdin instead, for example: secrex token set%s < token.txt", hostArg(origin)),
				Err:     err,
			}
		case errors.Is(err, ttyinput.ErrCanceled), errors.Is(err, ttyinput.ErrLineTooLong):
			return nil, &Error{Code: ExitUsage, Message: err.Error() + "; no token was saved", Err: err}
		default:
			return nil, &Error{Code: ExitFile, Message: "failed to read the API token", Err: err}
		}
	}

	raw, err := filesafe.ReadLimitedInput("-", a.stdin(), maxControlFileBytes)
	if err != nil {
		if errors.Is(err, filesafe.ErrInputTooLarge) {
			return nil, &Error{Code: ExitUsage, Message: "API token input is too long; no token was saved", Err: err}
		}
		return nil, &Error{Code: ExitFile, Message: "failed to read the API token from stdin", Err: err}
	}
	return raw, nil
}

func (a *App) tokenSet(origin string) error {
	raw, err := a.readToken(origin)
	if err != nil {
		return err
	}
	token := string(bytes.TrimSpace(raw))
	crypto.Wipe(raw)
	if !protocol.IsValidAPIToken(token) {
		return &Error{Code: ExitUsage, Message: "invalid API token format (expected sxt_ followed by 43 characters); no token was saved"}
	}
	if err := tokenstore.Save(origin, token); err != nil {
		return tokenFileError(origin, "save", err)
	}
	fmt.Fprintf(a.stdout(), "API token saved for %s (%s).\n", hostOf(origin), protocol.MaskAPIToken(token))
	return nil
}

func (a *App) tokenStatus(origin string) error {
	token, err := tokenstore.Load(origin)
	if err != nil {
		return tokenFileError(origin, "read", err)
	}
	fmt.Fprintf(a.stdout(), "Host:      %s\n", hostOf(origin))
	if token == "" {
		fmt.Fprintf(a.stdout(), "API token: not saved (secrets are sent as a guest)\n")
		return nil
	}
	fmt.Fprintf(a.stdout(), "API token: saved (%s)\n", protocol.MaskAPIToken(token))
	return nil
}

func (a *App) tokenDelete(origin string) error {
	existed, err := tokenstore.Delete(origin)
	if err != nil {
		return tokenFileError(origin, "delete", err)
	}
	if !existed {
		fmt.Fprintf(a.stdout(), "No API token is saved for %s.\n", hostOf(origin))
		return nil
	}
	fmt.Fprintf(a.stdout(), "API token deleted for %s.\n", hostOf(origin))
	return nil
}

func (a *App) printTokenHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  secrex token set [--host <host>]
  secrex token status [--host <host>]
  secrex token delete [--host <host>]

Manages the optional API token that 'secrex send' uses to identify you. One token can be
saved per host, and it is sent only to that host. Without a token, secrets are sent as a
guest. receive, end, and revoke never use a token.

Commands:
  set     Save a token, replacing any previous one. Type it at the hidden prompt or pass it
          through stdin. It is never accepted as an argument or environment variable.
  status  Show whether a token is saved on this computer. Does not contact the server.
  delete  Delete the token from this computer. This does not revoke it on the server.

Flags:
  --host <host>  Secrex HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help
`)
}
