package crypto

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Protocol and size constants matching Secrex_server (server/src/secrex.js) and secrex-v1 wire format.
const (
	ProtocolVersion = "secrex-v1"

	IDBytes            = 16
	PasswordBytes      = 32
	DEKBytes           = 32
	SessionBytes       = 32
	RevokeSecretBytes  = 32
	RevokeVerifierSize = 32
	NonceBytes         = 12
	GCMTagBytes        = 16
	WrappedBytes       = DEKBytes + GCMTagBytes

	MinCiphertextBodyBytes = GCMTagBytes + 1
	// MaxCiphertextBodyBytes limits the body of a new secret, which holds only title and text.
	MaxCiphertextBodyBytes = 65536
	// maxReceivedBodyBytes also covers secrets of older versions, which have their attachments in the body.
	maxReceivedBodyBytes = 3300000
	// MaxAttachmentBytes limits the tar.gz of an attachment.
	MaxAttachmentBytes = 5242880
	// maxAttachmentCiphertextBytes is the limit of the servers.
	maxAttachmentCiphertextBytes = 5500000
	// MaxRecipientEnvelopeBytes limits the master secret encrypted for the recipient's keys. See recipient.NewEnvelope.
	MaxRecipientEnvelopeBytes = 32768

	MaxTextBytes               = 12000
	MaxTitleChars              = 120
	MaxTitleBytes              = 480
	MaxFiles                   = 3
	MaxFileBytes               = 1024 * 1024
	MaxUncompressedBundleBytes = MaxFiles*MaxFileBytes + MaxTextBytes + MaxTitleBytes + 8192

	BundleVersionV1 = 0x01
	BundleVersionV2 = 0x02
	BundleVersionV3 = 0x03
	BundleFlagGzip  = 0x01

	// A v3 bundle starts with the 8 bytes of its magic header, the lengths of title (2 bytes), text (4), and
	// tar.gz (4), and the SHA-256 of the tar.gz.
	headerBytesV3 = 8 + 2 + 4 + 4 + sha256.Size

	maxFilenameChars = 180
	maxFilenameBytes = 255
	fallbackFilename = "secret-file"

	// Protocol v1 domain-separation prefix kept identical to Secrex_server for wire compatibility.
	revokeHashPrefix = "scaletag:secrex:revoke:v1:"
)

var bundleMagicHeaderV2 = [8]byte{
	0x00, 0x53, 0x58, 0x46,
	BundleVersionV2, BundleFlagGzip,
	0xff, 0xfe,
}

var bundleMagicHeaderV3 = [8]byte{
	0x00, 0x53, 0x58, 0x46,
	BundleVersionV3, 0x00,
	0xff, 0xfe,
}

var (
	// ErrInvalidEncoding indicates malformed or non-canonical base64url input.
	ErrInvalidEncoding = errors.New("invalid base64url encoding")
	// ErrAuthFailed indicates AEAD decryption or key-unwrapping authentication failure.
	ErrAuthFailed = errors.New("authenticated decryption failed")
	// ErrInvalidBundle indicates a malformed, oversized, or unsupported decrypted bundle.
	ErrInvalidBundle = errors.New("invalid secrex bundle")
	// ErrInvalidInput indicates invalid plaintext, title, or attachment input before encryption.
	ErrInvalidInput = errors.New("invalid secrex input")
	// ErrAttachment indicates that the server did not return the attachment that the sender encrypted.
	ErrAttachment = errors.New("damaged attachment")
)

// EncryptedPayload is the wire envelope transmitted to and from the server APIs.
type EncryptedPayload struct {
	ID        string `json:"id"`
	Claim     string `json:"claim,omitempty"`
	Body      string `json:"body"`
	BodyNonce string `json:"bodyNonce"`
	Wrapped   string `json:"wrapped"`
	WrapNonce string `json:"wrapNonce"`
	// Attachment and AttachmentNonce are either both set or both empty.
	Attachment      string `json:"attachment,omitempty"`
	AttachmentNonce string `json:"attachmentNonce,omitempty"`
}

// SealedSecret holds the generated secret ID and wire payload. Password is the random extraction key, and
// empty if the sender provided one or used recipient keys.
type SealedSecret struct {
	ID       string
	Password string
	Payload  EncryptedPayload
}

// RevokeCredentials holds the private revoke code (<id>.<secret>) and its SHA-256 verifier.
type RevokeCredentials struct {
	Code     string
	Secret   string
	Verifier string
}

// BundleInput is the plaintext of a new secret. Archive is the tar.gz of the attachment, or nil.
type BundleInput struct {
	Title   string
	Text    string
	Archive []byte
}

