package attachment

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

const (
	chosenMagic       = "SECREXA2"
	argon2ParamBytes  = 4 + 1 + 1
	chosenHeaderBytes = len(chosenMagic) + argon2ParamBytes + saltBytes + nonceBytes

	// The Argon2id settings of new attachments. Memory is in KiB.
	argon2Memory  = 64 * 1024
	argon2Time    = 3
	argon2Threads = 4

	// The settings accepted when opening, so that a file cannot demand unlimited memory or time.
	minArgon2Memory  = 64 * 1024
	maxArgon2Memory  = 256 * 1024
	minArgon2Time    = 3
	maxArgon2Time    = 10
	minArgon2Threads = 1
	maxArgon2Threads = 4

	minChosenChars  = 16
	maxChosenChars  = 256
	maxRepeatedSize = 8

	// The server compares check values, so these must never change.
	checkSaltPrefix = "secrex-attachment-password-v1:"
	checkIterations = 600000
	checkBytes      = 32
)

var errRandom = errors.New("failed to generate random bytes")

// PasswordProblem says why a password cannot be a chosen attachment password. It reads as a clause and
// never contains the password.
type PasswordProblem string

func (p PasswordProblem) Error() string {
	return string(p)
}

const (
	problemCharacter PasswordProblem = "it contains a character that is not allowed; only English letters, digits, spaces, and ASCII symbols are"
	problemShort     PasswordProblem = "it is shorter than 16 characters"
	problemLong      PasswordProblem = "it is longer than 256 characters"
	problemEdgeSpace PasswordProblem = "it starts or ends with a space"
	problemRepeated  PasswordProblem = "it only repeats the same 1 to 8 characters"
)

// CheckPassword returns a PasswordProblem if a sender cannot choose this password. The website applies the
// same rules.
func CheckPassword(password []byte) error {
	for _, c := range password {
		if c < 0x20 || c > 0x7e {
			return problemCharacter
		}
	}
	switch {
	case len(password) < minChosenChars:
		return problemShort
	case len(password) > maxChosenChars:
		return problemLong
	case password[0] == ' ' || password[len(password)-1] == ' ':
		return problemEdgeSpace
	}
	for size := 1; size <= maxRepeatedSize; size++ {
		if bytes.Equal(password[size:], password[:len(password)-size]) {
			return problemRepeated
		}
	}
	return nil
}

// PasswordCheck returns the value that tells the server which chosen password an email uses. Like the
// token, it must not be shown or logged.
func PasswordCheck(password []byte, apiToken string) string {
	sum := pbkdf2.Key(password, []byte(checkSaltPrefix+apiToken), checkIterations, checkBytes, sha256.New)
	defer crypto.Wipe(sum)
	return base64.RawURLEncoding.EncodeToString(sum)
}

// checkArgon2Params must run before deriveChosenKey, which allocates the memory that the header asks for.
func checkArgon2Params(header []byte) error {
	memory, time, threads := argon2Params(header)
	if memory < minArgon2Memory || memory > maxArgon2Memory ||
		time < minArgon2Time || time > maxArgon2Time ||
		threads < minArgon2Threads || threads > maxArgon2Threads {
		return ErrUnsupported
	}
	return nil
}

func argon2Params(header []byte) (memory, time uint32, threads uint8) {
	params := header[len(chosenMagic):]
	return binary.BigEndian.Uint32(params), uint32(params[4]), params[5]
}

func deriveChosenKey(password, header []byte) []byte {
	memory, time, threads := argon2Params(header)
	salt := header[len(chosenMagic)+argon2ParamBytes : chosenHeaderBytes-nonceBytes]
	return argon2.IDKey(password, salt, time, memory, threads, keyBytes)
}

// Sealer encrypts one attachment with a password chosen by the sender. The slow key derivation happens in
// NewSealer, so that it can finish before a secret is created.
type Sealer struct {
	header []byte
	key    []byte
}

// NewSealer checks the password and derives the key for a new random salt.
func NewSealer(password []byte) (*Sealer, error) {
	if err := CheckPassword(password); err != nil {
		return nil, err
	}
	header := make([]byte, 0, chosenHeaderBytes)
	header = append(header, chosenMagic...)
	header = binary.BigEndian.AppendUint32(header, argon2Memory)
	header = append(header, argon2Time, argon2Threads)
	random := len(header)
	header = header[:chosenHeaderBytes]
	if _, err := rand.Read(header[random:]); err != nil {
		return nil, errRandom
	}
	return &Sealer{header: header, key: deriveChosenKey(password, header)}, nil
}

// Seal packs and encrypts the share URL and secret password. It works only once, because the salt and nonce
// must be new for every attachment.
func (s *Sealer) Seal(shareURL, secretPassword string) ([]byte, error) {
	if s.key == nil {
		return nil, errors.New("the attachment key was already used")
	}
	defer s.Wipe()
	return encrypt(s.header, s.key, shareURL, secretPassword)
}

// Wipe erases the key.
func (s *Sealer) Wipe() {
	crypto.Wipe(s.key)
	s.key = nil
}
