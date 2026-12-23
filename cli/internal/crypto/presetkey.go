package crypto

import (
	"bytes"
	"crypto/sha256"

	"golang.org/x/crypto/pbkdf2"
)

const (
	minPresetKeyChars = 16
	maxPresetKeyChars = 256
	maxRepeatedChars  = 8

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
	problemCharacter PresetKeyProblem = "it contains a character that is not allowed; only English letters, digits, spaces, and ASCII symbols are"
	problemShort     PresetKeyProblem = "it is shorter than 16 characters"
	problemLong      PresetKeyProblem = "it is longer than 256 characters"
	problemEdgeSpace PresetKeyProblem = "it starts or ends with a space"
	problemRepeated  PresetKeyProblem = "it only repeats the same 1 to 8 characters"
)

// CheckPresetKey returns a PresetKeyProblem if key cannot be a preset key. The website applies the same rules.
func CheckPresetKey(key []byte) error {
	for _, c := range key {
		if c < 0x20 || c > 0x7e {
			return problemCharacter
		}
	}
	switch {
	case len(key) < minPresetKeyChars:
		return problemShort
	case len(key) > maxPresetKeyChars:
		return problemLong
	case key[0] == ' ' || key[len(key)-1] == ' ':
		return problemEdgeSpace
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
