// Package recipient encrypts the master secret of a secret for the public keys of its recipients, and decrypts
// it with one of their private keys. It uses the age file format (age-encryption.org/v1). Its errors never
// contain any part of a key.
package recipient

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	"filippo.io/age"
	"filippo.io/age/agessh"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

// The types of public keys, named after how they start.
const (
	TypePostQuantum = "age1pq1"
	TypeAge         = "age1"
	TypeSSHEd25519  = "ssh-ed25519"
	TypeSSHRSA      = "ssh-rsa"
)

var (
	// ErrPrivateKey indicates a private key where a public key belongs.
	ErrPrivateKey = errors.New("this is a private key, not a public key")
	// ErrMixed indicates post-quantum keys together with others, which would undo their protection.
	ErrMixed = errors.New("post-quantum public keys (age1pq1...) cannot be used together with other public keys")
	// ErrTooMany indicates that the encrypted master secret would exceed the limit of the servers.
	ErrTooMany = errors.New("there are too many public keys")
	// ErrNoKeys indicates that no usable public key was given.
	ErrNoKeys = errors.New("no supported public key was found")
	// ErrNotPostQuantum indicates something else where a post-quantum public key belongs.
	ErrNotPostQuantum = errors.New("this is not a complete post-quantum public key (age1pq1...)")
)

// PublicKeys is a set of public keys without duplicates.
type PublicKeys struct {
	recipients  []age.Recipient
	counts      map[string]int
	seen        map[string]bool
	postQuantum bool
	classic     bool
}

// Len returns the number of keys.
func (k *PublicKeys) Len() int { return len(k.recipients) }

// PostQuantum reports whether the set has a post-quantum key.
func (k *PublicKeys) PostQuantum() bool { return k.postQuantum }

// Counts returns the number of keys of each type.
func (k *PublicKeys) Counts() map[string]int { return k.counts }

// Summary returns the number of keys of each type for people.
func (k *PublicKeys) Summary() string {
	types := make([]string, 0, len(k.counts))
	for name, count := range k.counts {
		types = append(types, fmt.Sprintf("%s: %d", name, count))
	}
	sort.Strings(types)
	return fmt.Sprintf("%d (%s)", k.Len(), strings.Join(types, ", "))
}

// ContainsPrivateKey reports whether text has a private key in one of the usual formats.
func ContainsPrivateKey(text []byte) bool {
	upper := bytes.ToUpper(text)
	return bytes.Contains(upper, []byte("AGE-SECRET-KEY-")) || bytes.Contains(upper, []byte("PRIVATE KEY-----"))
}

// LooksLikeKey reports whether text starts like a public key: with "age1", or with the name of an SSH key type
// and a space.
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

// AddLines adds every supported key in text, which has one key per line. Empty lines and comments are ignored.
// SSH keys of other types are left out and counted in skipped. Anything else is an error.
func (k *PublicKeys) AddLines(text []byte) (added, skipped int, err error) {
	if ContainsPrivateKey(text) {
		return 0, 0, ErrPrivateKey
	}
	text = bytes.TrimPrefix(text, []byte("\ufeff"))
	for i, raw := range strings.Split(string(text), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' {
			continue
		}
		keyType, key, err := parse(line)
		if err != nil {
			return 0, 0, fmt.Errorf("line %d: %w", i+1, err)
		}
		if key == nil {
			skipped++
			k.classic = true // also a key that is left out shows that the others are not all post-quantum
		} else {
			k.add(keyType, key)
			added++
		}
		if k.postQuantum && k.classic {
			return 0, 0, ErrMixed
		}
	}
	return added, skipped, nil
}

// AddPostQuantum adds one key, which must be post-quantum.
func (k *PublicKeys) AddPostQuantum(publicKey string) error {
	key, err := age.ParseHybridRecipient(publicKey)
	if err != nil {
		return ErrNotPostQuantum
	}
	if k.classic {
		return ErrMixed
	}
	k.add(TypePostQuantum, key)
	return nil
}

// SinglePostQuantum returns the only public key in text, which has one key per line. Empty lines and comments are
// ignored. Anything but exactly one post-quantum key is an error.
func SinglePostQuantum(text []byte) (string, error) {
	set := &PublicKeys{}
	if _, _, err := set.AddLines(text); err != nil {
		return "", err
	}
	switch {
	case set.classic || set.Len() == 0:
		return "", ErrNotPostQuantum
	case set.Len() > 1:
		return "", errors.New("there is more than one public key")
	}
	return set.recipients[0].(fmt.Stringer).String(), nil
}

// AddGitHub adds every supported SSH key in the answer of GitHub and counts all others in skipped.
func (k *PublicKeys) AddGitHub(text []byte) (added, skipped int, err error) {
	if k.postQuantum {
		return 0, 0, ErrMixed
	}
	for _, raw := range strings.Split(string(text), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		keyType, key, err := parse(line)
		if err != nil || key == nil || (keyType != TypeSSHEd25519 && keyType != TypeSSHRSA) {
			skipped++
			continue
		}
		k.add(keyType, key)
		added++
	}
	return added, skipped, nil
}

func (k *PublicKeys) add(keyType string, key age.Recipient) {
	if keyType == TypePostQuantum {
		k.postQuantum = true
	} else {
		k.classic = true
	}
	// Every type prints its key in one canonical form, without a comment.
	id := key.(fmt.Stringer).String()
	if k.seen[id] {
		return
	}
	if k.seen == nil {
		k.seen, k.counts = map[string]bool{}, map[string]int{}
	}
	k.seen[id] = true
	k.counts[keyType]++
	k.recipients = append(k.recipients, key)
}

// parse returns a nil key for an SSH key of a type that is not supported. The errors of the age packages quote
// the whole line, so they are replaced.
func parse(line string) (keyType string, key age.Recipient, err error) {
	if strings.HasPrefix(line, TypePostQuantum) {
		r, err := age.ParseHybridRecipient(line)
		if err != nil {
			return "", nil, errors.New("this post-quantum public key (age1pq1...) is incomplete or has a typing error")
		}
		return TypePostQuantum, r, nil
	}
	if strings.HasPrefix(line, TypeAge) {
		//lint:ignore SA1019 recipients may have existing keys of this type
		r, err := age.ParseX25519Recipient(line)
		if err != nil {
			return "", nil, errors.New("this public key (age1...) is incomplete, has a typing error, or is of a type that is not supported")
		}
		return TypeAge, r, nil
	}
	name := strings.Fields(line)[0]
	switch {
	case name == TypeSSHEd25519 || name == TypeSSHRSA:
		//lint:ignore SA1019 recipients may have existing keys of this type
		r, err := agessh.ParseRecipient(line)
		if err != nil {
			return "", nil, fmt.Errorf("this %s public key is damaged, or an RSA key with less than 2048 bits", name)
		}
		// The key itself has the type that counts.
		if _, ok := r.(*agessh.RSARecipient); ok {
			return TypeSSHRSA, r, nil
		}
		return TypeSSHEd25519, r, nil
	case isSSHType(name):
		return name, nil, nil
	}
	return "", nil, errors.New("this is not a public key")
}

// NewEnvelope creates a random master secret and encrypts it for all keys. The envelope is a binary age file
// that contains only the 32 bytes of the master secret. The caller must wipe master.
func (k *PublicKeys) NewEnvelope() (master, envelope []byte, err error) {
	if k.Len() == 0 {
		return nil, nil, ErrNoKeys
	}
	if k.postQuantum && k.classic {
		return nil, nil, ErrMixed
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
