package database

import "errors"

const keyChars = 64

var (
	ErrKeyMissing = errors.New("DB_ENCRYPTION_KEY environment variable is required (64 hexadecimal characters)")
	ErrKeyInvalid = errors.New("DB_ENCRYPTION_KEY must contain exactly 64 hexadecimal characters")
)

// Key is the key of the database, in hexadecimal. Open wipes it. Never log it.
type Key struct {
	hex []byte
}

// ParseKey never repeats the value in an error.
func ParseKey(value string) (*Key, error) {
	if value == "" {
		return nil, ErrKeyMissing
	}
	if len(value) != keyChars {
		return nil, ErrKeyInvalid
	}
	for i := range len(value) {
		if !isHex(value[i]) {
			return nil, ErrKeyInvalid
		}
	}
	return &Key{hex: []byte(value)}, nil
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func (k *Key) wipe() {
	clear(k.hex)
}
