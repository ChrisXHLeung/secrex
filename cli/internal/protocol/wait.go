package protocol

import (
	"errors"
	"strings"
)

// waitCodeLetters are the characters of a code: digits and letters without 0, 1, I, L, and O.
const waitCodeLetters = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

const waitCodeChars = 12

// ErrInvalidWaitCode indicates something other than a complete code of 'receive --wait'.
var ErrInvalidWaitCode = errors.New("invalid code: a code has 12 letters and digits, such as ABCD-EFGH-2345, and never 0, 1, I, L, or O")

// WaitRequest is the JSON request body for POST /api/secrex/wait.
type WaitRequest struct {
	PublicKey        string `json:"publicKey"`
	WaitToken        string `json:"waitToken"`
	ExpiresInMinutes int    `json:"expiresInMinutes"`
}

// WaitResponse is the JSON response body for HTTP 201 from POST /api/secrex/wait.
type WaitResponse struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
}

// WaitKeyResponse is the JSON response body for HTTP 200 from GET /api/secrex/wait/<code>.
type WaitKeyResponse struct {
	PublicKey string `json:"publicKey"`
	ExpiresAt int64  `json:"expiresAt"`
}

// WaitTokenRequest is the JSON request body for POST /api/secrex/wait/<code>/poll and /cancel.
type WaitTokenRequest struct {
	WaitToken string `json:"waitToken"`
}

// PollResponse is the JSON response body for HTTP 200 from POST /api/secrex/wait/<code>/poll. SecretID is set
// if Status is "ready". The other status is "waiting".
type PollResponse struct {
	Status   string `json:"status"`
	SecretID string `json:"secretId"`
}

// ParseWaitCode returns a code in the form that is sent to the server: 12 characters in upper case. Hyphens and
// the case of raw do not matter. The error does not repeat raw.
func ParseWaitCode(raw string) (string, error) {
	code := []byte(strings.ReplaceAll(raw, "-", ""))
	for i, c := range code {
		if c >= 'a' && c <= 'z' {
			code[i] = c - 'a' + 'A'
		}
	}
	if !isWaitCode(string(code)) {
		return "", ErrInvalidWaitCode
	}
	return string(code), nil
}

func isWaitCode(code string) bool {
	if len(code) != waitCodeChars {
		return false
	}
	for i := 0; i < len(code); i++ {
		if strings.IndexByte(waitCodeLetters, code[i]) < 0 {
			return false
		}
	}
	return true
}

// ShowWaitCode returns the form for people of a code from ParseWaitCode.
func ShowWaitCode(code string) string {
	return code[:4] + "-" + code[4:8] + "-" + code[8:]
}
