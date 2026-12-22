// Package attachment creates and opens the encrypted share attachment sent by email.
// Everything happens in memory; nothing is unpacked to disk.
package attachment

import (
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

const (
	passwordBytes = 20
	passwordChars = 32
	groupChars    = 4
	alphabet      = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
)

// ErrInvalidPassword indicates an attachment password with a wrong length or character.
var ErrInvalidPassword = errors.New("invalid attachment password format (expected 32 letters and digits in groups of 4)")

var crockford = base32.NewEncoding(alphabet).WithPadding(base32.NoPadding)

// GeneratePassword returns a random 160-bit attachment password, such as "XXXX-XXXX-...".
func GeneratePassword() (string, error) {
	raw := make([]byte, passwordBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.New("failed to generate the attachment password")
	}
	defer crypto.Wipe(raw)
	encoded := crockford.EncodeToString(raw)
	groups := make([]string, 0, passwordChars/groupChars)
	for i := 0; i < len(encoded); i += groupChars {
		groups = append(groups, encoded[i:i+groupChars])
	}
	return strings.Join(groups, "-"), nil
}

// ParsePassword decodes a typed attachment password. It ignores case, spaces, and hyphens, and reads
// O as 0 and I or L as 1.
func ParsePassword(input []byte) ([]byte, error) {
	// Trims the line ending of a password file as well.
	input = bytes.TrimSpace(input)
	cleaned := make([]byte, 0, passwordChars)
	defer func() { crypto.Wipe(cleaned) }()
	for _, c := range input {
		if c == ' ' || c == '-' {
			continue
		}
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		switch c {
		case 'O':
			c = '0'
		case 'I', 'L':
			c = '1'
		}
		if len(cleaned) == passwordChars || strings.IndexByte(alphabet, c) < 0 {
			return nil, ErrInvalidPassword
		}
		cleaned = append(cleaned, c)
	}
	if len(cleaned) != passwordChars {
		return nil, ErrInvalidPassword
	}
	key := make([]byte, passwordBytes)
	if n, err := crockford.Decode(key, cleaned); err != nil || n != passwordBytes {
		crypto.Wipe(key)
		return nil, ErrInvalidPassword
	}
	return key, nil
}
