package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

// Supported unread secret lifetime values in minutes (matching server/src/secrex.js LIFETIME_MINUTES).
const (
	Lifetime15Minutes = 15
	Lifetime1Hour     = 60
	Lifetime1Day      = 1440
	Lifetime7Days     = 10080
	DefaultLifetime   = Lifetime7Days
)

var (
	// ErrInvalidLifetime indicates an unsupported unread lifetime value.
	ErrInvalidLifetime = errors.New("invalid lifetime")
	// ErrInvalidRevokeCode indicates a malformed private revoke code or revoke record.
	ErrInvalidRevokeCode = errors.New("invalid revoke code")
	// ErrInvalidSessionRecord indicates a malformed session token or session record.
	ErrInvalidSessionRecord = errors.New("invalid session record")
)

// CreateRequest is the JSON request body for POST /api/secrex/.
type CreateRequest struct {
	ID               string `json:"id"`
	Claim            string `json:"claim"`
	Body             string `json:"body"`
	BodyNonce        string `json:"bodyNonce"`
	Wrapped          string `json:"wrapped"`
	WrapNonce        string `json:"wrapNonce"`
	Attachment       string `json:"attachment,omitempty"`
	AttachmentNonce  string `json:"attachmentNonce,omitempty"`
	ExpiresInMinutes int    `json:"expiresInMinutes,omitempty"`
	// RecipientEnvelope is the master secret encrypted for the recipient's public keys. A secret with a
	// password has none.
	RecipientEnvelope string `json:"recipientEnvelope,omitempty"`
	// WaitCode is the code of the recipient who waits for this secret. It is only valid with a RecipientEnvelope.
	WaitCode string `json:"waitCode,omitempty"`
	// RecipientEmail is the address given with 'send --to', in the form of NormalizeEmail, so that the server can list
	// the secret in the inbox of that account. It is only sent together with a token. The answer of the server must
	// not depend on whether there is such an account.
	RecipientEmail string `json:"recipientEmail,omitempty"`
}

// CreateResponse is the JSON response body for HTTP 201 from POST /api/secrex/.
type CreateResponse struct {
	ID        string `json:"id"`
	Revocable bool   `json:"revocable"`
	ExpiresAt int64  `json:"expiresAt"`
}

// UnlockResponse is the JSON response body for HTTP 200 from GET /api/secrex/<id>/unlock.
type UnlockResponse struct {
	RecipientEnvelope string `json:"recipientEnvelope"`
}

// ClaimRequest is the JSON request body for POST /api/secrex/<id>/claim.
type ClaimRequest struct {
	Claim   string `json:"claim"`
	Session string `json:"session"`
}

// ClaimResponse is the JSON response body for HTTP 200 from POST /api/secrex/<id>/claim.
type ClaimResponse struct {
	Body            string `json:"body"`
	BodyNonce       string `json:"bodyNonce"`
	Wrapped         string `json:"wrapped"`
	WrapNonce       string `json:"wrapNonce"`
	Attachment      string `json:"attachment"`
	AttachmentNonce string `json:"attachmentNonce"`
	ExpiresAt       int64  `json:"expiresAt"`
	RemainingMs     int64  `json:"remainingMs"`
	// From is the authenticated sender. Only the closed-source server sends it, and not for every secret.
	From string `json:"from,omitempty"`
}

// EndRequest is the JSON request body for POST /api/secrex/<id>/end.
type EndRequest struct {
	Session string `json:"session"`
}

// RevokeRequest is the JSON request body for POST /api/secrex/<id>/revoke.
type RevokeRequest struct {
	Revoke string `json:"revoke"`
}

// EmailRequest is the JSON request body for POST /api/secrex/<id>/email.
type EmailRequest struct {
	To string `json:"to"`
}

// PresetKeySaltResponse is the JSON response body for HTTP 200 from GET /api/secrex/preset-keys/salt.
type PresetKeySaltResponse struct {
	Salt  string `json:"salt"`
	Count int    `json:"count"`
}

// OIDCRequest is the JSON request body for POST /api/auth/github-oidc.
type OIDCRequest struct {
	RuleID string `json:"ruleId"`
	Token  string `json:"token"`
}

// OIDCResponse is the JSON response body for HTTP 200 from POST /api/auth/github-oidc.
type OIDCResponse struct {
	Token string `json:"token"`
}

// Reasons in OIDCErrorResponse.
const (
	// OIDCTokenInvalid means that the identity token itself cannot be used, whatever the rule is.
	OIDCTokenInvalid = "token_invalid"
	// OIDCRuleMismatch means that the rule and the job do not belong together. It does not say why, or whether the rule exists.
	OIDCRuleMismatch = "rule_mismatch"
)

// OIDCErrorResponse is the JSON response body for HTTP 401 from POST /api/auth/github-oidc. Older servers send no reason.
type OIDCErrorResponse struct {
	Reason string `json:"reason"`
}

// ErrorResponse is the JSON error envelope returned by the server APIs.
type ErrorResponse struct {
	Error string `json:"error"`
}

