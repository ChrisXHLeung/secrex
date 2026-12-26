package protocol

import "strings"

const (
	apiTokenPrefix   = "sxt_"
	shortTokenPrefix = "sxs_"
	setupCodePrefix  = "sxu_"
	tokenBodyChars   = 43

	oidcRulePrefix   = "sxg_"
	maxOIDCRuleChars = 128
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

// IsValidShortToken reports whether token matches ^sxs_[A-Za-z0-9_-]{43}$, the form of the short-lived
// tokens issued for GitHub Actions.
func IsValidShortToken(token string) bool {
	return isToken(token, shortTokenPrefix)
}

// HasShortTokenPrefix reports whether token claims to be a short-lived token, even if it is not complete.
func HasShortTokenPrefix(token string) bool {
	return strings.HasPrefix(token, shortTokenPrefix)
}

// IsValidSetupCode reports whether code matches ^sxu_[A-Za-z0-9_-]{43}$, the form of the one-time codes that
// 'secrex init' exchanges for an API token.
func IsValidSetupCode(code []byte) bool {
	return isToken(string(code), setupCodePrefix)
}

// IsValidOIDCRule reports whether rule has the form of a GitHub Actions rule ID, sxg_ and hexadecimal digits.
func IsValidOIDCRule(rule string) bool {
	body, ok := strings.CutPrefix(rule, oidcRulePrefix)
	if !ok || body == "" || len(rule) > maxOIDCRuleChars {
		return false
	}
	for i := 0; i < len(body); i++ {
		if c := body[i]; !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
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
