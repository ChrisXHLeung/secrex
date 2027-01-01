// Package releaseverify checks a downloaded release of the Secrex CLI against the ML-DSA-65 public key in this program. It
// uses no network.
package releaseverify

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	// SumsFile lists the SHA-256 of every file of a release, and SignatureFile is the signature of its bytes.
	SumsFile      = "SHA256SUMS.txt"
	SignatureFile = SumsFile + ".mldsa65.sig"

	// MaxSumsBytes is the largest SumsFile, and SignatureBytes the exact size of SignatureFile.
	MaxSumsBytes   = 64 * 1024
	SignatureBytes = mldsa.MLDSA65SignatureSize

	signatureContext = "secrex-release-v1"
)

//go:embed mldsa65.pub.pem
var publicKeyPEM []byte

// PublicKeyPEM returns the public key that releases are signed for.
func PublicKeyPEM() []byte { return bytes.Clone(publicKeyPEM) }

var (
	// ErrInvalid indicates files that were read, but are not a release signed for the public key.
	ErrInvalid = errors.New("verification failed")
	// ErrPublicKey indicates data that is not one ML-DSA-65 public key in PEM form.
	ErrPublicKey = errors.New("invalid ML-DSA-65 public key")
	// ErrTag indicates a tag that no release can have.
	ErrTag = errors.New("a tag is secrex- and 12 hexadecimal digits in lower case")
	// ErrUnreadable indicates a file that is missing or cannot be read.
	ErrUnreadable = errors.New("cannot be read")

	oidMLDSA65 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 3, 18}
	// A name is a single path component on every system. It never starts with a dot.
	sumLine = regexp.MustCompile(`^([0-9a-f]{64}) [ *]([A-Za-z0-9][A-Za-z0-9._-]{0,199})$`)
	// The names say nothing about the version. InfoFile does.
	releaseFile = regexp.MustCompile(`^(secrex-cli-[a-z0-9]+-[a-z0-9]+\.(tar\.gz|zip)|secrex-server-[a-z0-9]+-[a-z0-9]+|` +
		`secrex-verify-[a-z0-9]+-[a-z0-9]+(\.exe)?|release\.txt)$`)
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// parsePublicKey reads a PEM file with exactly one ML-DSA-65 public key in SPKI form.
func parsePublicKey(data []byte) (*mldsa.PublicKey, error) {
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" || len(block.Headers) > 0 || len(bytes.TrimSpace(rest)) > 0 {
		return nil, ErrPublicKey
	}
	var spki struct {
		Algorithm pkix.AlgorithmIdentifier
		Key       asn1.BitString
	}
	if rest, err := asn1.Unmarshal(block.Bytes, &spki); err != nil || len(rest) > 0 {
		return nil, ErrPublicKey
	}
	if !spki.Algorithm.Algorithm.Equal(oidMLDSA65) || len(spki.Algorithm.Parameters.FullBytes) > 0 ||
		len(spki.Key.Bytes) != mldsa.MLDSA65PublicKeySize || spki.Key.BitLength != 8*mldsa.MLDSA65PublicKeySize {
		return nil, ErrPublicKey
	}
	key, err := mldsa.NewPublicKey(mldsa.MLDSA65(), spki.Key.Bytes)
	if err != nil {
		return nil, ErrPublicKey
	}
	return key, nil
}

// open opens a regular file in dir. A symlink is not one.
func open(dir, name string) (*os.File, error) {
	path := filepath.Join(dir, name)
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s %w", name, ErrUnreadable)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s %w", name, ErrUnreadable)
	}
	if after, err := f.Stat(); err != nil || !os.SameFile(before, after) {
		_ = f.Close()
		return nil, fmt.Errorf("%s %w", name, ErrUnreadable)
	}
	return f, nil
}

// readFile returns the content of a file, and at most limit+1 bytes of a larger one.
func readFile(dir, name string, limit int64) ([]byte, error) {
	f, err := open(dir, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s %w", name, ErrUnreadable)
	}
	return data, nil
}

type entry struct {
	name string
	sum  string
}