// SessionRecord is the local 0600 JSON file format written by --session-out and read by --session-file.
type SessionRecord struct {
	Origin    string `json:"origin"`
	ID        string `json:"id"`
	Session   string `json:"session"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	// RecipientEnvelope is set for a secret that a private key opens. The server deletes its copy when the
	// session starts.
	RecipientEnvelope string `json:"recipientEnvelope,omitempty"`
}

// RevokeRecord is the local 0600 JSON file format written by --revoke-out and read by --revoke-file.
type RevokeRecord struct {
	Origin     string `json:"origin"`
	ID         string `json:"id"`
	RevokeCode string `json:"revokeCode"`
}

// IsValidLifetimeMinutes reports whether minutes is one of the server-accepted TTL enum values.
func IsValidLifetimeMinutes(minutes int) bool {
	return minutes == Lifetime15Minutes ||
		minutes == Lifetime1Hour ||
		minutes == Lifetime1Day ||
		minutes == Lifetime7Days
}

// ParseLifetimeMinutes parses a human-friendly or numeric lifetime value into minutes.
// Accepted values: 15m/15, 1h/60, 1d/24h/1440, 7d/10080.
func ParseLifetimeMinutes(raw string) (int, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "7d", "10080":
		return Lifetime7Days, nil
	case "15m", "15":
		return Lifetime15Minutes, nil
	case "1h", "60m", "60":
		return Lifetime1Hour, nil
	case "1d", "24h", "1440":
		return Lifetime1Day, nil
	default:
		if n, err := strconv.Atoi(s); err == nil && IsValidLifetimeMinutes(n) {
			return n, nil
		}
		return 0, fmt.Errorf("%w: must be one of 15m (15), 1h (60), 1d (1440), or 7d (10080)", ErrInvalidLifetime)
	}
}

// ParseRevokeCode parses and validates a Secrex private revoke code (<id>.<revokeSecret>).
func ParseRevokeCode(raw string) (id string, secret string, err error) {
	trimmed := strings.TrimSpace(raw)
	parts := strings.Split(trimmed, ".")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("%w: expected <id>.<secret>", ErrInvalidRevokeCode)
	}
	if !crypto.IsValidID(parts[0]) || !crypto.IsValidToken32(parts[1]) {
		return "", "", fmt.Errorf("%w: malformed id or secret", ErrInvalidRevokeCode)
	}
	return parts[0], parts[1], nil
}

// ParseRevokeInput parses either a JSON RevokeRecord or a plain <id>.<secret> private revoke code.
func ParseRevokeInput(raw []byte, defaultOrigin string) (origin string, id string, secret string, fromJSON bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", "", "", false, fmt.Errorf("%w: empty input", ErrInvalidRevokeCode)
	}
	if trimmed[0] == '{' {
		var rec RevokeRecord
		if err := json.Unmarshal(trimmed, &rec); err != nil {
			return "", "", "", true, fmt.Errorf("%w: invalid JSON revoke record", ErrInvalidRevokeCode)
		}
		canonicalOrigin, err := ValidateOrigin(rec.Origin)
		if err != nil {
			return "", "", "", true, err
		}
		parsedID, parsedSecret, err := ParseRevokeCode(rec.RevokeCode)
		if err != nil {
			return "", "", "", true, err
		}
		if rec.ID != "" && rec.ID != parsedID {
			return "", "", "", true, fmt.Errorf("%w: record id does not match revoke code", ErrInvalidRevokeCode)
		}
		return canonicalOrigin, parsedID, parsedSecret, true, nil
	}

	canonicalOrigin, err := ValidateOrigin(defaultOrigin)
	if err != nil {
		return "", "", "", false, err
	}
	parsedID, parsedSecret, err := ParseRevokeCode(string(trimmed))
	if err != nil {
		return "", "", "", false, err
	}
	return canonicalOrigin, parsedID, parsedSecret, false, nil
}

// ParseSessionInput parses either a JSON SessionRecord or a raw 32-byte base64url session token.
func ParseSessionInput(raw []byte) (rec SessionRecord, fromJSON bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return SessionRecord{}, false, fmt.Errorf("%w: empty input", ErrInvalidSessionRecord)
	}
	if trimmed[0] == '{' {
		if err := json.Unmarshal(trimmed, &rec); err != nil {
			return SessionRecord{}, true, fmt.Errorf("%w: invalid JSON session record", ErrInvalidSessionRecord)
		}
		canonicalOrigin, err := ValidateOrigin(rec.Origin)
		if err != nil {
			return SessionRecord{}, true, err
		}
		if !crypto.IsValidID(rec.ID) || !crypto.IsValidToken32(rec.Session) {
			return SessionRecord{}, true, fmt.Errorf("%w: invalid id or session token", ErrInvalidSessionRecord)
		}
		if rec.RecipientEnvelope != "" {
			if _, err := crypto.DecodeBase64URLRange(rec.RecipientEnvelope, 1, crypto.MaxRecipientEnvelopeBytes); err != nil {
				return SessionRecord{}, true, fmt.Errorf("%w: invalid recipient envelope", ErrInvalidSessionRecord)
			}
		}
		rec.Origin = canonicalOrigin
		return rec, true, nil
	}

	token := string(trimmed)
	if !crypto.IsValidToken32(token) {
		return SessionRecord{}, false, fmt.Errorf("%w: invalid session token", ErrInvalidSessionRecord)
	}
	return SessionRecord{Session: token}, false, nil
}
