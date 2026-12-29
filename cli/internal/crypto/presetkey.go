package crypto

import (
	"bytes"
	"crypto/sha256"
	"encoding/base32"
	"regexp"

	"golang.org/x/crypto/pbkdf2"
)

const (
	maxRepeatedChars = 8

	// The server compares check values, so these must never change.
	presetCheckSaltPrefix = "secrex-preset-key-v1:"
	presetCheckIterations = 600000
	presetCheckBytes      = 32
)

// PresetKeyProblem says why something cannot be a preset key. It reads as a clause and never contains the key.
type PresetKeyProblem string

func (p PresetKeyProblem) Error() string {
	return string(p)
}

const (
	problemFormat PresetKeyProblem = "it is not in the format of the keys that the website generates: 64 characters, in 13 groups of 4 " +
		"with hyphens between them; for an older preset key, generate a new one on the website"
	problemRepeated PresetKeyProblem = "it only repeats the same 1 to 8 characters"
)

// presetKeyFormat is the format of 32 random bytes in Base32 without I, L, O, and U. The last character has only 1 bit of
// them.
var presetKeyFormat = regexp.MustCompile(`^(?:[0-9A-HJKMNP-TV-Z]{4}-){12}[0-9A-HJKMNP-TV-Z]{3}[0G]$`)

// presetKeyLetters are the digits of Base32 as Crockford defines it.
const presetKeyLetters = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// GeneratePresetKey returns a new preset key with 32 random bytes, which the caller must wipe. It uses no network.
func GeneratePresetKey() ([]byte, error) {
	random, err := randomBytes(PasswordBytes)
	if err != nil {
		return nil, err
	}
	defer Wipe(random)
	encoding := base32.NewEncoding(presetKeyLetters).WithPadding(base32.NoPadding)
	encoded := make([]byte, encoding.EncodedLen(len(random)))
	defer Wipe(encoded)
	encoding.Encode(encoded, random)
	key := make([]byte, 0, len(encoded)+len(encoded)/4)
	for i, c := range encoded {
		if i > 0 && i%4 == 0 {
			key = append(key, '-')
		}
		key = append(key, c)
	}
	if err := CheckPresetKey(key); err != nil {
		Wipe(key)
		return nil, err
	}
	return key, nil
}

// CheckPresetKey returns a PresetKeyProblem if a new secret cannot be encrypted with key. The website applies the same
// rules. They do not apply to a key that opens a secret, which can be an older one.
func CheckPresetKey(key []byte) error {
	if !presetKeyFormat.Match(key) {
		return problemFormat
	}
	for size := 1; size <= maxRepeatedChars; size++ {
		if bytes.Equal(key[size:], key[:len(key)-size]) {
			return problemRepeated
		}
	}
	return nil
}

// PresetKeyCheck returns the value by which the server recognizes a preset key of the account that
// accountSalt belongs to. The salt is used as the text that the server sent, without decoding it. The
// value is as confidential as an API token.
func PresetKeyCheck(key []byte, accountSalt string) string {
	sum := pbkdf2.Key(key, []byte(presetCheckSaltPrefix+accountSalt), presetCheckIterations, presetCheckBytes, sha256.New)
	defer Wipe(sum)
	return EncodeBase64URL(sum)
}
