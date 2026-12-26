package protocol

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	// MaxDeliveryMessageBytes is how much text is read for a message, before NormalizeDeliveryMessage.
	MaxDeliveryMessageBytes = 1024
	// MaxDeliveryMessageChars is how many Unicode code points a message can have, after NormalizeDeliveryMessage.
	MaxDeliveryMessageChars = 140

	// SubmitKeyAccepted is the complete body of HTTP 202 from POST /api/secrex/public-keys/submit. It is always the
	// same, so it says nothing about the address in SubmitKeyRequest.To.
	SubmitKeyAccepted = `{"status":"accepted"}`
)

var (
	// ErrMessageNotUTF8 indicates a message that is not valid UTF-8.
	ErrMessageNotUTF8 = errors.New("the message is not valid UTF-8 text")
	// ErrMessageTooLong indicates a message with more than MaxDeliveryMessageChars.
	ErrMessageTooLong = errors.New("the message can have at most 140 characters")
)

// SubmitKeyRequest is the JSON request body for POST /api/secrex/public-keys/submit. Both addresses have the form of
// NormalizeEmail.
type SubmitKeyRequest struct {
	// To is the address of the account that gets the public key.
	To string `json:"to"`
	// From is the address that the sender of the request claims to have. Nobody has checked it.
	From      string `json:"from"`
	PublicKey string `json:"publicKey"`
	// Message has the form of NormalizeDeliveryMessage. It is absent if there is none.
	Message string `json:"message,omitempty"`
}

// NormalizeDeliveryMessage returns the message in the only form that the server accepts. The steps are, in this order:
//  1. Text that is not valid UTF-8 is an error.
//  2. CR LF becomes one space. Every other tab, LF, CR, U+0085, U+2028, and U+2029 becomes a space.
//  3. All other control characters (U+0000 to U+001F and U+007F to U+009F), the characters that change the direction of
//     text (U+061C, U+200E, U+200F, U+202A to U+202E, and U+2066 to U+2069), and U+FEFF are removed. Joiners and
//     variation selectors belong to normal text and stay.
//  4. White space (Unicode White_Space) is removed at both ends.
//  5. More than MaxDeliveryMessageChars code points are an error.
//
// An empty result means that there is no message. No error repeats the text.
func NormalizeDeliveryMessage(raw []byte) (string, error) {
	if !utf8.Valid(raw) {
		return "", ErrMessageNotUTF8
	}
	message := strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\t', r == '\n', r == '\r', r == 0x85, r == 0x2028, r == 0x2029:
			return ' '
		case r < 0x20, r >= 0x7f && r <= 0x9f,
			r == 0x61c, r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069,
			r == 0xfeff:
			return -1
		}
		return r
	}, strings.ReplaceAll(string(raw), "\r\n", "\n")))
	if utf8.RuneCountInString(message) > MaxDeliveryMessageChars {
		return "", ErrMessageTooLong
	}
	return message, nil
}
