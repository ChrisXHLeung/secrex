package attachment

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

// There are two formats, one for each kind of attachment password. In both, the header is the additional
// authenticated data and ends with the nonce, and AES-256-GCM ciphertext and tag (16) follow it.
//
//	random password: magic (8) | salt (16) | nonce (12)
//	chosen password: magic (8) | Argon2id memory in KiB, big-endian (4), time (1), threads (1) | salt (16) | nonce (12)
const (
	magic       = "SECREXA1"
	saltBytes   = 16
	nonceBytes  = 12
	headerBytes = len(magic) + saltBytes + nonceBytes
	tagBytes    = 16
	keyBytes    = 32
	keyInfo     = "secrex-attachment-v1"

	// MaxBytes is the maximum size of an encrypted attachment.
	MaxBytes = 8 * 1024

	fileName    = "secrex-share.txt"
	titleLine   = "Secrex share v1"
	urlLabel    = "URL: "
	passLabel   = "Password: "
	maxTxtBytes = 1024
	maxTarBytes = 64 * 1024
	tarBlock    = 512
)

var (
	// ErrInvalid indicates a file that is not a Secrex share attachment.
	ErrInvalid = errors.New("this file is not a valid Secrex attachment")
	// ErrUnsupported indicates an attachment with key derivation settings outside the accepted range.
	ErrUnsupported = errors.New("the format of this attachment is not supported; update Secrex and try again, or ask the sender to send it again")
	// ErrDecrypt indicates a wrong attachment password or a damaged attachment.
	ErrDecrypt = errors.New("cannot open the attachment: the attachment password is wrong or the file is damaged")
	// ErrContent indicates an authenticated attachment whose contents are not in the expected form.
	ErrContent = errors.New("the attachment contents are not in the expected format")
)

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// deriveRandomKey returns the AES key for the header of an attachment with a random password.
func deriveRandomKey(password, header []byte) ([]byte, error) {
	passwordKey, err := ParsePassword(password)
	if err != nil {
		return nil, err
	}
	defer crypto.Wipe(passwordKey)
	return crypto.HKDFSHA256(passwordKey, header[len(magic):len(magic)+saltBytes], []byte(keyInfo), keyBytes)
}

// Seal packs the share URL and secret password and encrypts them with a password from GeneratePassword.
func Seal(shareURL, secretPassword, attachmentPassword string) ([]byte, error) {
	header := make([]byte, headerBytes)
	copy(header, magic)
	if _, err := rand.Read(header[len(magic):]); err != nil {
		return nil, errRandom
	}
	key, err := deriveRandomKey([]byte(attachmentPassword), header)
	if err != nil {
		return nil, err
	}
	defer crypto.Wipe(key)
	return encrypt(header, key, shareURL, secretPassword)
}

func encrypt(header, key []byte, shareURL, secretPassword string) ([]byte, error) {
	txt := []byte(titleLine + "\n" + urlLabel + shareURL + "\n" + passLabel + secretPassword + "\n")
	defer crypto.Wipe(txt)
	archive, err := pack(txt)
	if err != nil {
		return nil, err
	}
	defer crypto.Wipe(archive)

	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(header), len(header)+len(archive)+tagBytes)
	copy(out, header)
	out = gcm.Seal(out, header[len(header)-nonceBytes:], archive, header)
	if len(out) > MaxBytes {
		return nil, errors.New("the encrypted attachment is too large")
	}
	return out, nil
}

// CheckFormat reports ErrInvalid or ErrUnsupported if data cannot be opened with any password.
func CheckFormat(data []byte) error {
	switch {
	case len(data) > MaxBytes:
		return ErrInvalid
	case bytes.HasPrefix(data, []byte(magic)) && len(data) > headerBytes+tagBytes:
		return nil
	case bytes.HasPrefix(data, []byte(chosenMagic)) && len(data) > chosenHeaderBytes+tagBytes:
		return checkArgon2Params(data[:chosenHeaderBytes])
	}
	return ErrInvalid
}

