package protocol

import "strings"

const (
	apiTokenPrefix  = "sxt_"
	setupCodePrefix = "sxu_"
	tokenBodyChars  = 43
)

func isToken(token, prefix string) bool {
	body, ok := strings.CutPrefix(token, prefix)
	if !ok || len(body) != tokenBodyChars {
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

// IsValidAPIToken reports whether token matches ^sxt_[A-Za-z0-9_-]{43}$.
func IsValidAPIToken(token string) bool {
	return isToken(token, apiTokenPrefix)
}

// IsValidSetupCode reports whether code matches ^sxu_[A-Za-z0-9_-]{43}$, the form of the one-time codes that
// 'secrex init' exchanges for an API token.
func IsValidSetupCode(code []byte) bool {
	return isToken(string(code), setupCodePrefix)
}

// MaskAPIToken returns a display-safe identifier showing only the last four characters.
func MaskAPIToken(token string) string {
	if !IsValidAPIToken(token) {
		return apiTokenPrefix + "****"
	}
	return apiTokenPrefix + "****" + token[len(token)-4:]
}
