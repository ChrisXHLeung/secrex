package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const receiveForms = "use one of these: secrex receive <ID>, secrex receive <share link>, or secrex receive secrex-share.tar.gz.enc"

// splitPositional separates positional arguments from flags, so that they can come in any order.
// Everything after "--" is positional. So is an argument in the form of a secret ID, even if it starts
// with "-": an ID has 22 characters, and no flag of receive has that length.
func splitPositional(fs *flag.FlagSet, args []string) (flags, positional []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return flags, append(positional, args[i+1:]...)
		}
		if len(arg) < 2 || arg[0] != '-' || crypto.IsValidID(arg) {
			positional = append(positional, arg)
			continue
		}
		flags = append(flags, arg)
		name, _, hasValue := strings.Cut(strings.TrimPrefix(arg[1:], "-"), "=")
		f := fs.Lookup(name)
		if f == nil || hasValue {
			continue
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return flags, positional
}

// receiveWithTypedPassword asks for the share password and opens the secret. A password that the server
// refuses does not use up the secret, so it can be corrected. Any other failure, such as a timeout, may
// mean that the secret was opened, so it is final.
func (a *App) receiveWithTypedPassword(ctx context.Context, input client.ReceiveInput) (client.ReceiveResult, error) {
	var res client.ReceiveResult
	err := sharePasswordPrompt.ask(a, func(raw []byte) (string, error) {
		input.Password = string(bytes.TrimSpace(raw))
		if !crypto.IsValidPassword(input.Password) {
			return "This is not a complete password, which has 43 characters. Nothing was sent to the server.",
				&Error{Code: ExitUsage, Message: "invalid share password format"}
		}
		var err error
		res, err = a.client().Receive(ctx, input)
		if client.IsUnavailable(err) {
			return "Either the ID or password is wrong, or the secret is no longer available because it was opened or cancelled, or has expired. " +
				"The server does not say which.", err
		}
		return "", err
	})
	return res, err
}

// receiveTarget is what the positional argument of receive refers to: a secret on a server or an
// emailed attachment. origin is empty if only an ID was given.
type receiveTarget struct {
	origin     string
	id         string
	attachment string
}

// parseReceiveTarget tells the three forms apart by these rules, in this order: an argument in the form
// of an ID is an ID, one that contains "://" is a share link, and anything else is the path of an
// existing file. Errors never repeat the argument, which may be a password given by mistake.
func parseReceiveTarget(arg string) (receiveTarget, error) {
	if crypto.IsValidID(arg) {
		return receiveTarget{id: arg}, nil
	}
	if strings.Contains(arg, "://") {
		if strings.Contains(arg, "#") {
			return receiveTarget{}, &Error{
				Code:    ExitUsage,
				Message: "a link with a password (the part from # on) is not accepted as an argument, because arguments stay in the shell history; leave out that part and type the password when asked, or save the whole link in a file and use --url-file <path>",
			}
		}
		link, err := protocol.ParseShareLink(arg)
		if err != nil {
			return receiveTarget{}, &Error{Code: ExitUsage, Message: err.Error() + "; " + receiveForms, Err: err}
		}
		return receiveTarget{origin: link.Origin, id: link.ID}, nil
	}
	// A file that exists but cannot be opened is reported when it is read.
	if _, err := os.Stat(arg); arg == "-" || (err != nil && !errors.Is(err, os.ErrPermission)) {
		return receiveTarget{}, &Error{
			Code:    ExitUsage,
			Message: "the argument is not a complete secret ID or share link, and there is no file with that name; " + receiveForms + "; the password is not an argument, you are asked for it",
		}
	}
	return receiveTarget{attachment: arg}, nil
}
