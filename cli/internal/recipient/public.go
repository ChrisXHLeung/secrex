// Package recipient encrypts the master secret of a secret for the post-quantum public keys of its recipients, and
// decrypts it with one of their private keys, which can also be of the older types. It uses the age file format
// (age-encryption.org/v1). Its errors never contain any part of a key.
package recipient

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

// TypePostQuantum is the only type of public keys that a secret can be encrypted for, named after how the keys start.
const TypePostQuantum = "age1pq1"

var (
	// ErrPrivateKey indicates a private key where a public key belongs.
	ErrPrivateKey = errors.New("this is a private key, not a public key")
	// ErrOldType indicates a public key without protection against quantum computers.
	ErrOldType = errors.New("only post-quantum public keys (age1pq1...) are accepted; age1... and SSH keys are not")
	// ErrTooMany indicates that the encrypted master secret would exceed the limit of the servers.
	ErrTooMany = errors.New("there are too many public keys")
	// ErrNoKeys indicates that no usable public key was given.
	ErrNoKeys = errors.New("no public key was found")
	// ErrNotPostQuantum indicates something else where a post-quantum public key belongs.
	ErrNotPostQuantum = errors.New("this is not a complete post-quantum public key (age1pq1...)")
)

// PublicKeys is a set of post-quantum public keys without duplicates.
type PublicKeys struct {
	recipients []age.Recipient
	seen       map[string]bool
}

// Len returns the number of keys.
func (k *PublicKeys) Len() int { return len(k.recipients) }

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
	var keys []*age.HybridRecipient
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
	key, err := age.ParseHybridRecipient(publicKey)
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
	return set.recipients[0].(fmt.Stringer).String(), nil
}

func (k *PublicKeys) add(key *age.HybridRecipient) {
	id := key.String()
	if k.seen[id] {
		return
	}
	if k.seen == nil {
		k.seen = map[string]bool{}
	}
	k.seen[id] = true
	k.recipients = append(k.recipients, key)
}

// parse reads one post-quantum key. The errors of the age package quote the whole line, so they are replaced.
func parse(line string) (*age.HybridRecipient, error) {
	if !strings.HasPrefix(line, TypePostQuantum) {
		if LooksLikeKey(line) {
			return nil, ErrOldType
		}
		return nil, errors.New("this is not a public key")
	}
	key, err := age.ParseHybridRecipient(line)
	if err != nil {
		return nil, errors.New("this post-quantum public key (age1pq1...) is incomplete or has a typing error")
	}
	return key, nil
}

// NewEnvelope creates a random master secret and encrypts it for all keys. The envelope is a binary age file
// that contains only the 32 bytes of the master secret. The caller must wipe master.
func (k *PublicKeys) NewEnvelope() (master, envelope []byte, err error) {
	if k.Len() == 0 {
		return nil, nil, ErrNoKeys
	}
	if master, err = crypto.NewMaster(); err != nil {
		return nil, nil, err
	}
	envelope, err = seal(master, k.recipients)
	if err == nil && len(envelope) > crypto.MaxRecipientEnvelopeBytes {
		err = ErrTooMany
	}
	if err != nil {
		crypto.Wipe(master)
		return nil, nil, err
	}
	return master, envelope, nil
}

func seal(master []byte, recipients []age.Recipient) ([]byte, error) {
	failed := errors.New("failed to encrypt for the public keys")
	var out bytes.Buffer
	w, err := age.Encrypt(&out, recipients...)
	if err != nil {
		return nil, failed
	}
	if _, err := w.Write(master); err != nil {
		return nil, failed
	}
	if err := w.Close(); err != nil {
		return nil, failed
	}
	return out.Bytes(), nil
}