// BundleFile represents a decrypted attachment file of an older secret.
// RawName is the exact name from the decrypted bundle header; Name is the display-sanitized name.
type BundleFile struct {
	RawName string
	Name    string
	Type    string
	Size    int
	Bytes   []byte
}

// DecryptedBundle is the result of decrypting a legacy, v1, v2, or v3 Secrex secret.
type DecryptedBundle struct {
	Title string
	Text  string
	// Files are the attachments of a v1 or v2 bundle.
	Files []BundleFile
	// Archive is the tar.gz attached to a v3 bundle. It is exactly what the sender encrypted.
	Archive []byte
	// AttachmentErr is set, and Archive is nil, if title and text are intact but the attachment is not.
	AttachmentErr error
}

// Wipe zeroes all decrypted attachment buffers in the bundle.
func (b *DecryptedBundle) Wipe() {
	if b == nil {
		return
	}
	Wipe(b.Archive)
	b.Archive = nil
	for i := range b.Files {
		Wipe(b.Files[i].Bytes)
		b.Files[i].Bytes = nil
	}
}

// Wipe zeroes the contents of b in place.
func Wipe(b []byte) {
	clear(b)
}

// EncodeBase64URL encodes bytes using unpadded RFC 4648 base64url.
func EncodeBase64URL(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeBase64URL strictly decodes a canonical unpadded base64url string.
func DecodeBase64URL(value string) ([]byte, error) {
	if len(value) == 0 || len(value)%4 == 1 {
		return nil, ErrInvalidEncoding
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		isAlphaNum := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return nil, ErrInvalidEncoding
		}
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return nil, ErrInvalidEncoding
	}
	if base64.RawURLEncoding.EncodeToString(decoded) != value {
		Wipe(decoded)
		return nil, ErrInvalidEncoding
	}
	return decoded, nil
}

// DecodeBase64URLExact decodes a canonical base64url string and verifies its exact byte length.
func DecodeBase64URLExact(value string, expectedLen int) ([]byte, error) {
	b, err := DecodeBase64URL(value)
	if err != nil {
		return nil, err
	}
	if len(b) != expectedLen {
		Wipe(b)
		return nil, ErrInvalidEncoding
	}
	return b, nil
}

// DecodeBase64URLRange decodes a canonical base64url string and verifies minLen <= len <= maxLen.
func DecodeBase64URLRange(value string, minLen, maxLen int) ([]byte, error) {
	maxEncodedLen := (maxLen*4 + 2) / 3
	if len(value) > maxEncodedLen {
		return nil, ErrInvalidEncoding
	}
	b, err := DecodeBase64URL(value)
	if err != nil {
		return nil, err
	}
	if len(b) < minLen || len(b) > maxLen {
		Wipe(b)
		return nil, ErrInvalidEncoding
	}
	return b, nil
}

// IsValidID reports whether id is a canonical 16-byte base64url Secrex ID.
func IsValidID(id string) bool {
	b, err := DecodeBase64URLExact(id, IDBytes)
	if err != nil {
		return false
	}
	Wipe(b)
	return true
}

// IsValidPassword reports whether password has the form of a random extraction key, a canonical 32-byte
// base64url value.
func IsValidPassword(password string) bool {
	b, err := DecodeBase64URLExact(password, PasswordBytes)
	if err != nil {
		return false
	}
	Wipe(b)
	return true
}

// IsValidToken32 reports whether token is a canonical 32-byte base64url value.
func IsValidToken32(token string) bool {
	return IsValidPassword(token)
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		Wipe(b)
		return nil, fmt.Errorf("crypto/rand failed: %w", err)
	}
	return b, nil
}

// generateID returns a random secret ID that does not start with "-", so that no command takes it for a flag.
func generateID() (string, error) {
	for {
		b, err := randomBytes(IDBytes)
		if err != nil {
			return "", err
		}
		if id := EncodeBase64URL(b); id[0] != '-' {
			return id, nil
		}
	}
}

// GenerateSessionToken generates a random 32-byte base64url session token.
func GenerateSessionToken() (string, error) {
	b, err := randomBytes(SessionBytes)
	if err != nil {
		return "", err
	}
	defer Wipe(b)
	return EncodeBase64URL(b), nil
}

// GenerateRevokeCredentials generates an independent sender revoke code and SHA-256 verifier for id.
func GenerateRevokeCredentials(id string) (RevokeCredentials, error) {
	if !IsValidID(id) {
		return RevokeCredentials{}, fmt.Errorf("%w: invalid secret id", ErrInvalidInput)
	}
	secretBytes, err := randomBytes(RevokeSecretBytes)
	if err != nil {
		return RevokeCredentials{}, err
	}
	defer Wipe(secretBytes)

	secret := EncodeBase64URL(secretBytes)
	verifier := ComputeRevokeVerifier(id, secret)
	return RevokeCredentials{
		Code:     id + "." + secret,
		Secret:   secret,
		Verifier: verifier,
	}, nil
}

