package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
)

// Values in statusReport.
const (
	serverSupported   = "supported"
	serverUnsupported = "unsupported"

	sourceEnvToken    = "env_token"
	sourceEnvOIDC     = "env_oidc"
	sourceStoredToken = "stored_token"
	sourceGuest       = "guest"

	scopeOIDC  = "oidc"
	scopeGuest = "guest"

	matchFound        = "matched"
	matchNotPublished = "not_published"
	matchSkipped      = "skipped"
	matchUnsupported  = "unsupported"
)

// statusReport is the output of 'secrex status --json'. It never holds a token, a private key, or the value of an
// environment variable. A nil pointer means that something is not known, or does not apply.
type statusReport struct {
	Host             string         `json:"host"`
	CLIVersion       string         `json:"cliVersion"`
	Server           string         `json:"server"`
	CredentialSource string         `json:"credentialSource"`
	CredentialValid  *bool          `json:"credentialValid"`
	Scope            *string        `json:"scope"`
	LocalKey         localKeyStatus `json:"localKey"`
	CloudKeyMatch    string         `json:"cloudKeyMatch"`
	CloudKeyID       string         `json:"cloudKeyId,omitempty"`
	OIDCEnvReady     *bool          `json:"oidcEnvReady,omitempty"`
}

// localKeyStatus describes the private key in the default place.
type localKeyStatus struct {
	Exists      bool    `json:"exists"`
	Path        string  `json:"path"`
	Fingerprint *string `json:"fingerprint"`
	Error       string  `json:"error,omitempty"`
}

func (a *App) runStatus(ctx context.Context, args []string, env secretEnv) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	jsonOut := fs.Bool("json", false, "")
	if err := parseFlags(fs, args, "status"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printStatusHelp(a.stdout())
			return nil
		}
		return err
	}
	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}

	report := statusReport{
		Host: hostOf(origin), CLIVersion: version, Server: serverSupported, CredentialSource: sourceGuest, CloudKeyMatch: matchSkipped,
	}
	// The same order as for 'secrex send'. Nothing falls back to another credential.
	var token sendToken
	rule, err := findOIDCRule("", false, env, "")
	if err != nil {
		return err
	}
	if rule.id != "" {
		report.CredentialSource = sourceEnvOIDC
	} else {
		if token, err = a.resolveToken(origin, env.token, ""); err != nil {
			return err
		}
		switch {
		case token.fromEnv:
			report.CredentialSource = sourceEnvToken
		case token.value != "":
			report.CredentialSource = sourceStoredToken
		}
	}
	report.LocalKey = a.localKeyStatus()

	checkErr := a.checkCredential(ctx, origin, rule, token, env, &report)
	// A refused credential is a result too. After any other error, the report would be incomplete.
	refused := report.CredentialValid != nil && !*report.CredentialValid
	if checkErr != nil && !refused {
		return checkErr
	}
	if err := a.printStatus(report, *jsonOut); err != nil {
		return err
	}
	return checkErr
}

