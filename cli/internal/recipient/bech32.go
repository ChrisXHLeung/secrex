package recipient

import (
	"errors"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

const (
	bech32Letters        = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	bech32ChecksumLetter = 6
)

var errPayload = errors.New("the key does not have the expected form")

// keyPayload returns the size bytes that a key holds in Bech32 after prefix. The age package has checked the key before,
// also its checksum, but it gives no access to these bytes. Leftover bits must be zero. The caller must wipe the bytes of
// a private key.
func keyPayload(key, prefix string, size int) ([]byte, error) {
	letters, ok := strings.CutPrefix(key, prefix)
	if !ok || len(letters) != (size*8+4)/5+bech32ChecksumLetter {
		return nil, errPayload
	}
	letters = letters[:len(letters)-bech32ChecksumLetter]
	payload := make([]byte, 0, size)
	bits, count := uint32(0), 0
	for i := 0; i < len(letters); i++ {
		c := letters[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		value := strings.IndexByte(bech32Letters, c)
		if value < 0 {
			crypto.Wipe(payload)
			return nil, errPayload
		}
		bits, count = bits<<5|uint32(value), count+5
		if count >= 8 {
			count -= 8
			payload = append(payload, byte(bits>>count))
			bits &= 1<<count - 1
		}
	}
	if len(payload) != size || bits != 0 {
		crypto.Wipe(payload)
		return nil, errPayload
	}
	return payload, nil
}
