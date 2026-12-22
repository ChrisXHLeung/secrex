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

// Layout: magic (8) | salt (16) | nonce (12) | AES-256-GCM ciphertext and tag (16).
// The first 36 bytes are the additional authenticated data.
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
	// ErrDecrypt indicates a wrong attachment password or a damaged attachment.
	ErrDecrypt = errors.New("cannot open the attachment: the attachment password is wrong or the file is damaged")
	// ErrContent indicates an authenticated attachment whose contents are not in the expected form.
	ErrContent = errors.New("the attachment contents are not in the expected format")
)

func newGCM(passwordKey, salt []byte) (cipher.AEAD, error) {
	key, err := crypto.HKDFSHA256(passwordKey, salt, []byte(keyInfo), keyBytes)
	if err != nil {
		return nil, err
	}
	defer crypto.Wipe(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal packs the share URL and secret password and encrypts them with the attachment password.
func Seal(shareURL, secretPassword, attachmentPassword string) ([]byte, error) {
	passwordKey, err := ParsePassword([]byte(attachmentPassword))
	if err != nil {
		return nil, err
	}
	defer crypto.Wipe(passwordKey)

	txt := []byte(titleLine + "\n" + urlLabel + shareURL + "\n" + passLabel + secretPassword + "\n")
	defer crypto.Wipe(txt)
	archive, err := pack(txt)
	if err != nil {
		return nil, err
	}
	defer crypto.Wipe(archive)

	out := make([]byte, headerBytes, headerBytes+len(archive)+tagBytes)
	copy(out, magic)
	if _, err := rand.Read(out[len(magic):]); err != nil {
		return nil, errors.New("failed to generate random bytes")
	}
	gcm, err := newGCM(passwordKey, out[len(magic):len(magic)+saltBytes])
	if err != nil {
		return nil, err
	}
	out = gcm.Seal(out, out[len(magic)+saltBytes:headerBytes], archive, out[:headerBytes])
	if len(out) > MaxBytes {
		return nil, errors.New("the encrypted attachment is too large")
	}
	return out, nil
}

// CheckFormat reports ErrInvalid if data cannot be a Secrex attachment, before any password is needed.
func CheckFormat(data []byte) error {
	if len(data) <= headerBytes+tagBytes || len(data) > MaxBytes || !bytes.HasPrefix(data, []byte(magic)) {
		return ErrInvalid
	}
	return nil
}

// Open decrypts an attachment with a key from ParsePassword and returns the share link and secret
// password. Errors never contain attachment contents.
func Open(data, passwordKey []byte) (protocol.ShareLink, string, error) {
	if err := CheckFormat(data); err != nil {
		return protocol.ShareLink{}, "", err
	}
	header := data[:headerBytes]
	gcm, err := newGCM(passwordKey, header[len(magic):len(magic)+saltBytes])
	if err != nil {
		return protocol.ShareLink{}, "", ErrDecrypt
	}
	archive, err := gcm.Open(nil, header[len(magic)+saltBytes:], data[headerBytes:], header)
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