// Open decrypts an attachment and returns the share link and secret password. The attachment decides by
// which rules the password is read. A password that cannot be right is reported with ErrInvalidPassword or
// a PasswordProblem. Errors never contain the password or attachment contents.
func Open(data, password []byte) (protocol.ShareLink, string, error) {
	if err := CheckFormat(data); err != nil {
		return protocol.ShareLink{}, "", err
	}
	var header, key []byte
	var err error
	if bytes.HasPrefix(data, []byte(chosenMagic)) {
		if err := CheckPassword(password); err != nil {
			return protocol.ShareLink{}, "", err
		}
		header = data[:chosenHeaderBytes]
		key = deriveChosenKey(password, header)
	} else {
		header = data[:headerBytes]
		key, err = deriveRandomKey(password, header)
		if err != nil {
			return protocol.ShareLink{}, "", err
		}
	}
	defer crypto.Wipe(key)

	gcm, err := newGCM(key)
	if err != nil {
		return protocol.ShareLink{}, "", ErrDecrypt
	}
	archive, err := gcm.Open(nil, header[len(header)-nonceBytes:], data[len(header):], header)
	if err != nil {
		return protocol.ShareLink{}, "", ErrDecrypt
	}
	defer crypto.Wipe(archive)
	txt, err := unpack(archive)
	if err != nil {
		return protocol.ShareLink{}, "", ErrContent
	}
	defer crypto.Wipe(txt)
	return parseText(string(txt))
}

func pack(txt []byte) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg,
		Name:     fileName,
		Size:     int64(len(txt)),
		Mode:     0o600,
		Format:   tar.FormatUSTAR,
	}); err != nil {
		return nil, err
	}
	if _, err := tw.Write(txt); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// unpack returns the text file from a tar.gz that holds exactly that one regular file and nothing else.
func unpack(archive []byte) ([]byte, error) {
	src := bytes.NewReader(archive)
	gz, err := gzip.NewReader(src)
	if err != nil {
		return nil, ErrContent
	}
	gz.Multistream(false)
	raw, err := io.ReadAll(io.LimitReader(gz, maxTarBytes+1))
	defer func() { crypto.Wipe(raw) }()
	if err != nil || len(raw) > maxTarBytes || src.Len() != 0 {
		return nil, ErrContent
	}

	// The first block must be the file's own header, which rules out extended (PAX or GNU) headers.
	if len(raw) < tarBlock || len(raw)%tarBlock != 0 || (raw[156] != tar.TypeReg && raw[156] != 0) {
		return nil, ErrContent
	}
	hdr, err := tar.NewReader(bytes.NewReader(raw)).Next()
	if err != nil || hdr.Typeflag != tar.TypeReg || hdr.Name != fileName || hdr.Linkname != "" ||
		hdr.Size < 1 || hdr.Size > maxTxtBytes {
		return nil, ErrContent
	}
	// After the file there may be only zeros: its padding and the end-of-archive blocks.
	end := tarBlock + int(hdr.Size)
	if end > len(raw) {
		return nil, ErrContent
	}
	for _, b := range raw[end:] {
		if b != 0 {
			return nil, ErrContent
		}
	}
	return bytes.Clone(raw[tarBlock:end]), nil
}

func parseText(txt string) (protocol.ShareLink, string, error) {
	lines := strings.Split(strings.TrimSuffix(txt, "\n"), "\n")
	if len(lines) != 3 || lines[0] != titleLine {
		return protocol.ShareLink{}, "", ErrContent
	}
	rawURL, okURL := strings.CutPrefix(lines[1], urlLabel)
	password, okPassword := strings.CutPrefix(lines[2], passLabel)
	if !okURL || !okPassword || !crypto.IsValidPassword(password) {
		return protocol.ShareLink{}, "", ErrContent
	}
	link, err := protocol.ParseShareLink(rawURL)
	if err != nil || link.CanonicalURL != rawURL {
		return protocol.ShareLink{}, "", ErrContent
	}
	return link, password, nil
}
