// Package pinstore keeps the fingerprints of the public keys that the user has confirmed for an email address. Each
// address on each Secrex host has a file of its own in the user's configuration directory. Nothing in it is ever sent.
package pinstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/tokenstore"
)

const (
	maxRecordBytes int64 = 16 * 1024
	// maxFingerprints is far above the number of keys that one address can have.
	maxFingerprints = 100
	fileSuffix      = ".json"
)

// ErrCorrupt indicates a record that is malformed or belongs to another address or host. It never counts as no record.
var ErrCorrupt = errors.New("the saved fingerprint record is damaged")

// Record holds the confirmed fingerprints of one address, in the form of protocol.Fingerprint.
type Record struct {
	Origin       string   `json:"origin"`
	Email        string   `json:"email"`
	Fingerprints []string `json:"fingerprints"`
}

func (r Record) valid() bool {
	origin, err := protocol.ValidateOrigin(r.Origin)
	if err != nil || origin != r.Origin || protocol.ValidateEmail(r.Email) != nil || protocol.NormalizeEmail(r.Email) != r.Email ||
		len(r.Fingerprints) < 1 || len(r.Fingerprints) > maxFingerprints {
		return false
	}
	for _, fingerprint := range r.Fingerprints {
		if !protocol.IsFingerprint(fingerprint) {
			return false
		}
	}
	return true
}

func directory() (string, error) {
	dir, err := tokenstore.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pins"), nil
}

// fileName hashes the origin and the address, so that every address is a safe name. An origin has no line break.
func fileName(origin, email string) string {
	sum := sha256.Sum256([]byte(origin + "\n" + email))
	return hex.EncodeToString(sum[:]) + fileSuffix
}

// locate returns the canonical form of the origin and the address, and where their record is.
func locate(rawOrigin, rawEmail string) (origin, email, dir string, err error) {
	if origin, err = protocol.ValidateOrigin(rawOrigin); err != nil {
		return "", "", "", err
	}
	if err = protocol.ValidateEmail(rawEmail); err != nil {
		return "", "", "", err
	}
	if dir, err = directory(); err != nil {
		return "", "", "", err
	}
	return origin, protocol.NormalizeEmail(rawEmail), dir, nil
}

func read(dir, name string) (Record, error) {
	data, err := filesafe.ReadPrivateFile(dir, name, maxRecordBytes)
	if errors.Is(err, filesafe.ErrInputTooLarge) {
		return Record{}, ErrCorrupt
	}
	if err != nil {
		return Record{}, err
	}
	var record Record
	if json.Unmarshal(data, &record) != nil || !record.valid() || fileName(record.Origin, record.Email) != name {
		return Record{}, ErrCorrupt
	}
	return record, nil
}

// Load returns the confirmed fingerprints for this address on this host, or nil if there is no record. Any other condition
// (unreadable, symlinked, or damaged record) is an error.
func Load(rawOrigin, rawEmail string) ([]string, error) {
	origin, email, dir, err := locate(rawOrigin, rawEmail)
	if err != nil {
		return nil, err
	}
	record, err := read(dir, fileName(origin, email))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return record.Fingerprints, err
}

// Save replaces the record for this address on this host.
func Save(rawOrigin, rawEmail string, fingerprints []string) error {
	origin, email, dir, err := locate(rawOrigin, rawEmail)
	if err != nil {
		return err
	}
	set := slices.Clone(fingerprints)
	slices.Sort(set)
	record := Record{Origin: origin, Email: email, Fingerprints: slices.Compact(set)}
	if !record.valid() {
		return errors.New("invalid fingerprints")
	}
	data, err := json.Marshal(record)
	if err != nil {
		return errors.New("failed to encode the fingerprint record")
	}
	return filesafe.ReplacePrivateFile(dir, fileName(origin, email), data)
}

// Delete removes the record for this address on this host, even a damaged one, and reports whether it existed.
func Delete(rawOrigin, rawEmail string) (bool, error) {
	origin, email, dir, err := locate(rawOrigin, rawEmail)
	if err != nil {
		return false, err
	}
	return filesafe.RemovePrivateFile(dir, fileName(origin, email))
}

// List returns the records for this host, sorted by address. damaged holds the paths of the files that are not a record.
func List(rawOrigin string) (records []Record, damaged []string, err error) {
	origin, err := protocol.ValidateOrigin(rawOrigin)
	if err != nil {
		return nil, nil, err
	}
	dir, err := directory()
	if err != nil {
		return nil, nil, err
	}
	names, err := filesafe.ListPrivateDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		if !strings.HasSuffix(name, fileSuffix) {
			continue
		}
		record, err := read(dir, name)
		switch {
		case errors.Is(err, os.ErrNotExist): // deleted in the meantime
		case err != nil:
			damaged = append(damaged, filepath.Join(dir, name))
		case record.Origin == origin:
			records = append(records, record)
		}
	}
	slices.SortFunc(records, func(a, b Record) int { return strings.Compare(a.Email, b.Email) })
	return records, damaged, nil
}
