package protocol

import "strings"

const (
	apiTokenPrefix    = "sxt_"
	apiTokenBodyChars = 43
)

// IsValidAPIToken reports whether token matches ^sxt_[A-Za-z0-9_-]{43}$.
func IsValidAPIToken(token string) bool {
	body, ok := strings.CutPrefix(token, apiTokenPrefix)
	if !ok || len(body) != apiTokenBodyChars {
		return false
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlnum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// MaskAPIToken returns a display-safe identifier showing only the last four characters.
func MaskAPIToken(token string) string {
	if !IsValidAPIToken(token) {
		return apiTokenPrefix + "****"
	}
	return apiTokenPrefix + "****" + token[len(token)-4:]
}
