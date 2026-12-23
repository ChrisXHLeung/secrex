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
	masterBytes      = 32
	argon2Memory     = 64 * 1024 // KiB
	argon2Time       = 3
	argon2Threads    = 4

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
	master := argon2.IDKey(key, salt[:masterSaltBytes], argon2Time, argon2Memory, argon2Threads, masterBytes)
	defer Wipe(master)

	claim := deriveLabeled(master, labelClaim)
	defer Wipe(claim)
	return SecretKeys{Claim: EncodeBase64URL(claim), wrapKey: deriveLabeled(master, labelWrap)}, nil
}

func deriveLabeled(secret []byte, label string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(label))
	return mac.Sum(nil)
}
