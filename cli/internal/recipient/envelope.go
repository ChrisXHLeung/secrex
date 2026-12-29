package recipient

import (
	"bytes"
	"errors"

	"filippo.io/hpke"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

// An envelope starts with a header: the magic bytes, and the number of entries in one byte. Each entry is the master
// secret encrypted for one public key with HPKE (RFC 9180, base mode): the encapsulated key and then the ciphertext. Both
// have a fixed size, so the number of entries gives the only valid length.
const (
	envelopeMagic = "SXPQ256\x01"
	envelopeInfo  = "secrex/recipient-envelope/pq256/v1"
	headerBytes   = len(envelopeMagic) + 1

	encapsulatedBytes = 1120
	sealedBytes       = crypto.MasterBytes + crypto.GCMTagBytes
	entryBytes        = encapsulatedBytes + sealedBytes

	publicKeyBytes  = 1216
	privateKeyBytes = 32

	// MaxKeys is how many public keys one secret can have.
	MaxKeys = 28
)

// This does not compile if a full envelope is larger than the limit for reading one.
var _ [crypto.MaxRecipientEnvelopeBytes - (headerBytes + MaxKeys*entryBytes)]struct{}

// oldEnvelope is how the envelopes of older versions start.
const oldEnvelope = "age-encryption.org/v1"

var (
	// ErrNoMatch indicates that none of the private keys can open the envelope.
	ErrNoMatch = errors.New("no private key matches")
	// ErrInvalidEnvelope indicates an envelope that is damaged or does not hold a master secret.
	ErrInvalidEnvelope = errors.New("the encrypted key of this secret is damaged or has an unknown format")
	// ErrOldEnvelope indicates an envelope of an older version.
	ErrOldEnvelope = errors.New("this secret has the old format of public key encryption; open it with an older version of the Secrex CLI, " +
		"or ask the sender to send it again")

	errSeal = errors.New("failed to encrypt for the public keys")
)

func kem() hpke.KEM { return hpke.MLKEM768X25519() }

// NewEnvelope creates a random master secret and encrypts it for all keys. The caller must wipe master.
func (k *PublicKeys) NewEnvelope() (master, envelope []byte, err error) {
	switch {
	case k.Len() == 0:
		return nil, nil, ErrNoKeys
	case k.Len() > MaxKeys:
		return nil, nil, ErrTooMany
	}
	if master, err = crypto.NewMaster(); err != nil {
		return nil, nil, err
	}
	if envelope, err = seal(master, k.keys); err != nil {
		crypto.Wipe(master)
		return nil, nil, err
	}
	return master, envelope, nil
}

// seal makes a new HPKE context for every key and encrypts only once with it.
func seal(master []byte, keys []publicKey) ([]byte, error) {
	if len(master) != crypto.MasterBytes || len(keys) < 1 || len(keys) > MaxKeys {
		return nil, errSeal
	}
	envelope := make([]byte, 0, headerBytes+len(keys)*entryBytes)
	envelope = append(envelope, envelopeMagic...)
	envelope = append(envelope, byte(len(keys)))
	header := bytes.Clone(envelope)
	for _, key := range keys {
		encapsulated, sender, err := hpke.NewSender(key.key, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte(envelopeInfo))
		if err != nil || len(encapsulated) != encapsulatedBytes {
			return nil, errSeal
		}
		ciphertext, err := sender.Seal(header, master)
		if err != nil || len(ciphertext) != sealedBytes {
			return nil, errSeal
		}
		envelope = append(append(envelope, encapsulated...), ciphertext...)
	}
	return envelope, nil
}

// checkEnvelope checks the form of an envelope without any key. Afterwards, the header and the length are valid.
func checkEnvelope(envelope []byte) error {
	if bytes.HasPrefix(envelope, []byte(oldEnvelope)) {
		return ErrOldEnvelope
	}
	if len(envelope) < headerBytes || !bytes.HasPrefix(envelope, []byte(envelopeMagic)) {
		return ErrInvalidEnvelope
	}
	count := int(envelope[headerBytes-1])
	if count < 1 || count > MaxKeys || len(envelope) != headerBytes+count*entryBytes {
		return ErrInvalidEnvelope
	}
	return nil
}

// OpenEnvelope returns the master secret in the envelope, which the caller must wipe. A private key that does not belong to
// an entry gives no error until the ciphertext is opened, so every key is tried with every entry. The error is ErrNoMatch
// only for an envelope with a valid form.
func OpenEnvelope(envelope []byte, keys []*PrivateKeys) ([]byte, error) {
	if err := checkEnvelope(envelope); err != nil {
		return nil, err
	}
	header, entries := envelope[:headerBytes], envelope[headerBytes:]
	for ; len(entries) > 0; entries = entries[entryBytes:] {
		encapsulated, ciphertext := entries[:encapsulatedBytes], entries[encapsulatedBytes:entryBytes]
		for _, k := range keys {
			for _, key := range k.keys {
				receiver, err := hpke.NewRecipient(encapsulated, key.key, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte(envelopeInfo))
				if err != nil {
					continue
				}
				master, err := receiver.Open(header, ciphertext)
				if err != nil {
					continue
				}
				if len(master) != crypto.MasterBytes {
					crypto.Wipe(master)
					return nil, ErrInvalidEnvelope
				}
				return master, nil
			}
		}
	}
	return nil, ErrNoMatch
}