func parseSums(data []byte) ([]entry, error) {
	text, ok := strings.CutSuffix(string(data), "\n")
	if !ok {
		return nil, invalid("%s does not end with a line break", SumsFile)
	}
	var entries []entry
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		match := sumLine.FindStringSubmatch(line)
		if match == nil {
			return nil, invalid("line %d of %s is not a SHA-256 and a plain file name", i+1, SumsFile)
		}
		if !releaseFile.MatchString(match[2]) {
			return nil, invalid("%s in %s is not the name of a file of a release", match[2], SumsFile)
		}
		if seen[match[2]] {
			return nil, invalid("%s lists a file twice", SumsFile)
		}
		seen[match[2]] = true
		entries = append(entries, entry{name: match[2], sum: match[1]})
	}
	return entries, nil
}

func hashFile(dir, name string) (string, error) {
	f, err := open(dir, name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%s %w", name, ErrUnreadable)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyFiles checks the release with this tag in dir: some of the files in SumsFile, or all of them without files. Nothing
// in SumsFile is used before its signature has been verified. Then InfoFile must belong to the tag, and each of the files must
// be listed, exist, and have the listed SHA-256. It returns the names of the files, without InfoFile if it is not one of them.
func VerifyFiles(publicKey []byte, dir, tag string, files []string) ([]string, error) {
	entries, _, err := signedRelease(publicKey, dir, tag)
	if err != nil {
		return nil, err
	}
	if len(files) > 0 {
		if entries, err = selectEntries(entries, files); err != nil {
			return nil, err
		}
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		sum, err := hashFile(dir, entry.name)
		if err != nil {
			return nil, err
		}
		if sum != entry.sum {
			return nil, wrongSum(entry.name)
		}
		names[i] = entry.name
	}
	return names, nil
}

// VerifyInfo returns what the release with this tag in dir says about itself. It checks the same as VerifyFiles, but of the
// listed files only InfoFile.
func VerifyInfo(publicKey []byte, dir, tag string) (Info, error) {
	_, info, err := signedRelease(publicKey, dir, tag)
	return info, err
}

func wrongSum(name string) error {
	return invalid("the SHA-256 of %s is not the one in %s", name, SumsFile)
}

// signedRelease returns the content of SumsFile and of InfoFile. The signature of SumsFile must be valid. Only InfoFile shows
// which release was signed, so it must be listed with its SHA-256 and have the commit of the tag.
func signedRelease(publicKey []byte, dir, tag string) ([]entry, Info, error) {
	if !IsReleaseTag(tag) {
		return nil, Info{}, ErrTag
	}
	key, err := parsePublicKey(publicKey)
	if err != nil {
		return nil, Info{}, err
	}
	sums, err := readFile(dir, SumsFile, MaxSumsBytes)
	if err != nil {
		return nil, Info{}, err
	}
	if len(sums) > MaxSumsBytes {
		return nil, Info{}, invalid("%s is too large", SumsFile)
	}
	signature, err := readFile(dir, SignatureFile, SignatureBytes)
	if err != nil {
		return nil, Info{}, err
	}
	if len(signature) != SignatureBytes {
		return nil, Info{}, invalid("%s does not have the size of an ML-DSA-65 signature (%d bytes)", SignatureFile, SignatureBytes)
	}
	if err := mldsa.Verify(key, sums, signature, &mldsa.Options{Context: signatureContext}); err != nil {
		return nil, Info{}, invalid("%s is not a valid signature of %s", SignatureFile, SumsFile)
	}

	entries, err := parseSums(sums)
	if err != nil {
		return nil, Info{}, err
	}
	i := slices.IndexFunc(entries, func(e entry) bool { return e.name == InfoFile })
	if i < 0 {
		return nil, Info{}, invalid("%s does not list %s", SumsFile, InfoFile)
	}
	data, err := readFile(dir, InfoFile, MaxInfoBytes)
	if err != nil {
		return nil, Info{}, err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != entries[i].sum {
		return nil, Info{}, wrongSum(InfoFile)
	}
	info, err := parseInfo(data, tag)
	return entries, info, err
}

// selectEntries returns the entry of each file once, in the order of files.
func selectEntries(entries []entry, files []string) ([]entry, error) {
	var selected []entry
	for _, file := range files {
		i := slices.IndexFunc(entries, func(e entry) bool { return e.name == file })
		if i < 0 {
			return nil, invalid("%s does not list %q", SumsFile, file)
		}
		if !slices.Contains(selected, entries[i]) {
			selected = append(selected, entries[i])
		}
	}
	return selected, nil
}
