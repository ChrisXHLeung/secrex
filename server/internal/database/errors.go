package database

import (
	"errors"
	"fmt"
	"syscall"

	"github.com/mattn/go-sqlite3"
)

const newDirectory = "A database of the Node.js server cannot be used; choose a new data directory."

var (
	// ErrWrongKey is also the answer for a file that is not a database, and for a database of the Node.js server, because
	// they cannot be told apart.
	ErrWrongKey = errors.New("Cannot open database: DB_ENCRYPTION_KEY is missing or incorrect. " + newDirectory)
	// ErrForeign is the answer for a database that this server did not create, although the key fits.
	ErrForeign = errors.New("Cannot open database: it was not created by this server. " + newDirectory)
	// ErrNoCipher means that the program was linked with plain SQLite, which ignores keys and writes plaintext.
	ErrNoCipher = errors.New("Cannot open database: this program was built without SQLCipher")
)

// The primary result codes of SQLite, from 1.
var codeNames = [...]string{
	"ERROR", "INTERNAL", "PERM", "ABORT", "BUSY", "LOCKED", "NOMEM", "READONLY", "INTERRUPT", "IOERR", "CORRUPT", "NOTFOUND",
	"FULL", "CANTOPEN", "PROTOCOL", "EMPTY", "SCHEMA", "TOOBIG", "CONSTRAINT", "MISMATCH", "MISUSE", "NOLFS", "AUTH", "FORMAT",
	"RANGE", "NOTADB",
}

// ErrorName returns a short name for an error that is safe to log, such as "SQLITE_BUSY". The text of an error can hold a
// path or a value, so it must not be logged.
func ErrorName(err error) string {
	var failure sqlite3.Error
	if errors.As(err, &failure) {
		if code := int(failure.Code); code >= 1 && code <= len(codeNames) {
			return "SQLITE_" + codeNames[code-1]
		}
		return "SQLITE"
	}
	var number syscall.Errno
	if errors.As(err, &number) {
		// The description of the number, without the path that the error around it has.
		return number.Error()
	}
	return "Error"
}

// Replaces any error of the driver, because its text could repeat the address with the key.
func openError(err error) error {
	var failure sqlite3.Error
	if errors.As(err, &failure) && failure.Code == sqlite3.ErrNotADB {
		return ErrWrongKey
	}
	return fmt.Errorf("Cannot open database: %s", ErrorName(err))
}
