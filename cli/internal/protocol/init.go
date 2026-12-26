package protocol

import "encoding/json"

// SetupCodeInvalid is the error code of HTTP 401 from POST /api/secrex/init for a setup code that has expired, was used
// or revoked, or never existed. The server does not say which.
const SetupCodeInvalid = "setup_code_invalid"

// TokenLimit is the error code of HTTP 409 from POST /api/secrex/init for an account that cannot have another API token.
// The setup code stays unused then.
const TokenLimit = "token_limit"

// The values of InitResponse.PubkeyStatus.
const (
	PubkeyPublished    = "published"     // the key is new in the account
	PubkeyExisting     = "existing"      // the account already had this key
	PubkeySkipped      = "skipped"       // the request had no key
	PubkeyLimitReached = "limit_reached" // the account already has MaxAccountKeys other keys
)

// InitRequest is the JSON request body for POST /api/secrex/init. It has either a PublicKey or SendOnly.
type InitRequest struct {
	// SetupCode is a JSON string. A valid code needs no escaping, and unlike a Go string, it can be erased.
	SetupCode json.RawMessage `json:"setupCode"`
	Name      string          `json:"name,omitempty"`
	PublicKey string          `json:"publicKey,omitempty"`
	SendOnly  bool            `json:"sendOnly,omitempty"`
}

// InitResponse is the JSON response body for HTTP 201 from POST /api/secrex/init. KeyID and Fingerprint describe the
// published key and are set if PubkeyStatus is "published" or "existing". The server also sends tokenPrefix, which the
// CLI does not read, because it computes the masked token itself.
type InitResponse struct {
	Token        string `json:"token"`
	MachineName  string `json:"machineName"`
	PubkeyStatus string `json:"pubkeyStatus"`
	KeyID        string `json:"keyId"`
	Fingerprint  string `json:"fingerprint"`
}
