// Package tokenstore keeps one API token per Secrex host in the user's configuration directory.
package tokenstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"runtime"

	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const maxRecordBytes int64 = 4096

var (
	// ErrCorrupt indicates a stored token record is malformed or belongs to another origin.
	ErrCorrupt = errors.New("stored API token record is corrupted")
	// ErrNoConfigDir indicates the user's configuration directory cannot be determined.
	ErrNoConfigDir = errors.New("cannot determine the user configuration directory")
)

type record struct {
	Origin string `json:"origin"`
	Token  string `json:"token"`
}

// ConfigDir returns the directory for everything that Secrex keeps, <user config dir>/secrex. If the
// environment does not identify the user config dir (for example HOME is unset under cron), it falls back to
// the account's home directory so that a saved file is still found.
func ConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(base) {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil || !filepath.IsAbs(home) {
			u, userErr := user.Current()
			if userErr != nil || !filepath.IsAbs(u.HomeDir) {
				return "", ErrNoConfigDir
			}
			home = u.HomeDir
		}
		switch runtime.GOOS {
		case "windows":
			base = filepath.Join(home, "AppData", "Roaming")
		case "darwin":
			base = filepath.Join(home, "Library", "Application Support")
		default:
			base = filepath.Join(home, ".config")
		}
	}
	return filepath.Join(base, "secrex"), nil
}

// Dir returns the token directory, <user config dir>/secrex/tokens.
func Dir() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tokens"), nil
}

// fileName hashes the origin so that long hosts and Windows device names (con.example.com) are safe.
func fileName(origin string) string {
	sum := sha256.Sum256([]byte(origin))
	return hex.EncodeToString(sum[:]) + ".json"
}

// locate returns the canonical origin and the directory and file name of its token record.
func locate(rawOrigin string) (origin, dir, name string, err error) {
	origin, err = protocol.ValidateOrigin(rawOrigin)
	if err != nil {
		return "", "", "", err
	}
	dir, err = Dir()
	if err != nil {
		return "", "", "", err
	}
	return origin, dir, fileName(origin), nil
}

// Prepare creates the token directory if necessary and verifies that Save can write there. It returns the token that Save
// would replace, or "" if there is none or its record is corrupted.
func Prepare(rawOrigin string) (string, error) {
	_, dir, _, err := locate(rawOrigin)
	if err != nil {
		return "", err
	}
	if err := filesafe.CreatePrivateDir(dir); err != nil {
		return "", err
	}
	if err := filesafe.ProbeDir(dir); err != nil {
		return "", err
	}
	token, err := Load(rawOrigin)
	if errors.Is(err, ErrCorrupt) || errors.Is(err, filesafe.ErrInputTooLarge) {
		return "", nil
	}
	return token, err
}

// Save stores token for exactly this origin, replacing any previous token.
func Save(rawOrigin, token string) error {
	if !protocol.IsValidAPIToken(token) {
		return errors.New("invalid API token format")
	}
	origin, dir, name, err := locate(rawOrigin)
	if err != nil {
		return err
	}
	data, err := json.Marshal(record{Origin: origin, Token: token})
	if err != nil {
		return errors.New("failed to encode API token record")
	}
	defer clear(data)
	return filesafe.ReplacePrivateFile(dir, name, data)
}

// Load returns the token stored for exactly this origin, or "" if none is stored.
// Any other condition (unreadable, symlinked, or corrupted record) is an error.
func Load(rawOrigin string) (string, error) {
	origin, dir, name, err := locate(rawOrigin)
	if err != nil {
		return "", err
	}
	data, err := filesafe.ReadPrivateFile(dir, name, maxRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer clear(data)
	var rec record
	// The decode error is dropped on purpose: it may quote file contents.
	if json.Unmarshal(data, &rec) != nil || rec.Origin != origin || !protocol.IsValidAPIToken(rec.Token) {
		return "", ErrCorrupt
	}
	return rec.Token, nil
}

// Delete removes the token record for this origin, even a corrupted one, and reports whether it existed.
func Delete(rawOrigin string) (bool, error) {
	_, dir, name, err := locate(rawOrigin)
	if err != nil {
		return false, err
	}
	return filesafe.RemovePrivateFile(dir, name)
}