// ComputeRevokeVerifier computes the base64url SHA-256 verifier matching server/src/secrex-store.js.
func ComputeRevokeVerifier(id, secret string) string {
	h := sha256.New()
	h.Write([]byte(revokeHashPrefix))
	h.Write([]byte(id))
	h.Write([]byte(":"))
	h.Write([]byte(secret))
	sum := h.Sum(nil)
	defer Wipe(sum)
	return EncodeBase64URL(sum)
}

// envelopeLabel names the hash of the recipient envelope in the AAD.
const envelopeLabel = "recipient-envelope-sha256"

// BuildAAD constructs the length-prefixed big-endian AAD binding protocol version, secret ID, and purpose. For a secret
// with a recipient envelope, it also binds the SHA-256 of the bytes of the envelope. envelope is nil for a secret with a
// password or preset key.
func BuildAAD(id, purpose string, envelope []byte) []byte {
	parts := [][]byte{
		[]byte(ProtocolVersion),
		[]byte(id),
		[]byte(purpose),
	}
	if envelope != nil {
		sum := sha256.Sum256(envelope)
		parts = append(parts, []byte(envelopeLabel), sum[:])
	}
	total := 0
	for _, p := range parts {
		total += 4 + len(p)
	}
	aad := make([]byte, total)
	offset := 0
	for _, p := range parts {
		binary.BigEndian.PutUint32(aad[offset:offset+4], uint32(len(p)))
		offset += 4
		copy(aad[offset:], p)
		offset += len(p)
	}
	return aad
}

func aesGCMEncrypt(key, nonce, plaintext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(nil, nonce, plaintext, aad), nil
}

func aesGCMDecrypt(key, nonce, ciphertext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrAuthFailed
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrAuthFailed
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrAuthFailed
	}
	return plaintext, nil
}

// deriveFunc returns the keys for the ID of a new secret, and the password if it is a new random one.
type deriveFunc func(id string) (keys SecretKeys, password string, err error)

// fromKey derives from the extraction key, or from a new random one if it is nil.
func fromKey(key []byte) deriveFunc {
	return func(id string) (SecretKeys, string, error) {
		if key != nil {
			keys, err := DeriveSecretKeys(id, key)
			return keys, "", err
		}
		passwordBytes, err := randomBytes(PasswordBytes)
		if err != nil {
			return SecretKeys{}, "", err
		}
		defer Wipe(passwordBytes)
		password := EncodeBase64URL(passwordBytes)
		random := []byte(password)
		defer Wipe(random)
		keys, err := DeriveSecretKeys(id, random)
		return keys, password, err
	}
}

