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
	ClaimBytes         = 32
	RevokeSecretBytes  = 32
	RevokeVerifierSize = 32
	NonceBytes         = 12
	GCMTagBytes        = 16
	WrappedBytes       = DEKBytes + GCMTagBytes

	MinCiphertextBodyBytes     = GCMTagBytes + 1
	MaxCiphertextBodyBytes     = 3300000
	MaxTextBytes               = 12000
	MaxTitleChars              = 120
	MaxTitleBytes              = 480
	MaxFiles                   = 3
	MaxFileBytes               = 1024 * 1024
	MaxUncompressedBundleBytes = MaxFiles*MaxFileBytes + MaxTextBytes + MaxTitleBytes + 8192

	BundleVersionV1 = 0x01
	BundleVersionV2 = 0x02
	BundleFlagGzip  = 0x01

	maxFilenameChars = 180
	maxFilenameBytes = 255
	fallbackFilename = "secret-file"

	infoClaim = "secrex-v1-claim"
	infoWrap  = "secrex-v1-wrap"
	// Protocol v1 domain-separation prefix kept identical to Secrex_server for wire compatibility.
	revokeHashPrefix = "scaletag:secrex:revoke:v1:"
)

var bundleMagicHeaderV2 = [8]byte{
	0x00, 0x53, 0x58, 0x46,
	BundleVersionV2, BundleFlagGzip,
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
)

// EncryptedPayload is the wire envelope transmitted to and from Secrex_server APIs.
type EncryptedPayload struct {
	ID        string `json:"id"`
	Claim     string `json:"claim,omitempty"`
	Body      string `json:"body"`
	BodyNonce string `json:"bodyNonce"`
	Wrapped   string `json:"wrapped"`
	WrapNonce string `json:"wrapNonce"`
}

// SealedSecret holds the generated secret ID, share password, wire payload, and compression stats.
type SealedSecret struct {
	ID              string
	Password        string
	Payload         EncryptedPayload
	OriginalBytes   int
	CompressedBytes int
}

// RevokeCredentials holds the private revoke code (<id>.<secret>) and its SHA-256 verifier.
type RevokeCredentials struct {
	Code     string
	Secret   string
	Verifier string
}

// BundleFileInput is an attachment provided for v2 bundle encryption.
type BundleFileInput struct {
	Name  string
	Type  string
	Bytes []byte
}

// BundleInput is the plaintext input for v2 bundle encryption.
type BundleInput struct {
	Title string
	Text  string
	Files []BundleFileInput
}

// BundleFile represents a decrypted attachment file.
// RawName is the exact name from the decrypted bundle header; Name is the display-sanitized name.
type BundleFile struct {
	RawName string
	Name    string
	Type    string
	Size    int
	Bytes   []byte
}

// DecryptedBundle is the result of decrypting a legacy, v1, or v2 Secrex secret.
type DecryptedBundle struct {
	Title      string
	Text       string
	Files      []BundleFile
	Compressed bool
}

