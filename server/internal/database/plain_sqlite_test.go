//go:build !libsqlite3

package database

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Without the build tag, the driver brings plain SQLite, which would ignore the key.
func TestPlainSQLiteIsRefusedBeforeAFileExists(t *testing.T) {
	key, err := ParseKey("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "test.sqlite")
	if _, err := Open(path, key, ""); err != ErrNoCipher {
		t.Fatalf("got %v, want ErrNoCipher", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got %v, want no file", err)
	}
}