// encryptPlaintextBytes encrypts the content. envelope is the recipient envelope, or nil if there is none.
func encryptPlaintextBytes(plaintext, archive, envelope []byte, derive deriveFunc) (SealedSecret, error) {
	id, err := generateID()
	if err != nil {
		return SealedSecret{}, err
	}

	dekBytes, err := randomBytes(DEKBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	defer Wipe(dekBytes)

	bodyNonceBytes, err := randomBytes(NonceBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	defer Wipe(bodyNonceBytes)

	wrapNonceBytes, err := randomBytes(NonceBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	defer Wipe(wrapNonceBytes)

	keys, password, err := derive(id)
	if err != nil {
		return SealedSecret{}, err
	}
	defer keys.Wipe()

	bodyCiphertext, err := aesGCMEncrypt(dekBytes, bodyNonceBytes, plaintext, BuildAAD(id, "body", envelope))
	if err != nil {
		return SealedSecret{}, err
	}
	if len(bodyCiphertext) < MinCiphertextBodyBytes || len(bodyCiphertext) > MaxCiphertextBodyBytes {
		return SealedSecret{}, fmt.Errorf("%w: encrypted payload exceeds maximum allowed size", ErrInvalidInput)
	}

	wrappedCiphertext, err := aesGCMEncrypt(keys.wrapKey, wrapNonceBytes, dekBytes, BuildAAD(id, "wrap", envelope))
	if err != nil {
		return SealedSecret{}, err
	}

	sealed := SealedSecret{
		ID:       id,
		Password: password,
		Payload: EncryptedPayload{
			ID:        id,
			Claim:     keys.Claim,
			Body:      EncodeBase64URL(bodyCiphertext),
			BodyNonce: EncodeBase64URL(bodyNonceBytes),
			Wrapped:   EncodeBase64URL(wrappedCiphertext),
			WrapNonce: EncodeBase64URL(wrapNonceBytes),
		},
	}
	if archive != nil {
		nonce, err := randomBytes(NonceBytes)
		if err != nil {
			return SealedSecret{}, err
		}
		attachmentKey := deriveLabeled(dekBytes, labelAttachment)
		defer Wipe(attachmentKey)
		ciphertext, err := aesGCMEncrypt(attachmentKey, nonce, archive, BuildAAD(id, "attachment", envelope))
		if err != nil {
			return SealedSecret{}, err
		}
		sealed.Payload.Attachment = EncodeBase64URL(ciphertext)
		sealed.Payload.AttachmentNonce = EncodeBase64URL(nonce)
	}
	return sealed, nil
}

// decryptPlaintextBytes returns the content of the body and the data encryption key.
func decryptPlaintextBytes(id string, keys SecretKeys, envelope []byte, payload EncryptedPayload) (plaintext, dekBytes []byte, err error) {
	bodyNonceBytes, err := DecodeBase64URLExact(payload.BodyNonce, NonceBytes)
	if err != nil {
		return nil, nil, ErrAuthFailed
	}
	defer Wipe(bodyNonceBytes)

	wrapNonceBytes, err := DecodeBase64URLExact(payload.WrapNonce, NonceBytes)
	if err != nil {
		return nil, nil, ErrAuthFailed
	}
	defer Wipe(wrapNonceBytes)

	wrappedBytes, err := DecodeBase64URLExact(payload.Wrapped, WrappedBytes)
	if err != nil {
		return nil, nil, ErrAuthFailed
	}
	defer Wipe(wrappedBytes)

	bodyBytes, err := DecodeBase64URLRange(payload.Body, MinCiphertextBodyBytes, maxReceivedBodyBytes)
	if err != nil {
		return nil, nil, ErrAuthFailed
	}
	defer Wipe(bodyBytes)

	dekBytes, err = aesGCMDecrypt(keys.wrapKey, wrapNonceBytes, wrappedBytes, BuildAAD(id, "wrap", envelope))
	if err != nil {
		return nil, nil, ErrAuthFailed
	}
	if len(dekBytes) != DEKBytes {
		Wipe(dekBytes)
		return nil, nil, ErrAuthFailed
	}

	plaintext, err = aesGCMDecrypt(dekBytes, bodyNonceBytes, bodyBytes, BuildAAD(id, "body", envelope))
	if err != nil {
		Wipe(dekBytes)
		return nil, nil, ErrAuthFailed
	}
	return plaintext, dekBytes, nil
}

// decryptAttachment returns the tar.gz if it is the one with the size and SHA-256 given in the body.
func decryptAttachment(id string, dekBytes, envelope []byte, payload EncryptedPayload, size int, sum []byte) ([]byte, error) {
	if payload.Attachment == "" && payload.AttachmentNonce == "" {
		return nil, fmt.Errorf("%w: the server did not return it", ErrAttachment)
	}
	damaged := fmt.Errorf("%w: what the server returned is not what the sender encrypted", ErrAttachment)
	nonce, err := DecodeBase64URLExact(payload.AttachmentNonce, NonceBytes)
	if err != nil {
		return nil, damaged
	}
	ciphertext, err := DecodeBase64URLRange(payload.Attachment, GCMTagBytes+1, maxAttachmentCiphertextBytes)
	if err != nil || len(ciphertext) != size+GCMTagBytes {
		return nil, damaged
	}
	key := deriveLabeled(dekBytes, labelAttachment)
	defer Wipe(key)
	archive, err := aesGCMDecrypt(key, nonce, ciphertext, BuildAAD(id, "attachment", envelope))
	if err != nil {
		return nil, damaged
	}
	if actual := sha256.Sum256(archive); !bytes.Equal(actual[:], sum) {
		Wipe(archive)
		return nil, damaged
	}
	return archive, nil
}

func trimJS(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\uFEFF'
	})
}

func isControlOrBidi(r rune) bool {
	return (r >= 0x00 && r <= 0x1f) || r == 0x7f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

func stripControlBidi(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isControlOrBidi(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func truncateUTF16AndUTF8(s string, maxChars, maxBytes int) string {
	var b strings.Builder
	chars := 0
	byteCount := 0
	for _, r := range s {
		rChars := 1
		if r > 0xffff {
			rChars = 2
		}
		rBytes := utf8.RuneLen(r)
		if rBytes < 0 {
			rBytes = 3
		}
		if chars+rChars > maxChars || byteCount+rBytes > maxBytes {
			break
		}
		b.WriteRune(r)
		chars += rChars
		byteCount += rBytes
	}
	return b.String()
}

// SanitizeMimeType removes ASCII control chars, trims whitespace, and caps length at 255 code units.
func SanitizeMimeType(mimeType string) string {
	var b strings.Builder
	b.Grow(len(mimeType))
	for _, r := range mimeType {
		if (r >= 0x00 && r <= 0x1f) || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := trimJS(b.String())
	return truncateUTF16AndUTF8(cleaned, 255, 1020)
}

// SanitizeTitle cleans control/bidi chars, trims whitespace, and caps length.
func SanitizeTitle(title string) string {
	cleaned := trimJS(stripControlBidi(title))
	return trimJS(truncateUTF16AndUTF8(cleaned, MaxTitleChars, MaxTitleBytes))
}

// SanitizeFileName cleans separators, control/bidi chars, caps length, and falls back safely.
func SanitizeFileName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if r == '/' || r == '\\' || isControlOrBidi(r) {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := trimJS(b.String())
	out := trimJS(truncateUTF16AndUTF8(cleaned, maxFilenameChars, maxFilenameBytes))
	if out == "" || out == "." || out == ".." {
		return fallbackFilename
	}
	return out
}

// CompressBytes compresses bytes using gzip.
func CompressBytes(input []byte) ([]byte, error) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(input); err != nil {
		_ = gw.Close()
		Wipe(buf.Bytes())
		return nil, err
	}
	if err := gw.Close(); err != nil {
		Wipe(buf.Bytes())
		return nil, err
	}
	return buf.Bytes(), nil
}

// DecompressBytes decompresses gzip bytes while enforcing maxBytes to defend against gzip bombs.
func DecompressBytes(input []byte, maxBytes int) ([]byte, error) {
	if maxBytes < 0 {
		return nil, fmt.Errorf("%w: invalid maxBytes", ErrInvalidBundle)
	}
	gr, err := gzip.NewReader(bytes.NewReader(input))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid gzip stream", ErrInvalidBundle)
	}
	defer func() {
		_ = gr.Close()
	}()

	limited := io.LimitReader(gr, int64(maxBytes)+1)
	out, err := io.ReadAll(limited)
	if err != nil {
		Wipe(out)
		return nil, fmt.Errorf("%w: gzip decompression failed", ErrInvalidBundle)
	}
	if len(out) > maxBytes {
		Wipe(out)
		return nil, fmt.Errorf("%w: decompressed bundle exceeds size limit", ErrInvalidBundle)
	}
	if err := gr.Close(); err != nil {
		Wipe(out)
		return nil, fmt.Errorf("%w: invalid gzip trailer", ErrInvalidBundle)
	}
	return out, nil
}

type bundleFileMeta struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int    `json:"size"`
}

type bundleHeaderV2 struct {
	V     int              `json:"v"`
	Title string           `json:"title"`
	Text  string           `json:"text"`
	Files []bundleFileMeta `json:"files"`
}

func marshalJSONNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(out) > 0 && out[len(out)-1] == '\n' {
		out = out[:len(out)-1]
	}
	return out, nil
}

// NormalizeTitle returns the title as it is stored in a bundle, or an error if it cannot be sent.
func NormalizeTitle(title string) (string, error) {
	if !utf8.ValidString(title) {
		return "", fmt.Errorf("%w: title must be valid UTF-8", ErrInvalidInput)
	}
	normalized := trimJS(stripControlBidi(title))
	if utf16Len(normalized) > MaxTitleChars || len(normalized) > MaxTitleBytes {
		return "", fmt.Errorf("%w: title exceeds maximum allowed length", ErrInvalidInput)
	}
	return normalized, nil
}

// EncryptSecretBundle encrypts a secret with key, or with a new random key if it is nil. A secret without an
// attachment is a v2 bundle, which older versions can receive, and one with an attachment is a v3 bundle.
func EncryptSecretBundle(input BundleInput, key []byte) (SealedSecret, error) {
	return encryptBundle(input, nil, fromKey(key))
}

// EncryptSecretBundleWithMaster is EncryptSecretBundle with a master secret instead of an extraction key. envelope is that
// master secret encrypted for the recipients. Everything is bound to it, so the content does not open with another one.
func EncryptSecretBundleWithMaster(input BundleInput, master, envelope []byte) (SealedSecret, error) {
	if len(envelope) == 0 {
		return SealedSecret{}, fmt.Errorf("%w: a master secret needs a recipient envelope", ErrInvalidInput)
	}
	return encryptBundle(input, envelope, func(string) (SecretKeys, string, error) {
		keys, err := DeriveMasterKeys(master)
		return keys, "", err
	})
}

func encryptBundle(input BundleInput, envelope []byte, derive deriveFunc) (SealedSecret, error) {
	normalizedTitle, err := NormalizeTitle(input.Title)
	if err != nil {
		return SealedSecret{}, err
	}
	if !utf8.ValidString(input.Text) {
		return SealedSecret{}, fmt.Errorf("%w: secret text must be valid UTF-8", ErrInvalidInput)
	}
	if len(input.Text) > MaxTextBytes {
		return SealedSecret{}, fmt.Errorf("%w: secret text exceeds maximum allowed size", ErrInvalidInput)
	}
	if input.Archive != nil {
		if len(input.Archive) == 0 || len(input.Archive) > MaxAttachmentBytes {
			return SealedSecret{}, fmt.Errorf("%w: the attachment exceeds the maximum allowed size", ErrInvalidInput)
		}
		header := encodeBundleV3(normalizedTitle, input.Text, input.Archive)
		defer Wipe(header)
		return encryptPlaintextBytes(header, input.Archive, envelope, derive)
	}

	if trimJS(input.Text) == "" {
		return SealedSecret{}, fmt.Errorf("%w: enter text or attach a file to share", ErrInvalidInput)
	}

	headerBytes, err := marshalJSONNoEscape(bundleHeaderV2{
		V:     BundleVersionV2,
		Title: normalizedTitle,
		Text:  input.Text,
		Files: []bundleFileMeta{},
	})
	if err != nil {
		return SealedSecret{}, fmt.Errorf("%w: failed to encode bundle header", ErrInvalidInput)
	}
	defer Wipe(headerBytes)

	containerBytes := make([]byte, 4+len(headerBytes))
	defer Wipe(containerBytes)

	binary.BigEndian.PutUint32(containerBytes[0:4], uint32(len(headerBytes)))
	copy(containerBytes[4:], headerBytes)

	compressedBytes, err := CompressBytes(containerBytes)
	if err != nil {
		return SealedSecret{}, fmt.Errorf("%w: failed to compress bundle", ErrInvalidInput)
	}
	defer Wipe(compressedBytes)

	if len(bundleMagicHeaderV2)+len(compressedBytes)+GCMTagBytes > MaxCiphertextBodyBytes {
		return SealedSecret{}, fmt.Errorf("%w: encrypted secret bundle exceeds maximum allowed size", ErrInvalidInput)
	}

	plaintextBytes := make([]byte, len(bundleMagicHeaderV2)+len(compressedBytes))
	defer Wipe(plaintextBytes)
	copy(plaintextBytes[0:], bundleMagicHeaderV2[:])
	copy(plaintextBytes[len(bundleMagicHeaderV2):], compressedBytes)

	return encryptPlaintextBytes(plaintextBytes, nil, envelope, derive)
}

func encodeBundleV3(title, text string, archive []byte) []byte {
	out := make([]byte, 0, headerBytesV3+len(title)+len(text))
	out = append(out, bundleMagicHeaderV3[:]...)
	out = binary.BigEndian.AppendUint16(out, uint16(len(title)))
	out = binary.BigEndian.AppendUint32(out, uint32(len(text)))
	out = binary.BigEndian.AppendUint32(out, uint32(len(archive)))
	sum := sha256.Sum256(archive)
	out = append(out, sum[:]...)
	out = append(out, title...)
	return append(out, text...)
}

// parseBundleV3 returns title and text, and the size and SHA-256 of the attachment.
func parseBundleV3(b []byte) (bundle *DecryptedBundle, size int, sum []byte, err error) {
	if len(b) < headerBytesV3 || !bytes.Equal(b[:len(bundleMagicHeaderV3)], bundleMagicHeaderV3[:]) {
		return nil, 0, nil, fmt.Errorf("%w: truncated bundle or unsupported flags", ErrInvalidBundle)
	}
	titleLen := binary.BigEndian.Uint16(b[8:10])
	textLen := binary.BigEndian.Uint32(b[10:14])
	archiveLen := binary.BigEndian.Uint32(b[14:18])
	if titleLen > MaxTitleBytes || textLen > MaxTextBytes || archiveLen == 0 || archiveLen > MaxAttachmentBytes {
		return nil, 0, nil, fmt.Errorf("%w: invalid bundle lengths", ErrInvalidBundle)
	}
	// The limits above rule out an overflow.
	content := b[headerBytesV3:]
	if len(content) != int(titleLen)+int(textLen) {
		return nil, 0, nil, fmt.Errorf("%w: truncated bundle or unexpected trailing bytes", ErrInvalidBundle)
	}
	title, text := string(content[:titleLen]), string(content[titleLen:])
	if !utf8.ValidString(title) || !utf8.ValidString(text) {
		return nil, 0, nil, fmt.Errorf("%w: invalid UTF-8 text", ErrInvalidBundle)
	}
	if title, err = NormalizeTitle(title); err != nil {
		return nil, 0, nil, fmt.Errorf("%w: title exceeds maximum allowed length", ErrInvalidBundle)
	}
	return &DecryptedBundle{Title: title, Text: text}, int(archiveLen), b[18:headerBytesV3], nil
}

func hasBundleContainerSignature(b []byte) bool {
	return len(b) >= len(bundleMagicHeaderV2) &&
		b[0] == bundleMagicHeaderV2[0] &&
		b[1] == bundleMagicHeaderV2[1] &&
		b[2] == bundleMagicHeaderV2[2] &&
		b[3] == bundleMagicHeaderV2[3] &&
		b[6] == bundleMagicHeaderV2[6] &&
		b[7] == bundleMagicHeaderV2[7]
}

func parseJSONObject(raw []byte) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, ErrInvalidBundle
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return nil, ErrInvalidBundle
	}
	return obj, nil
}

