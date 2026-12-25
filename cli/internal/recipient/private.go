package recipient

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"golang.org/x/crypto/ssh"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

var (
	// ErrNoMatch indicates that none of the private keys can open the envelope.
	ErrNoMatch = errors.New("no private key matches")
	// ErrInvalidEnvelope indicates an envelope that is damaged or does not hold a master secret.
	ErrInvalidEnvelope = errors.New("the encrypted key of this secret is damaged or has an unknown format")
	// ErrWrongPassphrase indicates that a passphrase does not open its private key.
	ErrWrongPassphrase = errors.New("wrong passphrase")
)

// AskPassphrase returns the passphrase of a private key. It calls check to find out whether one is right, which
// fails with ErrWrongPassphrase if not.
type AskPassphrase func(check func(passphrase []byte) error) ([]byte, error)

// PrivateKeys holds the private keys from one file or variable. Wipe erases only a key that is protected with
// a passphrase. The age package gives no access to the others.
type PrivateKeys struct {
	identities []age.Identity
}

// Wipe erases what can be erased.
func (k *PrivateKeys) Wipe() {
	for _, identity := range k.identities {
		if locked, ok := identity.(*lockedKey); ok {
			crypto.Wipe(locked.pem)
		}
	}
	k.identities = nil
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

// NewTemporaryKey returns a new post-quantum key pair that exists only in memory. The age package gives no access to
// the private key, so Wipe can only drop it.
func NewTemporaryKey() (key *PrivateKeys, publicKey string, err error) {
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, "", errors.New("failed to generate a key pair")
	}
	return &PrivateKeys{identities: []age.Identity{identity}}, identity.Recipient().String(), nil
}

// PostQuantumPublicKey computes the public key of the only post-quantum private key in k. Other private keys are
// ignored.
func (k *PrivateKeys) PostQuantumPublicKey() (string, error) {
	found := ""
	for _, identity := range k.identities {
		hybrid, ok := identity.(*age.HybridIdentity)
		if !ok {
			continue
		}
		publicKey := hybrid.Recipient().String()
		if found != "" && found != publicKey {
			return "", errors.New("it has more than one post-quantum private key")
		}
		found = publicKey
	}
	if found == "" {
		return "", errors.New("it has no post-quantum private key (AGE-SECRET-KEY-PQ-1...)")
	}
	return found, nil
}

// ParsePrivateKeys reads an SSH private key, or age private keys with one per line. The caller can wipe data
// afterwards. sshPublicKey returns the content of the .pub file, or nil. Only keys in an old format need it,
// and only with a passphrase. ask is called if a key with a passphrase matches an envelope.
func ParsePrivateKeys(data []byte, sshPublicKey func() []byte, ask AskPassphrase) (*PrivateKeys, error) {
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\ufeff")))
	if len(data) == 0 {
		return nil, errors.New("it is empty")
	}
	if bytes.HasPrefix(data, []byte("-----BEGIN ")) {
		identity, err := parseSSH(data, sshPublicKey, ask)
		if err != nil {
			return nil, err
		}
		return &PrivateKeys{identities: []age.Identity{identity}}, nil
	}

	keys := &PrivateKeys{}
	for i, raw := range bytes.Split(data, []byte("\n")) {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		identity, err := parseAge(string(line))
		if err != nil {
			return nil, fmt.Errorf("line %d is not a supported private key", i+1)
		}
		keys.identities = append(keys.identities, identity)
	}
	if len(keys.identities) == 0 {
		return nil, errors.New("it has no private key")
	}
	return keys, nil
}

func parseAge(line string) (age.Identity, error) {
	if strings.HasPrefix(line, "AGE-SECRET-KEY-PQ-1") {
		return age.ParseHybridIdentity(line)
	}
	return age.ParseX25519Identity(line)
}

func parseSSH(pem []byte, sshPublicKey func() []byte, ask AskPassphrase) (age.Identity, error) {
	unsupported := errors.New("it is damaged or not a supported private key (supported SSH types: ssh-ed25519, ssh-rsa)")
	identity, err := agessh.ParseIdentity(pem)
	if err == nil {
		return identity, nil
	}
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		return nil, unsupported
	}
	publicKey := missing.PublicKey
	if publicKey == nil {
		if publicKey, _, _, _, err = ssh.ParseAuthorizedKey(sshPublicKey()); err != nil {
			return nil, errors.New("it has a passphrase and an old format, for which the matching .pub file is needed next to it")
		}
	}
	if _, err := agessh.NewEncryptedSSHIdentity(publicKey, pem, nil); err != nil {
		return nil, unsupported
	}
	return &lockedKey{publicKey: publicKey, pem: bytes.Clone(pem), ask: ask}, nil
}

// lockedKey is an SSH private key with a passphrase, which is asked for only if the key matches.
type lockedKey struct {
	publicKey ssh.PublicKey
	pem       []byte
	ask       AskPassphrase
}

func (k *lockedKey) check(passphrase []byte) error {
	if len(passphrase) == 0 {
		return ErrWrongPassphrase
	}
	if _, err := ssh.ParseRawPrivateKeyWithPassphrase(k.pem, passphrase); err != nil {
		return ErrWrongPassphrase
	}
	return nil
}

// Unwrap implements age.Identity.
func (k *lockedKey) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	var passphrase []byte
	var askErr error
	defer func() { crypto.Wipe(passphrase) }()
	identity, err := agessh.NewEncryptedSSHIdentity(k.publicKey, k.pem, func() ([]byte, error) {
		passphrase, askErr = k.ask(k.check)
		return passphrase, askErr
	})
	if err != nil {
		return nil, err
	}
	fileKey, err := identity.Unwrap(stanzas)
	if askErr != nil {
		// The age package keeps only the text of this error.
		return nil, &askError{askErr}
	}
	return fileKey, err
}

type askError struct{ error }

// OpenEnvelope returns the master secret in the envelope, which the caller must wipe. Keys with a passphrase
// are tried last. An error of AskPassphrase is returned as it is.
func OpenEnvelope(envelope []byte, keys []*PrivateKeys) ([]byte, error) {
	var ready, locked []age.Identity
	for _, k := range keys {
		for _, identity := range k.identities {
			if _, ok := identity.(*lockedKey); ok {
				locked = append(locked, identity)
			} else {
				ready = append(ready, identity)
			}
		}
	}
	identities := slices.Concat(ready, locked)
	if len(identities) == 0 {
		return nil, ErrNoMatch
	}
	r, err := age.Decrypt(bytes.NewReader(envelope), identities...)
	var noMatch *age.NoIdentityMatchError
	var asked *askError
	switch {
	case errors.As(err, &noMatch):
		return nil, ErrNoMatch
	case errors.As(err, &asked):
		return nil, asked.error
	case err != nil:
		return nil, ErrInvalidEnvelope
	}
	// One byte more than expected shows an envelope that is too long.
	master := make([]byte, crypto.MasterBytes+1)
	n, err := io.ReadFull(r, master)
	if n != crypto.MasterBytes || !errors.Is(err, io.ErrUnexpectedEOF) {
		crypto.Wipe(master)
		return nil, ErrInvalidEnvelope
	}
	return master[:n:n], nil
}
