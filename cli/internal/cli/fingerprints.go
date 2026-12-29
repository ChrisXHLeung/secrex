package cli

import (
	"fmt"
	"slices"

	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
)

const expectFlag = "--expect-fingerprint"

// errPinRemoved explains the command 'pin', which showed and deleted the fingerprints that 'send --to' saved. The files of
// earlier versions in secrex/pins are neither read nor changed.
var errPinRemoved = &Error{
	Code:    ExitUsage,
	Message: "pin was removed: 'secrex send --to' no longer saves or checks fingerprints; use " + expectFlag,
}

// parseFingerprints refuses an empty value, for example from an unset variable, so that it never turns off the check.
func parseFingerprints(values []string) ([]string, error) {
	fingerprints := make([]string, 0, len(values))
	for _, value := range values {
		fingerprint, err := protocol.ParseFingerprint(value)
		if err != nil {
			return nil, &Error{Code: ExitUsage, Message: expectFlag + ": " + err.Error() + nothingCreated, Err: err}
		}
		fingerprints = append(fingerprints, fingerprint)
	}
	return fingerprints, nil
}

// checkExpected decides whether a secret may be encrypted for the public keys that the server returned for an email
// address. Every one must have a fingerprint given with --expect-fingerprint. Without that flag, all are accepted. Nothing
// here says anything about the account.
func (a *App) checkExpected(email string, expected []string, keys *recipient.PublicKeys) error {
	if len(expected) == 0 {
		return nil
	}
	var unknown []string
	for _, key := range keys.Texts() {
		if fingerprint := protocol.Fingerprint(key); !slices.Contains(expected, fingerprint) {
			unknown = append(unknown, fingerprint)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	w := a.stderr()
	fmt.Fprintf(w, "Fingerprints that the server returned for %s and that are not known:\n", email)
	for _, fingerprint := range unknown {
		fmt.Fprintf(w, "  %s\n", protocol.ShowFingerprint(fingerprint))
	}
	return &Error{
		Code: ExitCrypto,
		Message: "the server returned a public key for " + email + " that does not match " + expectFlag + nothingCreated +
			". Compare the fingerprints with the recipient through another channel first.",
	}
}