func parseJSONStringStrict(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", ErrInvalidBundle
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", ErrInvalidBundle
	}
	return s, nil
}

func parseJSONIntStrict(raw json.RawMessage) (int, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, ErrInvalidBundle
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if i == 0 && c == '-' {
			continue
		}
		if c < '0' || c > '9' {
			return 0, ErrInvalidBundle
		}
	}
	v, err := strconv.Atoi(string(trimmed))
	if err != nil {
		return 0, ErrInvalidBundle
	}
	return v, nil
}

func parseFileEntryMeta(raw json.RawMessage) (name string, mimeType string, size int, err error) {
	obj, err := parseJSONObject(raw)
	if err != nil {
		return "", "", 0, err
	}
	rawName, ok := obj["name"]
	if !ok {
		return "", "", 0, ErrInvalidBundle
	}
	name, err = parseJSONStringStrict(rawName)
	if err != nil {
		return "", "", 0, ErrInvalidBundle
	}
	rawSize, ok := obj["size"]
	if !ok {
		return "", "", 0, ErrInvalidBundle
	}
	size, err = parseJSONIntStrict(rawSize)
	if err != nil || size < 0 || size > MaxFileBytes {
		return "", "", 0, ErrInvalidBundle
	}
	if rawType, ok := obj["type"]; ok {
		if t, err := parseJSONStringStrict(rawType); err == nil {
			mimeType = SanitizeMimeType(t)
		}
	}
	return name, mimeType, size, nil
}

