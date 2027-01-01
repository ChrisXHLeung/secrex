// Package agekey checks post-quantum public keys in the format of age v1.4.0: Bech32 with the prefix "age1pq",
// but without the length limit of 90 characters. The payload is an ML-KEM-768 encapsulation key and an X25519 public key.
package agekey

import "strings"

const (
	prefix           = "age1pq"
	start            = prefix + "1"
	letters          = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	coefficientBytes = 1152
	keyBytes         = 1184 + 32
	checksumChars    = 6
	// 7 + 1946 + 6 = 1959
	keyChars = len(start) + (keyBytes*8+4)/5 + checksumChars
	// Of ML-KEM.
	modulus = 3329
)

var generators = [...]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}

var prefixValues = func() []byte {
	var high, low []byte
	for i := range len(prefix) {
		high = append(high, prefix[i]>>5)
		low = append(low, prefix[i]&31)
	}
	return append(append(high, 0), low...)
}()

func checksum(parts ...[]byte) uint32 {
	sum := uint32(1)
	for _, part := range parts {
		for _, value := range part {
			top := sum >> 25
			sum = (sum&0x1ffffff)<<5 ^ uint32(value)
			for i, generator := range generators {
				if top>>i&1 == 1 {
					sum ^= generator
				}
			}
		}
	}
	return sum
}

// Makes bytes of numbers with 5 bits. What is left at the end is returned, with the number of its bits.
func toBytes(values []byte) (out []byte, buffer, bits int) {
	for _, value := range values {
		buffer = buffer<<5 | int(value)
		bits += 5
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(buffer>>bits))
			buffer &= 1<<bits - 1
		}
	}
	return out, buffer, bits
}

// Valid reports whether the text is such a public key.
func Valid(key string) bool {
	if len(key) != keyChars || !strings.HasPrefix(key, start) {
		return false
	}
	values := make([]byte, 0, keyChars)
	for i := len(start); i < len(key); i++ {
		value := strings.IndexByte(letters, key[i])
		if value < 0 {
			return false
		}
		values = append(values, byte(value))
	}
	if checksum(prefixValues, values) != 1 {
		return false
	}
	payload, buffer, bits := toBytes(values[:len(values)-checksumChars])
	// The padding at the end must be short and zero.
	if bits >= 5 || buffer != 0 || len(payload) != keyBytes {
		return false
	}
	// Every 3 bytes hold two numbers of 12 bits, which must be below the modulus (FIPS 203, section 7.2).
	for i := 0; i < coefficientBytes; i += 3 {
		first := int(payload[i]) | int(payload[i+1]&15)<<8
		second := int(payload[i+1]>>4) | int(payload[i+2])<<4
		if first >= modulus || second >= modulus {
			return false
		}
	}
	return true
}
