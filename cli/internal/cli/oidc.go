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

// resolveOIDC returns what is needed to sign in with GitHub Actions OIDC, or nil if no rule was given. A rule
// that cannot be used is an error and never falls back to a token or to guest.
func resolveOIDC(origin, rule string, flagGiven bool, env secretEnv) (*client.OIDCInput, error) {
	source := oidcRuleFlag
	if !flagGiven {
		var set bool
		if rule, set = os.LookupEnv(oidcRuleEnv); !set {
			return nil, nil
		}
		source = oidcRuleEnv
	}
	if env.token != "" {
		return nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("%s and %s cannot be used together; keep only one of them%s", source, tokenEnv, nothingCreated)}
	}
	if !protocol.IsValidOIDCRule(rule) {
		return nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("invalid rule ID in %s (expected sxg_ followed by hexadecimal digits)%s", source, nothingCreated)}
	}
	requestURL := os.Getenv(oidcRequestURLEnv)
	if requestURL == "" || env.oidcToken == "" {
		return nil, &Error{
			Code: ExitUsage,
			Message: fmt.Sprintf("%s works only in a GitHub Actions job that may request an identity token, but %s or %s is not set; add 'permissions: id-token: write' to the job%s",
				source, oidcRequestURLEnv, oidcRequestTokenEnv, nothingCreated),
		}
	}
	return &client.OIDCInput{Origin: origin, RuleID: rule, RequestURL: requestURL, RequestToken: env.oidcToken}, nil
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
