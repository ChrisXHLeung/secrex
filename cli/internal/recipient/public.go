// Package recipient encrypts the master secret of a secret for the post-quantum public keys of its recipients, and
// decrypts it with one of their private keys. The keys have the text form of the age package, which only creates and
// checks them. The encryption is HPKE with ML-KEM-768, X25519, and AES-256-GCM. Its errors never contain any part of a key.
package recipient

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"
	"filippo.io/hpke"
)

// TypePostQuantum is the only type of public keys that a secret can be encrypted for, named after how the keys start.
const TypePostQuantum = "age1pq1"

var (
	// ErrPrivateKey indicates a private key where a public key belongs.
	ErrPrivateKey = errors.New("this is a private key, not a public key")
	// ErrOldType indicates a public key without protection against quantum computers.
	ErrOldType = errors.New("only post-quantum public keys (age1pq1...) are accepted; age1... and SSH keys are not")
	// ErrTooMany indicates more than MaxKeys different public keys.
	ErrTooMany = fmt.Errorf("there are too many public keys; one secret can have at most %d", MaxKeys)
	// ErrNoKeys indicates that no usable public key was given.
	ErrNoKeys = errors.New("no public key was found")
	// ErrNotPostQuantum indicates something else where a post-quantum public key belongs.
	ErrNotPostQuantum = errors.New("this is not a complete post-quantum public key (age1pq1...)")
)

// PublicKeys is a set of post-quantum public keys without duplicates.
type PublicKeys struct {
	keys []publicKey
	seen map[string]bool
}

type publicKey struct {
	key  hpke.PublicKey
	text string
}

// Len returns the number of keys.
func (k *PublicKeys) Len() int { return len(k.keys) }

// Texts returns the text of each key, in the order in which they were added.
func (k *PublicKeys) Texts() []string {
	texts := make([]string, len(k.keys))
	for i, key := range k.keys {
		texts[i] = key.text
	}
	return texts
}

// Counts returns the number of keys of each type.
func (k *PublicKeys) Counts() map[string]int { return map[string]int{TypePostQuantum: k.Len()} }

// Summary returns the number of keys of each type for people.
func (k *PublicKeys) Summary() string {
	return fmt.Sprintf("%d (%s: %d)", k.Len(), TypePostQuantum, k.Len())
}

// ContainsPrivateKey reports whether text has a private key in one of the usual formats.
func ContainsPrivateKey(text []byte) bool {
	upper := bytes.ToUpper(text)
	return bytes.Contains(upper, []byte("AGE-SECRET-KEY-")) || bytes.Contains(upper, []byte("PRIVATE KEY-----"))
}

// LooksLikeKey reports whether text starts like a public key of any type: with "age1", or with the name of an SSH key
// type and a space.
func LooksLikeKey(text string) bool {
	text = strings.TrimSpace(text)
	name, _, hasMore := strings.Cut(text, " ")
	return strings.HasPrefix(text, "age1") || hasMore && isSSHType(name)
}

func isSSHType(name string) bool {
	for _, prefix := range []string{"ssh-", "ecdsa-sha2-", "sk-ssh-", "sk-ecdsa-"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// AddLines adds every key in text, which has one key per line. Empty lines and comments are ignored. Anything else but a
// post-quantum key is an error, and then no key of text is added.
func (k *PublicKeys) AddLines(text []byte) (added int, err error) {
	if ContainsPrivateKey(text) {
		return 0, ErrPrivateKey
	}
	text = bytes.TrimPrefix(text, []byte("\ufeff"))
	var keys []publicKey
	for i, raw := range strings.Split(string(text), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' {
			continue
		}
		key, err := parse(line)
		if err != nil {
			return 0, fmt.Errorf("line %d: %w", i+1, err)
		}
		keys = append(keys, key)
	}
	for _, key := range keys {
		k.add(key)
	}
	return len(keys), nil
}

// AddPostQuantum adds one key.
func (k *PublicKeys) AddPostQuantum(publicKey string) error {
	key, err := newPublicKey(publicKey)
	if err != nil {
		return ErrNotPostQuantum
	}
	k.add(key)
	return nil
}

// SinglePostQuantum returns the only public key in text, which has one key per line. Empty lines and comments are
// ignored. Anything but exactly one post-quantum key is an error.
func SinglePostQuantum(text []byte) (string, error) {
	set := &PublicKeys{}
	if _, err := set.AddLines(text); err != nil {
		return "", err
	}
	switch {
	case set.Len() == 0:
		return "", ErrNotPostQuantum
	case set.Len() > 1:
		return "", errors.New("there is more than one public key")
	}
	return set.keys[0].text, nil
}

func (k *PublicKeys) add(key publicKey) {
	if k.seen[key.text] {
		return
	}
	if k.seen == nil {
		k.seen = map[string]bool{}
	}
	k.seen[key.text] = true
	k.keys = append(k.keys, key)
}

// newPublicKey reads the text of a post-quantum key. The age package checks it. Its errors quote the whole text, so callers
// must not repeat them.
func newPublicKey(text string) (publicKey, error) {
	parsed, err := age.ParseHybridRecipient(text)
	if err != nil {
		return publicKey{}, err
	}
	text = parsed.String()
	payload, err := keyPayload(text, TypePostQuantum, publicKeyBytes)
	if err != nil {
		return publicKey{}, err
	}
	key, err := kem().NewPublicKey(payload)
	if err != nil {
		return publicKey{}, err
	}
	return publicKey{key: key, text: text}, nil
}

// parse reads one post-quantum key.
func parse(line string) (publicKey, error) {
	if !strings.HasPrefix(line, TypePostQuantum) {
		if LooksLikeKey(line) {
			return publicKey{}, ErrOldType
		}
		return publicKey{}, errors.New("this is not a public key")
	}
	key, err := newPublicKey(line)
	if err != nil {
		return publicKey{}, errors.New("this post-quantum public key (age1pq1...) is incomplete or has a typing error")
	}
	return key, nil
}
