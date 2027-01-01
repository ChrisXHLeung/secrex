// Package argon hashes passwords with Argon2id. Each hash takes 64 MiB, so callers must limit how many run at once.
// That memory is free for the next hash when Hash and Verify return, and goes back to the system when no more follow.
package argon

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	memory    = 65536
	passes    = 3
	threads   = 1
	saltBytes = 16
	hashBytes = 32
)

var prefix = fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$", argon2.Version, memory, passes, threads)

var encoding = base64.RawStdEncoding.Strict()

func key(password string, salt []byte) []byte {
	hashing.begin()
	defer hashing.end()
	result := argon2.IDKey([]byte(password), salt, passes, memory, threads, hashBytes)
	// The caller still has its slot. Left to itself, Go lets the memory of earlier hashes pile up to as much again as all
	// running ones use, which is too much for a container with 512 MiB. Next to a hash this takes little time.
	runtime.GC()
	return result
}

// Hash returns the hash in the PHC string format.
func Hash(password string) string {
	salt := make([]byte, saltBytes)
	rand.Read(salt)
	return prefix + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(key(password, salt))
}

// Verify accepts only hashes of Hash.
func Verify(hash, password string) bool {
	rest, ok := strings.CutPrefix(hash, prefix)
	if !ok {
		return false
	}
	first, second, _ := strings.Cut(rest, "$")
	salt, err := encoding.DecodeString(first)
	if err != nil || len(salt) != saltBytes {
		return false
	}
	expected, err := encoding.DecodeString(second)
	if err != nil || len(expected) != hashBytes {
		return false
	}
	return subtle.ConstantTimeCompare(key(password, salt), expected) == 1
}