// Wipe zeroes all decrypted attachment buffers in the bundle.
func (b *DecryptedBundle) Wipe() {
	if b == nil {
		return
	}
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

// IsValidPassword reports whether password is a canonical 32-byte base64url token.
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

// BuildAAD constructs the length-prefixed big-endian AAD binding protocol version, secret ID, and purpose.
func BuildAAD(id, purpose string) []byte {
	parts := [3][]byte{
		[]byte(ProtocolVersion),
		[]byte(id),
		[]byte(purpose),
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

// DeriveClaim derives the 32-byte base64url claim credential from id and password via HKDF-SHA-256.
func DeriveClaim(id, password string) (string, error) {
	idBytes, err := DecodeBase64URLExact(id, IDBytes)
	if err != nil {
		return "", fmt.Errorf("%w: invalid secret id", ErrInvalidInput)
	}
	defer Wipe(idBytes)

	passwordBytes, err := DecodeBase64URLExact(password, PasswordBytes)
	if err != nil {
		return "", fmt.Errorf("%w: invalid share password", ErrInvalidInput)
	}
	defer Wipe(passwordBytes)

	claimBytes, err := HKDFSHA256(passwordBytes, idBytes, []byte(infoClaim), ClaimBytes)
	if err != nil {
		return "", err
	}
	defer Wipe(claimBytes)

	return EncodeBase64URL(claimBytes), nil
}

func deriveWrapKey(passwordBytes, idBytes []byte) ([]byte, error) {
	return HKDFSHA256(passwordBytes, idBytes, []byte(infoWrap), DEKBytes)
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

func encryptPlaintextBytes(plaintext []byte) (SealedSecret, error) {
	idBytes, err := randomBytes(IDBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	defer Wipe(idBytes)

	passwordBytes, err := randomBytes(PasswordBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	defer Wipe(passwordBytes)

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

	id := EncodeBase64URL(idBytes)
	password := EncodeBase64URL(passwordBytes)

	claimBytes, err := HKDFSHA256(passwordBytes, idBytes, []byte(infoClaim), ClaimBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	defer Wipe(claimBytes)

	wrapKeyBytes, err := deriveWrapKey(passwordBytes, idBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	defer Wipe(wrapKeyBytes)

	bodyCiphertext, err := aesGCMEncrypt(dekBytes, bodyNonceBytes, plaintext, BuildAAD(id, "body"))
	if err != nil {
		return SealedSecret{}, err
	}
	if len(bodyCiphertext) < MinCiphertextBodyBytes || len(bodyCiphertext) > MaxCiphertextBodyBytes {
		return SealedSecret{}, fmt.Errorf("%w: encrypted payload exceeds maximum allowed size", ErrInvalidInput)
	}

	wrappedCiphertext, err := aesGCMEncrypt(wrapKeyBytes, wrapNonceBytes, dekBytes, BuildAAD(id, "wrap"))
	if err != nil {
		return SealedSecret{}, err
	}

	return SealedSecret{
		ID:       id,
		Password: password,
		Payload: EncryptedPayload{
			ID:        id,
			Claim:     EncodeBase64URL(claimBytes),
			Body:      EncodeBase64URL(bodyCiphertext),
			BodyNonce: EncodeBase64URL(bodyNonceBytes),
			Wrapped:   EncodeBase64URL(wrappedCiphertext),
			WrapNonce: EncodeBase64URL(wrapNonceBytes),
		},
	}, nil
}

func decryptPlaintextBytes(id, password string, payload EncryptedPayload) ([]byte, error) {
	idBytes, err := DecodeBase64URLExact(id, IDBytes)
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(idBytes)

	passwordBytes, err := DecodeBase64URLExact(password, PasswordBytes)
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(passwordBytes)

	bodyNonceBytes, err := DecodeBase64URLExact(payload.BodyNonce, NonceBytes)
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(bodyNonceBytes)

	wrapNonceBytes, err := DecodeBase64URLExact(payload.WrapNonce, NonceBytes)
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(wrapNonceBytes)

	wrappedBytes, err := DecodeBase64URLExact(payload.Wrapped, WrappedBytes)
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(wrappedBytes)

	bodyBytes, err := DecodeBase64URLRange(payload.Body, MinCiphertextBodyBytes, MaxCiphertextBodyBytes)
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(bodyBytes)

	wrapKeyBytes, err := deriveWrapKey(passwordBytes, idBytes)
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(wrapKeyBytes)

	dekBytes, err := aesGCMDecrypt(wrapKeyBytes, wrapNonceBytes, wrappedBytes, BuildAAD(id, "wrap"))
	if err != nil {
		return nil, ErrAuthFailed
	}
	defer Wipe(dekBytes)

	if len(dekBytes) != DEKBytes {
		return nil, ErrAuthFailed
	}

	plaintext, err := aesGCMDecrypt(dekBytes, bodyNonceBytes, bodyBytes, BuildAAD(id, "body"))
	if err != nil {
		return nil, ErrAuthFailed
	}
	return plaintext, nil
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

// EncryptSecretBundle compresses and encrypts a v2 Secrex bundle.
func EncryptSecretBundle(input BundleInput) (SealedSecret, error) {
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
	if len(input.Files) > MaxFiles {
		return SealedSecret{}, fmt.Errorf("%w: at most %d files may be attached", ErrInvalidInput, MaxFiles)
	}

	filesMeta := make([]bundleFileMeta, 0, len(input.Files))
	filesByteLen := 0
	for _, f := range input.Files {
		if len(f.Bytes) > MaxFileBytes {
			return SealedSecret{}, fmt.Errorf("%w: each file must be 1 MiB or smaller", ErrInvalidInput)
		}
		filesMeta = append(filesMeta, bundleFileMeta{
			Name: SanitizeFileName(f.Name),
			Type: SanitizeMimeType(f.Type),
			Size: len(f.Bytes),
		})
		filesByteLen += len(f.Bytes)
	}

	if trimJS(input.Text) == "" && len(filesMeta) == 0 {
		return SealedSecret{}, fmt.Errorf("%w: enter text or attach a file to share", ErrInvalidInput)
	}

	headerBytes, err := marshalJSONNoEscape(bundleHeaderV2{
		V:     BundleVersionV2,
		Title: normalizedTitle,
		Text:  input.Text,
		Files: filesMeta,
	})
	if err != nil {
		return SealedSecret{}, fmt.Errorf("%w: failed to encode bundle header", ErrInvalidInput)
	}
	defer Wipe(headerBytes)

	containerBytes := make([]byte, 4+len(headerBytes)+filesByteLen)
	defer Wipe(containerBytes)

	binary.BigEndian.PutUint32(containerBytes[0:4], uint32(len(headerBytes)))
	copy(containerBytes[4:], headerBytes)
	offset := 4 + len(headerBytes)
	for _, f := range input.Files {
		copy(containerBytes[offset:], f.Bytes)
		offset += len(f.Bytes)
	}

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

	sealed, err := encryptPlaintextBytes(plaintextBytes)
	if err != nil {
		return SealedSecret{}, err
	}
	sealed.OriginalBytes = len(containerBytes)
	sealed.CompressedBytes = len(compressedBytes)
	return sealed, nil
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

// DecryptSecretBundle decrypts and validates a legacy UTF-8, v1, or v2 Secrex secret.
func DecryptSecretBundle(id, password string, payload EncryptedPayload) (*DecryptedBundle, error) {
	plaintextBytes, err := decryptPlaintextBytes(id, password, payload)
	if err != nil {
		return nil, err
	}
	defer Wipe(plaintextBytes)

	if !hasBundleContainerSignature(plaintextBytes) {
		if !utf8.Valid(plaintextBytes) {
			return nil, fmt.Errorf("%w: invalid UTF-8 plaintext", ErrInvalidBundle)
		}
		return &DecryptedBundle{
			Title:      "",
			Text:       string(plaintextBytes),
			Files:      nil,
			Compressed: false,
		}, nil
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

		return &DecryptedBundle{
			Title:      "",
			Text:       text,
			Files:      allocated,
			Compressed: true,
		}, nil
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

	return &DecryptedBundle{
		Title:      title,
		Text:       text,
		Files:      allocated,
		Compressed: true,
	}, nil
}
