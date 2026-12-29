package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

// The two sources of an extraction key besides the prompt. The flag comes first.
const (
	keyEnv  = "SECREX_KEY"
	keyFlag = "--key-file"
)

// oldPasswordEnv held the password of the encrypted email attachments that older versions sent.
const oldPasswordEnv = "SECREX_ATTACHMENT_PASSWORD"

const nothingCreated = "; no secret was created"

// secretEnv holds the environment variables with secrets. Not every command uses them, but none may pass
// them on to a child process.
type secretEnv struct {
	token        string
	setupCode    envValue
	key          envValue
	identity     envValue
	oldPasswords bool
	// guest makes send and status use no API token at all. Only the menu sets it, and its first screen says so.
	guest bool
}

// envValue tells an empty variable, for example from a missing CI secret, from one that is not set.
type envValue struct {
	value string
	set   bool
}

// takeSecretEnv reads the variables and removes them from the environment.
func takeSecretEnv() secretEnv {
	var env secretEnv
	env.token = takeEnv(tokenEnv).value
	env.setupCode = takeEnv(setupCodeEnv)
	env.key = takeEnv(keyEnv)
	env.identity = takeEnv(identityEnv)
	env.oldPasswords = takeEnv(oldPasswordEnv).set
	return env
}

func takeEnv(name string) envValue {
	value, set := os.LookupEnv(name)
	_ = os.Unsetenv(name)
	return envValue{value: value, set: set}
}

func (e secretEnv) checkRemoved() error {
	if !e.oldPasswords {
		return nil
	}
	return &Error{Code: ExitUsage, Message: oldPasswordEnv + " is no longer used, because emails have no attachment anymore; unset it, and use " +
		keyEnv + " for an extraction key"}
}

// refusedFlag is a flag that only explains why it is not accepted. It counts as a boolean flag, so that it is
// recognized with and without a value. The value is never kept or shown.
type refusedFlag struct {
	message string
	used    bool
}

func (f *refusedFlag) String() string   { return "" }
func (f *refusedFlag) IsBoolFlag() bool { return true }
func (f *refusedFlag) Set(string) error {
	f.used = true
	return errors.New("this flag is not accepted")
}

// GitHub Actions OIDC was removed. A rule must never become a send as a guest or with another credential.
const (
	oidcRuleFlag = "--oidc-rule"
	oidcRuleEnv  = "SECREX_OIDC_RULE"
	removedOIDC  = ", because GitHub Actions OIDC was removed; use an API token in " + tokenEnv + " instead"
)

// checkRemovedOIDC refuses the environment of a job that still has a rule, even an empty one.
func checkRemovedOIDC() error {
	if _, set := os.LookupEnv(oidcRuleEnv); set {
		return &Error{Code: ExitUsage, Message: oidcRuleEnv + " is not accepted anymore" + removedOIDC + ", and unset " + oidcRuleEnv}
	}
	return nil
}

const removedAttachment = " was removed, because emails have no attachment anymore; "

func refuseKeyFlag(fs *flag.FlagSet) {
	fs.Var(&refusedFlag{message: "--key is not accepted, because arguments stay in the shell history and other processes may see them; use " +
		keyFlag + " <path|-> or " + keyEnv}, "key", "")
	fs.Var(&refusedFlag{message: "--attachment-password-file" + removedAttachment + "use " + keyFlag + " <path|-> for an extraction key"},
		"attachment-password-file", "")
}

// flagGiven reports whether the flag was used, even with an empty value, for example from an unset variable.
func flagGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) {
		given = given || f.Name == name
	})
	return given
}

// stdinIsTerminal reports whether stdin is a terminal, from which a key must never be read visibly.
func (a *App) stdinIsTerminal() bool {
	f, ok := a.stdin().(*os.File)
	return ok && ttyinput.IsTerminal(f)
}

// trimLineEnd removes one LF or CRLF from the end.
func trimLineEnd(raw []byte) []byte {
	if line, ok := bytes.CutSuffix(raw, []byte("\n")); ok {
		return bytes.TrimSuffix(line, []byte("\r"))
	}
	return raw
}

// keySource says where an extraction key comes from.
type keySource struct {
	file      string
	fileGiven bool
	env       envValue
	// consequence ends every error message.
	consequence string
}

func (s keySource) given() bool {
	return s.fileGiven || s.env.set
}

// name is what messages call the key.
func (s keySource) name() string {
	if s.fileGiven {
		return "the key from " + keyFlag
	}
	return "the key in " + keyEnv
}

// readKey returns the key from its source. With --key-file -, a key can be typed in a terminal, where it is
// hidden.
func (a *App) readKey(s keySource) ([]byte, error) {
	key := []byte(s.env.value)
	switch {
	case s.fileGiven && s.file == "-" && a.stdinIsTerminal():
		var err error
		if key, err = a.readTypedKey(s.consequence); err != nil {
			return nil, err
		}
	case s.fileGiven:
		raw, err := filesafe.ReadLimitedInput(s.file, a.stdin(), maxControlFileBytes)
		if errors.Is(err, filesafe.ErrInputTooLarge) {
			return nil, &Error{Code: ExitUsage, Message: s.name() + " is too long" + s.consequence, Err: err}
		}
		if err != nil {
			return nil, &Error{Code: ExitFile, Message: "failed to read the key file" + s.consequence, Err: err}
		}
		key = trimLineEnd(raw)
	}
	if len(key) == 0 {
		msg := s.name() + " is empty" + s.consequence
		if !s.fileGiven {
			msg += "; set it to a key, or unset it"
		}
		return nil, &Error{Code: ExitUsage, Message: msg}
	}
	return key, nil
}

// readPresetKey returns the key for a send command after checking everything that can be checked locally.
func (a *App) readPresetKey(s keySource) ([]byte, error) {
	key, err := a.readKey(s)
	if err != nil {
		return nil, err
	}
	if err := crypto.CheckPresetKey(key); err != nil {
		crypto.Wipe(key)
		return nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("%s cannot be a preset key: %v%s", s.name(), err, s.consequence), Err: err}
	}
	return key, nil
}

// presetKeyCheck returns the value by which the server recognizes the key.
func (a *App) presetKeyCheck(ctx context.Context, origin string, token sendToken, key []byte) (string, error) {
	check, err := a.client().PresetKeyCheck(ctx, origin, token.value, key)
	switch {
	case err == nil:
		return check, nil
	case errors.Is(err, client.ErrNoPresetKeys):
		return "", &Error{Code: ExitServer, Message: "your account has no preset keys" + nothingCreated + "; add this key on the website first, or send without a key of your own", Err: err}
	case isRejectedToken(err):
		return "", rejectedTokenError(token, err)
	}
	return "", &Error{Code: ClassifyError(err), Message: fmt.Sprintf("could not check the preset key: %v%s", err, nothingCreated), Err: err}
}

func presetKeyMismatchError(s keySource, err error) error {
	return &Error{
		Code:    ExitServer,
		Message: fmt.Sprintf("server error (HTTP 403): %s is not one of the preset keys of your account%s; check it, or add it on the website", s.name(), nothingCreated),
		Err:     err,
	}
}
