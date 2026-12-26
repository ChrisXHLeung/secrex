package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	accountKeyPrefix      = "sxp_"
	accountKeyIDHexDigits = 16
	maxAccountKeyName     = 64

	// MaxAccountKeys is how many public keys an account can publish.
	MaxAccountKeys = 5
)

// ErrInvalidAccountKeyName indicates a name that the server would refuse.
var ErrInvalidAccountKeyName = errors.New("the name must have 1 to 64 characters and no control characters")

// LookupRequest is the JSON request body for POST /api/secrex/public-keys/lookup.
type LookupRequest struct {
	Email string `json:"email"`
}

// LookupResponse is the JSON response body for HTTP 200 from POST /api/secrex/public-keys/lookup. The keys are those that
// the account with this address has published or, with a token, the one that the account of the token has confirmed for
// this address. The answer does not say which.
type LookupResponse struct {
	PublicKeys []string `json:"publicKeys"`
}

// PublishKeyRequest is the JSON request body for POST /api/secrex/account-keys.
type PublishKeyRequest struct {
	PublicKey string `json:"publicKey"`
	Name      string `json:"name,omitempty"`
}

// AccountKey describes a published public key. It is the JSON response body for HTTP 201 from
// POST /api/secrex/account-keys.
type AccountKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   int64  `json:"createdAt"`
}

// AccountKeyList is the JSON response body for HTTP 200 from GET /api/secrex/account-keys.
type AccountKeyList struct {
	Keys []AccountKey `json:"keys"`
}

// IsValid reports whether every field has the form that the server promises.
func (k AccountKey) IsValid() bool {
	return IsValidAccountKeyID(k.ID) && k.Name != "" && utf8.ValidString(k.Name) &&
		len(k.Fingerprint) == 2*sha256.Size && isLowerHex(k.Fingerprint) && k.CreatedAt > 0
}

// IsValidAccountKeyID reports whether id matches ^sxp_[0-9a-f]{16}$.
func IsValidAccountKeyID(id string) bool {
	digits, ok := strings.CutPrefix(id, accountKeyPrefix)
	return ok && len(digits) == accountKeyIDHexDigits && isLowerHex(digits)
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Fingerprint returns the SHA-256 hash of the text of a public key in lowercase hexadecimal digits.
func Fingerprint(publicKey string) string {
	sum := sha256.Sum256([]byte(publicKey))
	return hex.EncodeToString(sum[:])
}

// ParseAccountKeyName removes spaces at both ends and applies the rules of the server.
func ParseAccountKeyName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	units := 0
	for _, r := range name {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return "", ErrInvalidAccountKeyName
		}
		units += utf16.RuneLen(r)
	}
	if units < 1 || units > maxAccountKeyName || !utf8.ValidString(name) {
		return "", ErrInvalidAccountKeyName
	}
	return name, nil
}
