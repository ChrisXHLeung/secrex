// Package js has the parts of JavaScript that decide what this server accepts and answers: how it reads numbers and escapes,
// and how it reads and writes JSON. The Node.js server had these rules, and its clients rely on them.
//
// A string here is UTF-8. Half of a surrogate pair, which JSON can contain, is kept as the three bytes it would have in
// UTF-8, which makes the string invalid.
package js

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

func encodeSurrogate(out []byte, unit rune) []byte {
	return append(out, 0xED, byte(0x80|unit>>6&0x3F), byte(0x80|unit&0x3F))
}

// Whether trim() removes the character.
func isSpace(char rune) bool {
	switch char {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return 0x2000 <= char && char <= 0x200A
}

var (
	decimal = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)
	radix   = regexp.MustCompile(`^0(?:[xX][0-9a-fA-F]+|[oO][0-7]+|[bB][01]+)$`)
)

// Number is Number(s).
func Number(s string) float64 {
	s = strings.TrimFunc(s, isSpace)
	switch {
	case s == "":
		return 0
	case s == "Infinity" || s == "+Infinity":
		return math.Inf(1)
	case s == "-Infinity":
		return math.Inf(-1)
	case radix.MatchString(s):
		// Base 0 would also allow "_".
		whole, _ := new(big.Int).SetString(strings.ToLower(s), 0)
		value, _ := new(big.Float).SetInt(whole).Float64()
		return value
	case decimal.MatchString(s):
		// Out of range is infinite, as in JavaScript.
		value, _ := strconv.ParseFloat(s, 64)
		return value
	}
	return math.NaN()
}

// SafeInteger returns the value if Number.isSafeInteger() accepts it.
func SafeInteger(value float64) (int64, bool) {
	if value != math.Trunc(value) || math.Abs(value) > 1<<53-1 {
		return 0, false
	}
	return int64(value), true
}

func hexValue(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0')
	case 'a' <= c && c <= 'f':
		return int(c-'a') + 10
	case 'A' <= c && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// escaped returns the byte of the escape that s starts with.
func escaped(s string) (byte, bool) {
	if len(s) < 3 || s[0] != '%' {
		return 0, false
	}
	high, low := hexValue(s[1]), hexValue(s[2])
	return byte(high<<4 | low), high >= 0 && low >= 0
}

// DecodeURIComponent returns false where decodeURIComponent() throws.
func DecodeURIComponent(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, true
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] != '%' {
			out = append(out, s[i])
			i++
			continue
		}
		first, ok := escaped(s[i:])
		if !ok {
			return "", false
		}
		i += 3
		start := len(out)
		out = append(out, first)
		if first < utf8.RuneSelf {
			continue
		}
		// All bytes of one character have to be escaped.
		for !utf8.FullRune(out[start:]) {
			following, ok := escaped(s[i:])
			if !ok {
				return "", false
			}
			out = append(out, following)
			i += 3
		}
		if char, size := utf8.DecodeRune(out[start:]); char == utf8.RuneError && size <= 1 {
			return "", false
		}
	}
	return string(out), true
}