// DecryptSecretBundle decrypts and validates a legacy UTF-8, v1, v2, or v3 Secrex secret. envelope is the recipient
// envelope that keys come from, exactly as received, or nil for a password or preset key.
func DecryptSecretBundle(id string, keys SecretKeys, envelope []byte, payload EncryptedPayload) (*DecryptedBundle, error) {
	plaintextBytes, dekBytes, err := decryptPlaintextBytes(id, keys, envelope, payload)
	if err != nil {
		return nil, err
	}
	defer Wipe(plaintextBytes)
	defer Wipe(dekBytes)

	if hasBundleContainerSignature(plaintextBytes) && plaintextBytes[4] == BundleVersionV3 {
		bundle, size, sum, err := parseBundleV3(plaintextBytes)
		if err != nil {
			return nil, err
		}
		bundle.Archive, bundle.AttachmentErr = decryptAttachment(id, dekBytes, envelope, payload, size, sum)
		return bundle, nil
	}
	bundle, err := parseOlderBundle(plaintextBytes)
	if err == nil && (payload.Attachment != "" || payload.AttachmentNonce != "") {
		bundle.AttachmentErr = fmt.Errorf("%w: the server returned one that does not belong to this secret", ErrAttachment)
	}
	return bundle, err
}

// parseOlderBundle parses the content of a legacy UTF-8, v1, or v2 secret.
func parseOlderBundle(plaintextBytes []byte) (*DecryptedBundle, error) {
	if !hasBundleContainerSignature(plaintextBytes) {
		if !utf8.Valid(plaintextBytes) {
			return nil, fmt.Errorf("%w: invalid UTF-8 plaintext", ErrInvalidBundle)
		}
		return &DecryptedBundle{Text: string(plaintextBytes)}, nil
	}

	version := plaintextBytes[4]
	if (version != BundleVersionV1 && version != BundleVersionV2) || plaintextBytes[5] != BundleFlagGzip {
		return nil, fmt.Errorf("%w: unsupported bundle version or flags", ErrInvalidBundle)
	}

	decompressed, err := DecompressBytes(plaintextBytes[len(bundleMagicHeaderV2):], MaxUncompressedBundleBytes)
	if err != nil {
		return nil, err
	}
	defer Wipe(decompressed)

	if len(decompressed) < 4 {
		return nil, fmt.Errorf("%w: truncated bundle framing", ErrInvalidBundle)
	}
	headerLenU32 := binary.BigEndian.Uint32(decompressed[0:4])
	maxHeaderLen := uint32(MaxTextBytes + 4096)
	if version == BundleVersionV2 {
		maxHeaderLen = uint32(MaxTextBytes + MaxTitleBytes + 8192)
	}
	if headerLenU32 == 0 || headerLenU32 > maxHeaderLen || int(headerLenU32) > len(decompressed)-4 {
		return nil, fmt.Errorf("%w: invalid bundle header length", ErrInvalidBundle)
	}
	headerLen := int(headerLenU32)

	headerSlice := decompressed[4 : 4+headerLen]
	if !utf8.Valid(headerSlice) {
		return nil, fmt.Errorf("%w: invalid UTF-8 bundle header", ErrInvalidBundle)
	}

	headerObj, err := parseJSONObject(headerSlice)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid bundle header JSON", ErrInvalidBundle)
	}

	rawVersion, ok := headerObj["v"]
	if !ok {
		return nil, fmt.Errorf("%w: missing bundle header version", ErrInvalidBundle)
	}
	headerVersion, err := parseJSONIntStrict(rawVersion)
	if err != nil || headerVersion != int(version) {
		return nil, fmt.Errorf("%w: mismatched bundle header version", ErrInvalidBundle)
	}

	text := ""
	if rawText, exists := headerObj["text"]; exists {
		text, err = parseJSONStringStrict(rawText)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid bundle text", ErrInvalidBundle)
		}
	}
	if len(text) > MaxTextBytes {
		return nil, fmt.Errorf("%w: secret text exceeds maximum allowed size", ErrInvalidBundle)
	}

	rawFilesBytes := decompressed[4+headerLen:]
	allocated := make([]BundleFile, 0)
	cleanupAllocated := func() {
		for i := range allocated {
			Wipe(allocated[i].Bytes)
		}
	}

	if version == BundleVersionV1 {
		if rawFile, exists := headerObj["file"]; exists && !bytes.Equal(bytes.TrimSpace(rawFile), []byte("null")) {
			rawName, mimeType, size, err := parseFileEntryMeta(rawFile)
			if err != nil || len(rawFilesBytes) != size {
				return nil, fmt.Errorf("%w: invalid v1 file metadata", ErrInvalidBundle)
			}
			fileCopy := make([]byte, size)
			copy(fileCopy, rawFilesBytes)
			allocated = append(allocated, BundleFile{
				RawName: rawName,
				Name:    SanitizeFileName(rawName),
				Type:    mimeType,
				Size:    size,
				Bytes:   fileCopy,
			})
		} else if len(rawFilesBytes) != 0 {
			return nil, fmt.Errorf("%w: unexpected trailing bytes in v1 bundle", ErrInvalidBundle)
		}

		return &DecryptedBundle{Text: text, Files: allocated}, nil
	}

	// Bundle version 2
	rawTitle := ""
	if titleField, exists := headerObj["title"]; exists {
		rawTitle, err = parseJSONStringStrict(titleField)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid bundle title", ErrInvalidBundle)
		}
	}
	cleanedTitle := trimJS(stripControlBidi(rawTitle))
	if utf16Len(cleanedTitle) > MaxTitleChars || len(cleanedTitle) > MaxTitleBytes {
		return nil, fmt.Errorf("%w: title exceeds maximum allowed length", ErrInvalidBundle)
	}
	title := SanitizeTitle(rawTitle)

	rawFilesField, exists := headerObj["files"]
	if !exists {
		return nil, fmt.Errorf("%w: missing v2 files metadata", ErrInvalidBundle)
	}
	trimmedFiles := bytes.TrimSpace(rawFilesField)
	if len(trimmedFiles) == 0 || trimmedFiles[0] != '[' {
		return nil, fmt.Errorf("%w: invalid v2 files metadata", ErrInvalidBundle)
	}
	var fileEntries []json.RawMessage
	if err := json.Unmarshal(trimmedFiles, &fileEntries); err != nil || len(fileEntries) > MaxFiles {
		return nil, fmt.Errorf("%w: invalid v2 files metadata", ErrInvalidBundle)
	}

	offset := 0
	for _, entry := range fileEntries {
		rawName, mimeType, size, err := parseFileEntryMeta(entry)
		if err != nil || offset+size > len(rawFilesBytes) {
			cleanupAllocated()
			return nil, fmt.Errorf("%w: invalid v2 file entry metadata", ErrInvalidBundle)
		}
		fileCopy := make([]byte, size)
		copy(fileCopy, rawFilesBytes[offset:offset+size])
		offset += size
		allocated = append(allocated, BundleFile{
			RawName: rawName,
			Name:    SanitizeFileName(rawName),
			Type:    mimeType,
			Size:    size,
			Bytes:   fileCopy,
		})
	}
	if offset != len(rawFilesBytes) {
		cleanupAllocated()
		return nil, fmt.Errorf("%w: unexpected trailing bytes in v2 bundle", ErrInvalidBundle)
	}

	return &DecryptedBundle{Title: title, Text: text, Files: allocated}, nil
}
