package cli

import (
	"context"
	"flag"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const notOpened = "; the secret was not opened"

const receiveForms = "use secrex receive <ID> or secrex receive <share link>"

// looksLikeFlag reports whether arg starts with "-" and is not a secret ID. Other clients may create IDs that
// start with "-". A misspelled flag can also have the 22 characters of an ID, but only lowercase letters and
// hyphens, which practically never happens in a random ID.
func looksLikeFlag(arg string) bool {
	if len(arg) < 2 || arg[0] != '-' {
		return false
	}
	return !crypto.IsValidID(arg) || strings.Trim(arg, "-abcdefghijklmnopqrstuvwxyz") == ""
}

// splitPositional separates positional arguments from flags, so that they can come in any order.
// Everything after "--" is positional.
func splitPositional(fs *flag.FlagSet, args []string) (flags, positional []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return flags, append(positional, args[i+1:]...)
		}
		if !looksLikeFlag(arg) {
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

// receiveWithTypedKey asks for the extraction key and opens the secret. A key that the server refuses does
// not use up the secret, so it can be corrected. Any other failure, such as a timeout, may mean that the
// secret was opened, so it is final.
func (a *App) receiveWithTypedKey(ctx context.Context, input client.ReceiveInput) (client.ReceiveResult, error) {
	var res client.ReceiveResult
	err := a.askKey(notOpened, func(key []byte) (string, error) {
		if len(key) == 0 {
			return "No key was entered. Nothing was sent to the server.", &Error{Code: ExitUsage, Message: "no key was entered" + notOpened}
		}
		input.Key = key
		var err error
		res, err = a.client().Receive(ctx, input)
		if client.IsUnavailable(err) {
			return "Either the ID or key is wrong, or the secret is no longer available because it was opened or cancelled, or has expired. " +
				"The server does not say which.", err
		}
		return "", err
	})
	return res, err
}

// receiveTarget is the secret that the positional argument of receive refers to. origin is empty if only an
// ID was given.
type receiveTarget struct {
	origin string
	id     string
}

// parseReceiveTarget accepts an ID or a share link. Errors never repeat the argument, which may be a key
// given by mistake.
func parseReceiveTarget(arg string) (receiveTarget, error) {
	if crypto.IsValidID(arg) {
		return receiveTarget{id: arg}, nil
	}
	if strings.Contains(arg, "://") {
		if strings.Contains(arg, "#") {
			return receiveTarget{}, &Error{
				Code:    ExitUsage,
				Message: "a link with a password (the part from # on) is not accepted as an argument, because arguments stay in the shell history; leave out that part and type it when asked, or save the whole link in a file and use --url-file <path>",
			}
		}
		link, err := protocol.ParseShareLink(arg)
		if err != nil {
			return receiveTarget{}, &Error{Code: ExitUsage, Message: err.Error() + "; " + receiveForms, Err: err}
		}
		return receiveTarget{origin: link.Origin, id: link.ID}, nil
	}
	return receiveTarget{}, &Error{
		Code:    ExitUsage,
		Message: "the argument is not a complete secret ID or share link; " + receiveForms + "; the key is not an argument, you are asked for it",
	}
}