// checkCredential asks the server about the credential and completes the report.
func (a *App) checkCredential(ctx context.Context, origin string, rule oidcRule, token sendToken, env secretEnv, report *statusReport) error {
	if rule.id != "" {
		in, ready := rule.input(origin, env)
		report.OIDCEnvReady = &ready
		if ready {
			value, err := a.client().ExchangeOIDC(ctx, in)
			switch {
			case client.SkewOf(err) != client.NoSkew:
				report.Server, report.CloudKeyMatch = serverUnsupported, matchUnsupported
				return nil
			case client.IsOIDCRejected(err):
				report.CredentialValid = new(bool)
				return statusFailure("GitHub Actions OIDC failed: "+err.Error(), err)
			case err != nil:
				return statusFailure("GitHub Actions OIDC failed: "+err.Error(), err)
			}
			token = sendToken{value: value, name: "the short-lived token for this job"}
		}
	}

	status, supported, err := a.client().Status(ctx, origin, token.value)
	switch {
	case token.value != "" && isRejectedToken(err):
		report.CredentialValid = new(bool)
		return statusFailure(fmt.Sprintf("server error (HTTP 401): %s is invalid or has been revoked", token.name), err)
	case err != nil:
		return statusFailure("could not check the server: "+err.Error(), err)
	case !supported:
		report.Server, report.CloudKeyMatch = serverUnsupported, matchUnsupported
		if report.CredentialSource == sourceGuest {
			report.Scope = pointer(scopeGuest)
		}
		return nil
	case report.CredentialSource == sourceGuest:
		report.Scope = pointer(scopeGuest)
		return nil
	case token.value == "": // a rule that cannot be used here
		return nil
	}
	report.CredentialValid = pointer(true)
	report.Scope = &status.Scope
	if status.Source == protocol.SourceOIDC {
		report.Scope = pointer(scopeOIDC)
	}
	if status.Scope != protocol.ScopeFull || report.LocalKey.Fingerprint == nil {
		return nil
	}

	keys, err := a.client().ListAccountKeys(ctx, origin, token.value)
	switch {
	case isRejectedToken(err): // revoked since the last request
		report.CredentialValid, report.Scope = new(bool), nil
		return statusFailure(fmt.Sprintf("server error (HTTP 401): %s is invalid or has been revoked", token.name), err)
	case client.SkewOf(err) != client.NoSkew:
		report.CloudKeyMatch = matchUnsupported
		return nil
	case err != nil:
		return statusFailure("could not list the public keys of your account: "+err.Error(), err)
	}
	report.CloudKeyMatch = matchNotPublished
	for _, key := range keys {
		if key.Fingerprint == *report.LocalKey.Fingerprint {
			report.CloudKeyMatch, report.CloudKeyID = matchFound, key.ID
			break
		}
	}
	return nil
}

func pointer[T any](value T) *T { return &value }

// statusFailure gives a problem of the server the same exit code as a network error. Exit code 4 is only for a refusal.
func statusFailure(message string, err error) error {
	code := ClassifyError(err)
	var serverErr *client.ServerError
	if errors.As(err, &serverErr) && serverErr.StatusCode >= 500 {
		code = ExitNetwork
	}
	return &Error{Code: code, Message: message + retryHint(err), Err: err}
}

// localKeyStatus reads the private key that 'secrex receive' tries first. It never asks for a passphrase and changes
// nothing.
func (a *App) localKeyStatus() localKeyStatus {
	path, err := defaultIdentityPath()
	if err != nil {
		return localKeyStatus{Error: err.Error()}
	}
	status := localKeyStatus{Exists: true, Path: path}
	data, err := filesafe.ReadLimitedInput(path, nil, maxIdentityFileBytes)
	switch {
	case errors.Is(err, os.ErrNotExist):
		status.Exists = false
		return status
	case errors.Is(err, filesafe.ErrInputTooLarge):
		status.Error = "too large for a private key"
		return status
	case err != nil:
		status.Error = "cannot be read"
		return status
	}
	defer crypto.Wipe(data)
	keys, err := recipient.ParsePrivateKeys(data, func() []byte { return nil }, a.passphraseFor(path))
	if err != nil {
		status.Error = err.Error()
		return status
	}
	defer keys.Wipe()
	publicKey, err := keys.PostQuantumPublicKey()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Fingerprint = pointer(protocol.Fingerprint(publicKey))
	return status
}

