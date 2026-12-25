package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"

	"golang.org/x/crypto/argon2"
)

// Every sender and recipient must derive the same values, so none of these may change.
const (
	masterSaltPrefix = "secrex-master-v2:"
	masterSaltBytes  = 16
	// MasterBytes is the size of the master secret.
	MasterBytes   = 32
	argon2Memory  = 64 * 1024 // KiB
	argon2Time    = 3
	argon2Threads = 4

	labelClaim = "secrex-v2-claim"
	labelWrap  = "secrex-v2-wrap"

	// labelAttachment derives the key of an attachment from the data encryption key.
	labelAttachment = "secrex-v3-attachment"
)

// SecretKeys holds what is derived from the ID of a secret and its extraction key.
type SecretKeys struct {
	// Claim proves to the server that its owner may fetch the secret.
	Claim string
	// wrapKey encrypts the data encryption key and never leaves this computer.
	wrapKey []byte
}

// Wipe erases the wrapping key.
func (k *SecretKeys) Wipe() {
	Wipe(k.wrapKey)
	k.wrapKey = nil
}

// DeriveSecretKeys derives the claim and the wrapping key. The ID is part of the salt, so that the same
// extraction key gives unrelated values for every secret. It is slow on purpose.
func DeriveSecretKeys(id string, key []byte) (SecretKeys, error) {
	if !IsValidID(id) {
		return SecretKeys{}, fmt.Errorf("%w: invalid secret id", ErrInvalidInput)
	}
	if len(key) == 0 {
		return SecretKeys{}, fmt.Errorf("%w: the extraction key is empty", ErrInvalidInput)
	}
	salt := sha256.Sum256([]byte(masterSaltPrefix + id))
	master := argon2.IDKey(key, salt[:masterSaltBytes], argon2Time, argon2Memory, argon2Threads, MasterBytes)
	defer Wipe(master)
	return keysFromMaster(master), nil
}

// NewMaster returns the random master secret of a new secret for recipient keys.
func NewMaster() ([]byte, error) {
	return randomBytes(MasterBytes)
}

// DeriveMasterKeys derives the claim and the wrapping key from the master secret that recipient keys protect.
// It takes the place of the one that DeriveSecretKeys computes from an extraction key.
func DeriveMasterKeys(master []byte) (SecretKeys, error) {
	if len(master) != MasterBytes {
		return SecretKeys{}, fmt.Errorf("%w: invalid master secret", ErrInvalidInput)
	}
	return keysFromMaster(master), nil
}

func keysFromMaster(master []byte) SecretKeys {
	claim := deriveLabeled(master, labelClaim)
	defer Wipe(claim)
	return SecretKeys{Claim: EncodeBase64URL(claim), wrapKey: deriveLabeled(master, labelWrap)}
}

func deriveLabeled(secret []byte, label string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(label))
	return mac.Sum(nil)
}
