package protocol

import (
	"errors"
	"strings"
)

const (
	maxEmailBytes      = 254
	maxEmailLocalBytes = 64
)

// ErrInvalidEmail indicates something other than a single plain email address.
var ErrInvalidEmail = errors.New("invalid email address")

// NormalizeEmail returns the form in which the closed-source server compares addresses. ValidateEmail must have
// accepted the address, so it is ASCII without spaces.
func NormalizeEmail(address string) string {
	return strings.ToLower(address)
}

// ValidateEmail accepts exactly one plain ASCII address, such as name@example.com. Display names,
// quoted local parts, and address lists are rejected.
func ValidateEmail(address string) error {
	local, domain, ok := strings.Cut(address, "@")
	if !ok || len(address) > maxEmailBytes || local == "" || len(local) > maxEmailLocalBytes {
		return ErrInvalidEmail
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return ErrInvalidEmail
	}
	for i := 0; i < len(local); i++ {
		c := local[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlnum && strings.IndexByte(".!#$%&'*+/=?^_`{|}~-", c) < 0 {
			return ErrInvalidEmail
		}
	}
	if !isValidDNSHost(strings.ToLower(domain)) {
		return ErrInvalidEmail
	}
	return nil
}
