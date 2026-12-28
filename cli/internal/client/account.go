package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// endpointNotFound is the answer of the open-source server to unknown paths. It has neither preset keys nor
// GitHub Actions rules nor email.
const endpointNotFound = "Endpoint not found."

// maxIdentityTokenChars is far above the size of a GitHub Actions identity token.
const maxIdentityTokenChars = 16 * 1024

// ErrNoPresetKeys indicates an account that has no preset keys.
var ErrNoPresetKeys = errors.New("the account has no preset keys")

// PresetKeyCheck fetches the salt of the account that apiToken belongs to and returns the check value of key.
func (c *Client) PresetKeyCheck(ctx context.Context, origin, apiToken string, key []byte) (string, error) {
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin:   origin,
		Path:     protocol.PresetKeySaltPath,
		APIToken: apiToken,
	})
	if err != nil {
		return "", err
	}
	defer crypto.Wipe(resp.Body)
	switch resp.StatusCode {
	case 200:
	case 404:
		return "", &ServerError{StatusCode: 404, Message: "this server does not support preset keys", Skew: ServerWithoutAccounts}
	default:
		return "", parseServerError(resp)
	}
	var salt protocol.PresetKeySaltResponse
	if json.Unmarshal(resp.Body, &salt) != nil || !crypto.IsValidToken32(salt.Salt) || salt.Count < 0 {
		return "", &transport.Error{Message: "invalid preset key response from server"}
	}
	if salt.Count == 0 {
		return "", ErrNoPresetKeys
	}
	return crypto.PresetKeyCheck(key, salt.Salt), nil
}

// OIDCInput holds inputs for signing in a GitHub Actions job.
type OIDCInput struct {
	Origin string
	RuleID string
	// RequestURL and RequestToken come from GitHub Actions. RequestToken is sent only to RequestURL.
	RequestURL   string
	RequestToken string
}

// ExchangeOIDC gets an identity token for the job from GitHub, made out to the origin of the Secrex server,
// and exchanges it there for a short-lived token that can only send secrets.
func (c *Client) ExchangeOIDC(ctx context.Context, in OIDCInput) (string, error) {
	origin, err := protocol.ValidateOrigin(in.Origin)
	if err != nil {
		return "", err
	}
	identity, err := c.requestIdentity(ctx, in, origin)
	if err != nil {
		return "", fmt.Errorf("could not get an identity token from GitHub Actions: %w", err)
	}

	reqBody, err := json.Marshal(protocol.OIDCRequest{RuleID: in.RuleID, Token: identity})
	if err != nil {
		return "", errors.New("failed to encode the sign-in request")
	}
	defer crypto.Wipe(reqBody)
	resp, err := c.transport().Do(ctx, transport.Request{Origin: origin, Path: protocol.OIDCPath, Body: reqBody})
	if err != nil {
		return "", err
	}
	defer crypto.Wipe(resp.Body)
	switch resp.StatusCode {
	case 200:
	case 401:
		return "", oidcRejection(resp.Body, origin)
	case 404:
		return "", &ServerError{StatusCode: 404, Message: "this server does not support GitHub Actions OIDC", Skew: ServerWithoutAccounts}
	case 503:
		return "", &ServerError{StatusCode: 503, Message: "the server cannot check GitHub Actions identities right now; try again later"}
	default:
		return "", parseServerError(resp)
	}
	var answer protocol.OIDCResponse
	if json.Unmarshal(resp.Body, &answer) != nil || !protocol.IsValidShortToken(answer.Token) {
		return "", &transport.Error{Message: "invalid sign-in response from server"}
	}
	return answer.Token, nil
}

// oidcRejected is the code of an error for a job that the server did not accept.
const oidcRejected = "oidc_rejected"

// IsOIDCRejected reports whether the Secrex server refused the identity token of a job. An answer of GitHub does not count.
func IsOIDCRejected(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 401 && serverErr.Code == oidcRejected
}

// oidcRejection describes HTTP 401 for a sign-in by its reason, which older servers do not send. No text comes from the
// server.
func oidcRejection(body []byte, audience string) *ServerError {
	var answer protocol.OIDCErrorResponse
	_ = json.Unmarshal(body, &answer)
	message := "the server did not accept this job for the OIDC rule; " +
		"check the rule ID, and that the repository and the branch, tag, or environment of the job match the rule"
	switch answer.Reason {
	case protocol.OIDCTokenInvalid:
		message = "the server did not accept the identity token of this job; check that the job has 'permissions: id-token: write', " +
			"that the token has not expired, and that its audience is " + audience
	case protocol.OIDCRuleMismatch:
		message = "the server did not accept this job for the OIDC rule; check that the rule ID in SECREX_OIDC_RULE or --oidc-rule belongs to " +
			"the repository, the ref (branch or tag), and the environment of this job"
	}
	return &ServerError{StatusCode: 401, Message: message, Code: oidcRejected}
}

func (c *Client) requestIdentity(ctx context.Context, in OIDCInput, audience string) (string, error) {
	// GitHub's address already has a query, which must stay as it is.
	separator := "?"
	if strings.Contains(in.RequestURL, "?") {
		separator = "&"
	}
	resp, err := c.transport().RequestIdentity(ctx, transport.IdentityRequest{
		URL:   in.RequestURL + separator + "audience=" + url.QueryEscape(audience),
		Token: in.RequestToken,
	})
	if err != nil {
		return "", err
	}
	defer crypto.Wipe(resp.Body)
	if resp.StatusCode != 200 {
		// The body is left out, because it comes from another service.
		return "", &ServerError{StatusCode: resp.StatusCode, Message: "GitHub refused the request"}
	}
	var answer struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(resp.Body, &answer) != nil || !isJWT(answer.Value) {
		return "", &transport.Error{Message: "invalid response"}
	}
	return answer.Value, nil
}

// isJWT reports whether token has the form of a signed JWT. Only the server can check the signature.
func isJWT(token string) bool {
	parts := strings.Split(token, ".")
	if len(token) > maxIdentityTokenChars || len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if _, err := crypto.DecodeBase64URL(part); err != nil {
			return false
		}
	}
	return true
}
