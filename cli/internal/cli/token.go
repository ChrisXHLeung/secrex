package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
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

const (
	tokenEnv     = "SECREX_TOKEN"
	tokenHostEnv = "SECREX_TOKEN_HOST"
)

// sendToken is the API token or short-lived token that a send command uses. value is empty for a guest.
type sendToken struct {
	value string
	name  string // what messages call the token
	fix   string // what to do if the server rejects it
	// fromEnv tells the token in SECREX_TOKEN from the saved one.
	fromEnv bool
}

// resolveToken returns the token for origin: the one in SECREX_TOKEN if it belongs to that host, and the
// saved one otherwise. SECREX_TOKEN belongs to the default host unless SECREX_TOKEN_HOST names another one.
// A token that is set but unusable is an error and never falls back to another one or to guest. consequence ends the
// message about such a token.
func (a *App) resolveToken(origin, envToken, consequence string) (sendToken, error) {
	if envToken != "" {
		owner := protocol.DefaultOrigin
		if host := os.Getenv(tokenHostEnv); host != "" {
			var err error
			if owner, err = protocol.ValidateHost(host); err != nil {
				return sendToken{}, &Error{Code: ExitUsage, Message: tokenHostEnv + " is not valid: " + err.Error(), Err: err}
			}
		}
		if owner == origin {
			value := strings.TrimSpace(envToken)
			if !protocol.IsValidAPIToken(value) {
				return sendToken{}, &Error{Code: ExitUsage, Message: "invalid API token format in " + tokenEnv + " (expected sxt_ followed by 43 characters)" + consequence}
			}
			return sendToken{
				value:   value,
				name:    "the API token in " + tokenEnv,
				fix:     fmt.Sprintf("set %s to a valid token, or unset it to use the saved token or, without one, to send as a guest", tokenEnv),
				fromEnv: true,
			}, nil
		}
		fmt.Fprintf(a.stderr(), "note: %s was not used, because it belongs to %s and not to %s. If it is a token for %s, set %s to that host.\n",
			tokenEnv, hostOf(owner), hostOf(origin), hostOf(origin), tokenHostEnv)
	}
	value, err := tokenstore.Load(origin)
	if err != nil {
		return sendToken{}, tokenFileError(origin, "read", err)
	}
	return sendToken{
		value: value,
		name:  "the saved API token",
		fix:   fmt.Sprintf("save a valid token with 'secrex token set%s', or send as a guest after 'secrex token delete%s'", hostArg(origin), hostArg(origin)),
	}, nil
}

// needsAccountError explains how to provide the credential that a send command lacks.
func needsAccountError(problem, origin string) error {
	variables := tokenEnv
	if origin != protocol.DefaultOrigin {
		variables = fmt.Sprintf("%s together with %s=%s", tokenEnv, tokenHostEnv, hostOf(origin))
	}
	return &Error{
		Code: ExitUsage,
		Message: fmt.Sprintf("%s, but none is saved for %s%s; run 'secrex token set%s' first, set %s, or use %s in GitHub Actions",
			problem, hostOf(origin), nothingCreated, hostArg(origin), variables, oidcRuleFlag),
	}
}

func isRejectedToken(err error) bool {
	var serverErr *client.ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 401
}

func rejectedTokenError(token sendToken, err error) error {
	return &Error{
		Code:    ExitServer,
		Message: fmt.Sprintf("server error (HTTP 401): %s is invalid or has been revoked, so no secret was created; %s", token.name, token.fix),
		Err:     err,
	}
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
		if err != nil {
			return nil, hiddenInputError(err,
				fmt.Sprintf("cannot hide typed input in this terminal; pass the token through stdin instead, for example: secrex token set%s < token.txt", hostArg(origin)),
				"no token was saved",
				"failed to read the API token")
		}
		return raw, nil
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

'secrex init' saves a token too, and also sets up a key pair, with a one-time setup code from the website.

Manages the optional API token that 'secrex send', 'secrex inbox', 'secrex key', and 'secrex keygen --publish'
use to identify you. One token can be saved per host, and it is sent only to that host. Without a token,
secrets are sent as a guest. receive, end, and revoke never use a token.

API tokens work only with the closed-source server secrex.scaletag.top, not with the
open-source server.

For CI, these commands can take the token from the environment variable SECREX_TOKEN instead,
and 'secrex send' can do without one with --oidc-rule (see 'secrex send --help'). The commands
below are only about saved tokens.

Commands:
  set     Save a token, replacing any previous one. Type it at the hidden prompt or pass it
          through stdin. It is never accepted as an argument.
  status  Show whether a token is saved on this computer. Does not contact the server. 'secrex status' also
          asks the server whether it accepts the token.
  delete  Delete the token from this computer. This does not revoke it on the server.

Flags:
  --host <host>  Secrex HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help
`)
}
