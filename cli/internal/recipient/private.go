package recipient

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"filippo.io/age"
	"filippo.io/hpke"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

// typePrivateKey is how a post-quantum private key starts.
const typePrivateKey = "AGE-SECRET-KEY-PQ-1"

// PrivateKeys holds the post-quantum private keys from one file or variable.
type PrivateKeys struct {
	keys []privateKey
}

type privateKey struct {
	key       hpke.PrivateKey
	publicKey string
}

// Wipe drops the keys. The packages that hold them give no access to the memory.
func (k *PrivateKeys) Wipe() { k.keys = nil }

// newPrivateKey takes a key that the age package has generated or parsed.
func newPrivateKey(identity *age.HybridIdentity) (privateKey, error) {
	seed, err := keyPayload(identity.String(), typePrivateKey, privateKeyBytes)
	if err != nil {
		return privateKey{}, err
	}
	defer crypto.Wipe(seed)
	key, err := kem().NewPrivateKey(seed)
	if err != nil {
		return privateKey{}, errPayload
	}
	return privateKey{key: key, publicKey: identity.Recipient().String()}, nil
}

// GeneratePrivateKey returns a new post-quantum key pair. file is the content of a private key file in the
// format of age-keygen, and the caller must wipe it.
func GeneratePrivateKey(now time.Time) (file []byte, publicKey string, err error) {
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, "", errors.New("failed to generate a key pair")
	}
	publicKey = identity.Recipient().String()
	// Large enough that the key is never copied to a bigger buffer.
	file = make([]byte, 0, 4096)
	file = fmt.Appendf(file, "# created: %s\n# public key: %s\n%s\n", now.UTC().Format(time.RFC3339), publicKey, identity)
	return file, publicKey, nil
}

// NewTemporaryKey returns a new post-quantum key pair that exists only in memory. Wipe can only drop the private key.
func NewTemporaryKey() (keys *PrivateKeys, publicKey string, err error) {
	failed := errors.New("failed to generate a key pair")
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, "", failed
	}
	key, err := newPrivateKey(identity)
	if err != nil {
		return nil, "", failed
	}
	return &PrivateKeys{keys: []privateKey{key}}, key.publicKey, nil
}

// PostQuantumPublicKey computes the public key of the only private key in k.
func (k *PrivateKeys) PostQuantumPublicKey() (string, error) {
	found := ""
	for _, key := range k.keys {
		if found != "" && found != key.publicKey {
			return "", errors.New("it has more than one post-quantum private key")
		}
		found = key.publicKey
	}
	if found == "" {
		return "", errors.New("it has no post-quantum private key (AGE-SECRET-KEY-PQ-1...)")
	}
	return found, nil
}

// ParsePrivateKeys reads post-quantum private keys with one per line. Empty lines and comments are ignored. The caller can
// wipe data afterwards. The errors never contain any part of data.
func ParsePrivateKeys(data []byte) (*PrivateKeys, error) {
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\ufeff")))
	if len(data) == 0 {
		return nil, errors.New("it is empty")
	}
	oldType := errors.New("only post-quantum private keys (AGE-SECRET-KEY-PQ-1...) are supported; " +
		"AGE-SECRET-KEY-1... and SSH private keys are not")
	if bytes.HasPrefix(data, []byte("-----BEGIN ")) {
		return nil, oldType
	}
	result := &PrivateKeys{}
	for i, raw := range bytes.Split(data, []byte("\n")) {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		if bytes.HasPrefix(line, []byte("AGE-SECRET-KEY-1")) {
			return nil, fmt.Errorf("line %d: %w", i+1, oldType)
		}
		text := string(line)
		if !strings.HasPrefix(text, typePrivateKey) {
			return nil, fmt.Errorf("line %d is not a supported private key", i+1)
		}
		identity, err := age.ParseHybridIdentity(text)
		if err != nil {
			return nil, fmt.Errorf("line %d is not a supported private key", i+1)
		}
		key, err := newPrivateKey(identity)
		if err != nil {
			return nil, fmt.Errorf("line %d is not a supported private key", i+1)
		}
		result.keys = append(result.keys, key)
	}
	if len(result.keys) == 0 {
		return nil, errors.New("it has no private key")
	}
	return result, nil
}
