package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
)

const (
	hkdfHashLen = sha256.Size
	hkdfMaxLen  = 255 * hkdfHashLen
)

// HKDFExtractSHA256 implements RFC 5869 Section 2.2 HKDF-Extract using SHA-256.
// If salt is empty, a string of HashLen (32) zero bytes is used.
func HKDFExtractSHA256(salt, ikm []byte) []byte {
	if len(salt) == 0 {
		salt = make([]byte, hkdfHashLen)
	}
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

// HKDFExpandSHA256 implements RFC 5869 Section 2.3 HKDF-Expand using SHA-256.
func HKDFExpandSHA256(prk, info []byte, length int) ([]byte, error) {
	if len(prk) < hkdfHashLen {
		return nil, errors.New("hkdf: pseudorandom key is too short")
	}
	if length < 0 || length > hkdfMaxLen {
		return nil, errors.New("hkdf: invalid output length")
	}
	if length == 0 {
		return []byte{}, nil
	}

	n := (length + hkdfHashLen - 1) / hkdfHashLen
	out := make([]byte, 0, n*hkdfHashLen)
	var prev []byte
	var counter [1]byte

	for i := 1; i <= n; i++ {
		mac := hmac.New(sha256.New, prk)
		if len(prev) > 0 {
			mac.Write(prev)
		}
		if len(info) > 0 {
			mac.Write(info)
		}
		counter[0] = byte(i)
		mac.Write(counter[:])
		prev = mac.Sum(nil)
		out = append(out, prev...)
	}

	Wipe(prev)
	result := make([]byte, length)
	copy(result, out[:length])
	Wipe(out)
	return result, nil
}

// HKDFSHA256 derives length bytes from ikm, salt, and info using RFC 5869 HKDF-SHA-256.
func HKDFSHA256(ikm, salt, info []byte, length int) ([]byte, error) {
	prk := HKDFExtractSHA256(salt, ikm)
	defer Wipe(prk)
	return HKDFExpandSHA256(prk, info, length)
}
