package protocol

import (
	"errors"
	"strings"
)

// waitCodeLetters are the characters of a code: digits and letters without 0, 1, I, L, and O.
const waitCodeLetters = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

const waitCodeChars = 12

// ErrInvalidWaitCode indicates something other than a code that the server gives.
var ErrInvalidWaitCode = errors.New("invalid code")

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

// WaitAddress is what the recipient gives to the sender: the code that the server knows, and the fingerprint of the public
// key behind it. The server never gets the fingerprint, so it cannot replace the public key unnoticed.
type WaitAddress struct {
	Code        string // in the form of ParseWaitCode
	Fingerprint string // in the form of Fingerprint
}

// ErrInvalidWaitAddress indicates something other than a complete code of 'receive --wait' for 'send --to-code'.
var ErrInvalidWaitAddress = errors.New("invalid code: a code is the whole text that 'secrex receive --wait' shows: 12 letters and digits, such as " +
	"ABCD-EFGH-2345, a dot, and 64 hexadecimal digits")

// ErrNoWaitFingerprint indicates a code without the part after the dot, as older versions show it.
var ErrNoWaitFingerprint = errors.New("incomplete code: the dot and the 64 hexadecimal digits after it are missing; the recipient sees them with the current " +
	"version of the Secrex CLI")

// ParseWaitAddress reads a complete code. Hyphens and the case matter only after the dot. No error repeats raw.
func ParseWaitAddress(raw string) (WaitAddress, error) {
	left, fingerprint, found := strings.Cut(raw, ".")
	code, err := ParseWaitCode(left)
	switch {
	case err != nil:
		return WaitAddress{}, ErrInvalidWaitAddress
	case !found:
		return WaitAddress{}, ErrNoWaitFingerprint
	case !IsFingerprint(fingerprint): // also with another dot
		return WaitAddress{}, ErrInvalidWaitAddress
	}
	return WaitAddress{Code: code, Fingerprint: fingerprint}, nil
}

// String returns the form for people.
func (w WaitAddress) String() string { return ShowWaitCode(w.Code) + "." + w.Fingerprint }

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