func (a *App) printStatus(r statusReport, jsonOut bool) error {
	if jsonOut {
		enc := json.NewEncoder(a.stdout())
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			return &Error{Code: ExitFile, Message: "failed to write JSON output", Err: err}
		}
		return nil
	}

	server := "supports this check"
	if r.Server == serverUnsupported {
		server = "does not support this check (the open-source server, or an older version)"
	}
	credential := map[string]string{
		sourceEnvToken:    "API token in " + tokenEnv,
		sourceEnvOIDC:     "GitHub Actions rule in " + oidcRuleEnv,
		sourceStoredToken: "saved API token",
		sourceGuest:       "none (secrets are sent as a guest)",
	}[r.CredentialSource]
	switch {
	case r.CredentialValid != nil && *r.CredentialValid:
		credential += ", accepted by the server"
	case r.CredentialValid != nil:
		credential += ", refused by the server"
	case r.CredentialSource != sourceGuest:
		credential += ", not checked"
	}
	scope := "unknown"
	if r.Scope != nil {
		scope = map[string]string{
			protocol.ScopeFull: "full", protocol.ScopeSendOnly: "can only send", scopeOIDC: "can only send (GitHub Actions)", scopeGuest: "guest",
		}[*r.Scope]
	}
	key := r.LocalKey.Path
	switch {
	case r.LocalKey.Error != "":
		key += " (" + r.LocalKey.Error + ")"
	case !r.LocalKey.Exists:
		key += " (not found)"
	}
	match := map[string]string{
		matchFound:        "published for your account as " + r.CloudKeyID,
		matchNotPublished: "not published for your account",
		matchSkipped:      "not checked",
		matchUnsupported:  "not supported by the server",
	}[r.CloudKeyMatch]

	w := a.stdout()
	fmt.Fprintf(w, "Host:        %s\nCLI version: %s\nServer:      %s\nCredential:  %s\nScope:       %s\n", r.Host, r.CLIVersion, server, credential, scope)
	if r.OIDCEnvReady != nil {
		state := "ready"
		if !*r.OIDCEnvReady {
			state = fmt.Sprintf("not ready: %s or %s is not set; a GitHub Actions job gets them with 'permissions: id-token: write'", oidcRequestURLEnv, oidcRequestTokenEnv)
		}
		fmt.Fprintf(w, "OIDC:        %s\n", state)
	}
	fmt.Fprintf(w, "Private key: %s\n", key)
	if r.LocalKey.Fingerprint != nil {
		fmt.Fprintf(w, "Fingerprint: %s\n", *r.LocalKey.Fingerprint)
	}
	fmt.Fprintf(w, "Public key:  %s\n", match)
	return nil
}

func (a *App) printStatusHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex status [--json] [--host <host>]

Shows the version of this CLI, the credential that 'secrex send' would use for the host, whether the server
accepts it and what it can do, and whether the public key of this computer is published for your account.
Sends no secret and changes nothing on this computer. Tokens and private keys are never shown.

The credential is chosen like for 'secrex send': the rule in SECREX_OIDC_RULE, then SECREX_TOKEN if it belongs
to the host, then the saved API token. Without any of them, secrets are sent as a guest. With a rule, the
command signs in with GitHub Actions OIDC. Outside a job that may do so, it only says what is missing.

The private key is the one in secrex/identity.txt in your configuration directory. Its public key is compared
by its SHA-256 fingerprint, for which the token must have full access.

The open-source server does not have this check. The command then shows what it knows without the server.
'secrex token status' shows only the saved token and never contacts the server.

--json writes an object with these fields to stdout:
  host, cliVersion
  server            "supported" or "unsupported"
  credentialSource  "env_token", "env_oidc", "stored_token", or "guest"
  credentialValid   true, false, or null if it was not checked
  scope             "full", "send_only", "oidc", "guest", or null if it is not known
  localKey          {"exists", "path", "fingerprint", "error"}, with fingerprint null if there is none, and
                    error only if the file cannot be used
  cloudKeyMatch     "matched", "not_published", "skipped", or "unsupported"
  cloudKeyId        ID of the published key, only if cloudKeyMatch is "matched"
  oidcEnvReady      true or false, only if credentialSource is "env_oidc"

Exit codes: 0 if the check was completed, whatever it found; 2 for wrong arguments or environment variables; 3 if the
server cannot be reached or has a problem; 4 if the server refuses the credential, which is also shown on stdout;
6 if the saved token cannot be read.

Flags:
  --json         Write JSON to stdout
  --host <host>  Secrex HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help
`)
}
