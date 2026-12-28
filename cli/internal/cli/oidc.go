package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const (
	oidcRuleFlag        = "--oidc-rule"
	oidcRuleEnv         = "SECREX_OIDC_RULE"
	oidcRequestURLEnv   = "ACTIONS_ID_TOKEN_REQUEST_URL"
	oidcRequestTokenEnv = "ACTIONS_ID_TOKEN_REQUEST_TOKEN"
)

// oidcRule is a GitHub Actions rule. id is empty if none was given.
type oidcRule struct {
	id     string
	source string // the flag or variable that it comes from
}

// findOIDCRule returns the rule from the flag, or else from the environment. A rule that cannot be used is an error and
// never falls back to a token or to guest. consequence ends the message.
func findOIDCRule(rule string, flagGiven bool, env secretEnv, consequence string) (oidcRule, error) {
	source := oidcRuleFlag
	if !flagGiven {
		var set bool
		if rule, set = os.LookupEnv(oidcRuleEnv); !set {
			return oidcRule{}, nil
		}
		source = oidcRuleEnv
	}
	if env.token != "" {
		return oidcRule{}, &Error{Code: ExitUsage, Message: fmt.Sprintf("%s and %s cannot be used together; keep only one of them%s", source, tokenEnv, consequence)}
	}
	if !protocol.IsValidOIDCRule(rule) {
		return oidcRule{}, &Error{Code: ExitUsage, Message: fmt.Sprintf("invalid rule ID in %s (expected sxg_ followed by hexadecimal digits)%s", source, consequence)}
	}
	return oidcRule{id: rule, source: source}, nil
}

// input returns what is needed to sign in with the rule, and whether GitHub Actions provides it here.
func (r oidcRule) input(origin string, env secretEnv) (in client.OIDCInput, ready bool) {
	requestURL := os.Getenv(oidcRequestURLEnv)
	in = client.OIDCInput{Origin: origin, RuleID: r.id, RequestURL: requestURL, RequestToken: env.oidcToken}
	return in, requestURL != "" && env.oidcToken != ""
}

// resolveOIDC returns what is needed to sign in with GitHub Actions OIDC, or nil if no rule was given.
func resolveOIDC(origin, rule string, flagGiven bool, env secretEnv) (*client.OIDCInput, error) {
	found, err := findOIDCRule(rule, flagGiven, env, nothingCreated)
	if err != nil || found.id == "" {
		return nil, err
	}
	in, ready := found.input(origin, env)
	if !ready {
		return nil, &Error{
			Code: ExitUsage,
			Message: fmt.Sprintf("%s works only in a GitHub Actions job that may request an identity token, but %s or %s is not set; add 'permissions: id-token: write' to the job%s",
				found.source, oidcRequestURLEnv, oidcRequestTokenEnv, nothingCreated),
		}
	}
	return &in, nil
}

// signInWithOIDC returns a short-lived token, which is kept only in memory.
func (a *App) signInWithOIDC(ctx context.Context, in client.OIDCInput) (sendToken, error) {
	value, err := a.client().ExchangeOIDC(ctx, in)
	if err != nil {
		return sendToken{}, &Error{Code: ClassifyError(err), Message: fmt.Sprintf("GitHub Actions OIDC failed: %v%s", err, nothingCreated), Err: err}
	}
	return sendToken{
		value: value,
		name:  "the short-lived token for this job",
		fix:   "run the job again",
	}, nil
}
