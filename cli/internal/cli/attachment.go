package cli

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/ChrisXHLeung/secrex/cli/internal/archive"
	"github.com/ChrisXHLeung/secrex/cli/internal/client"
)

// quotedName matches a path or name in an error of package archive, which quotes them with %q.
var quotedName = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// packAttachment packs the file or folder given with --attach and tells the sender what was left out.
func (a *App) packAttachment(path string) ([]byte, error) {
	packed, err := archive.Pack(path)
	if err != nil {
		code := ExitFile
		if errors.Is(err, archive.ErrLimit) || errors.Is(err, archive.ErrName) || errors.Is(err, archive.ErrKind) {
			code = ExitUsage
		}
		reason := err.Error()
		if a.menu {
			// The menu shows no path that was typed, and no name in the attached folder.
			reason = quotedName.ReplaceAllLiteralString(reason, "(name not shown)")
		}
		return nil, &Error{Code: code, Message: "failed to attach: " + reason + nothingCreated, Err: err}
	}
	if packed.Skipped > 0 {
		fmt.Fprintf(a.stderr(), "Note: symbolic links or special files in the attached folder that are not sent: %d\n", packed.Skipped)
	}
	return packed.Data, nil
}

// explainRefusedAttachment adds what the sender can do if the server refused a secret with an attachment.
func explainRefusedAttachment(err error) error {
	var serverErr *client.ServerError
	if !errors.As(err, &serverErr) {
		return err
	}
	hint := ""
	skew := client.NoSkew
	switch {
	case serverErr.StatusCode == 400 && serverErr.Code != "invalid_key_check":
		hint = " This server may be an older version that does not support this kind of attachment. If so, it must be updated first."
		skew = client.ServerOutdated
	case serverErr.StatusCode == 413:
		hint = " The server, or a proxy in front of it, does not accept an attachment of this size. It may be an older version or have a lower limit. Its operator must update it or raise the limit, or you can send a smaller attachment."
		skew = client.ServerOutdated
	case serverErr.StatusCode == 503:
		hint = " The server has no space for the attachment now. Try again later, or send a smaller one."
	default:
		return err
	}
	return &Error{Code: ExitServer, Message: err.Error() + hint + " No secret was created.", Err: err, Skew: skew}
}

// explainUnopened adds what the recipient can do if the server refused to open a secret because of its
// attachment. The secret is still unread then.
func explainUnopened(err error) error {
	var serverErr *client.ServerError
	if !errors.As(err, &serverErr) {
		return err
	}
	hint := ""
	switch serverErr.StatusCode {
	case 410:
		hint = " The secret was not opened, and trying again will not help. Ask the sender to send it again."
	case 426:
		hint = " The secret was not opened. Update this CLI and run the same command again."
	default:
		return err
	}
	return &Error{Code: ExitServer, Message: err.Error() + hint, Err: err}
}
