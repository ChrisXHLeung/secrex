// Package database opens the encrypted database of the server.
package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/mattn/go-sqlite3"
)

// The mark in the header of every database this server creates: "SCRX". The databases of the Node.js server have none.
const applicationID = 0x53435258

// What every connection must report. The names and values are those of SQLite.
var settings = []struct{ name, value string }{
	{"busy_timeout", "3000"},
	{"journal_mode", "delete"},
	{"synchronous", "2"},
	{"secure_delete", "1"},
	{"foreign_keys", "1"},
}

const (
	readWrite = "mode=rw&_busy_timeout=3000&_journal_mode=DELETE&_synchronous=FULL&_secure_delete=on&_foreign_keys=on&_txlock=immediate"
	readOnly  = "mode=ro&_busy_timeout=3000"
	// Also reads nothing but the file itself, so an unfinished transaction beside it is left alone.
	asItIs = "mode=ro&immutable=1"
)

// DB has a single connection, so that everything happens in one order.
type DB struct {
	pool *sql.DB
}

// Open opens the database, or creates it with the given schema if there is none, and wipes the key. It refuses a database
// that this server did not create, and does not change it. Call it before anything touches the attachments, because the
// attachments of another database would look like files that nobody needs.
func Open(path string, key *Key, schema string) (*DB, error) {
	defer key.wipe()
	// First of all: plain SQLite would create a readable file.
	if err := checkCipher(); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, openError(err)
	}
	size, err := prepareFile(path)
	if err != nil {
		return nil, openError(err)
	}
	if size > 0 {
		if err := inspect(path, key); err != nil {
			return nil, err
		}
	}
	removeCopies(path)
	pool, err := connect(path, key, readWrite)
	if err != nil {
		return nil, openError(err)
	}
	db := &DB{pool: pool}
	if err := db.setUp(path, schema); err != nil {
		pool.Close()
		return nil, err
	}
	return db, nil
}

// Connect opens an existing database without any check, and wipes the key. The server never uses it: it is for cmd/dbprobe.
func Connect(path string, key *Key) (*sql.DB, error) {
	defer key.wipe()
	pool, err := connect(path, key, readWrite)
	if err != nil {
		return nil, openError(err)
	}
	return pool, nil
}

// Tx runs a function in a write transaction. An error or a panic in it changes nothing. The function must use only tx: there
// is no second connection, so any other access would wait forever. It must not hash passwords, touch files or use the
// network.
func (db *DB) Tx(run func(tx *sql.Tx) error) error {
	// "_txlock=immediate" makes this BEGIN IMMEDIATE.
	tx, err := db.pool.Begin()
	if err != nil {
		return err
	}
	// Does nothing after Commit.
	defer tx.Rollback()
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (db *DB) Close() error {
	return db.pool.Close()
}

func (db *DB) setUp(path, schema string) error {
	// With the schema of a crash during the first start there are no pages again, because that transaction was undone.
	var pages int
	if err := db.pool.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		return openError(err)
	}
	if pages == 0 {
		err := db.Tx(func(tx *sql.Tx) error {
			_, err := tx.Exec(fmt.Sprintf("PRAGMA application_id=%d;\n%s", applicationID, schema))
			return err
		})
		if err != nil {
			return openError(err)
		}
	}
	if err := checkMark(db.pool); err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return openError(err)
	}
	for _, setting := range settings {
		var value string
		if err := db.pool.QueryRow("PRAGMA " + setting.name).Scan(&value); err != nil {
			return openError(err)
		}
		if value != setting.value {
			return fmt.Errorf("Cannot open database: %s is %s instead of %s", setting.name, value, setting.value)
		}
	}
	return nil
}

func checkCipher() error {
	conn, err := (&sqlite3.SQLiteDriver{}).Open(":memory:")
	if err != nil {
		return openError(err)
	}
	pool := newPool(conn)
	defer pool.Close()
	var version string
	err = pool.QueryRow("PRAGMA cipher_version").Scan(&version)
	// Plain SQLite ignores the name and returns no row.
	if errors.Is(err, sql.ErrNoRows) || err == nil && version == "" {
		return ErrNoCipher
	}
	if err != nil {
		return openError(err)
	}
	return nil
}

// Creates the directory and an empty file if they are missing, for their owner only. Returns the size of the file.
// Does not open an existing file: closing it would drop the locks that this process has on it.
func prepareFile(path string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	info, err := os.Stat(path)
	if err == nil {
		return info.Size(), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	return 0, file.Close()
}

// inspect checks the key and the mark of an existing database. It never changes the database or the files beside it.
func inspect(path string, key *Key) error {
	err := inspectFile(path, key, readOnly)
	var failure sqlite3.Error
	if !errors.As(err, &failure) || failure.ExtendedCode != sqlite3.ErrReadonlyRollback {
		return refusal(err)
	}
	// A crash left an unfinished transaction. Undoing it would already change a database of another server, so first look at
	// the file without doing that.
	if err = inspectFile(path, key, asItIs); err == nil || errors.Is(err, ErrForeign) {
		return err
	}
	// The crash may have damaged the part that was needed. Undoing the transaction in a copy shows whose database it is.
	return refusal(inspectCopy(path, key))
}

func inspectFile(path string, key *Key, options string) error {
	pool, err := connect(path, key, options)
	if err != nil {
		return err
	}
	defer pool.Close()
	return checkMark(pool)
}

// Keeps ErrForeign, and replaces every other error.
func refusal(err error) error {
	if err == nil || errors.Is(err, ErrForeign) {
		return err
	}
	return openError(err)
}

const copyPrefix = ".secrex-check-"

// The copy is next to the database, where there is most likely enough space for it.
func inspectCopy(path string, key *Key) error {
	directory, err := os.MkdirTemp(filepath.Dir(path), copyPrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(directory)
	copied := filepath.Join(directory, "copy.sqlite")
	for _, suffix := range []string{"", "-journal"} {
		if err := copyFile(copied+suffix, path+suffix); err != nil {
			return err
		}
	}
	return inspectFile(copied, key, "mode=rw")
}

func copyFile(to, from string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	return errors.Join(err, target.Close())
}

// Deletes the copies of a server that was ended while it was checking one.
func removeCopies(path string) {
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), copyPrefix+"*"))
	for _, leftover := range leftovers {
		os.RemoveAll(leftover)
	}
}

// Returns ErrForeign or an error of the driver.
func checkMark(pool *sql.DB) error {
	var id int64
	if err := pool.QueryRow("PRAGMA application_id").Scan(&id); err != nil {
		return err
	}
	if id != applicationID {
		return ErrForeign
	}
	return nil
}

// Returns only errors of the driver. They can hold the key: never log them or pass them on.
func connect(path string, key *Key, options string) (*sql.DB, error) {
	// The driver runs statements that read the database before it calls a hook, so the key has to be in the address.
	// SQLCipher then sets it while opening. "hexkey" means these 32 bytes, as a passphrase from which it derives its keys.
	address := []byte("file:" + (&url.URL{Path: path}).EscapedPath() + "?" + options + "&hexkey=")
	full := make([]byte, 0, len(address)+len(key.hex))
	full = append(append(full, address...), key.hex...)
	// The driver keeps no part of the address. SQLCipher has copies of its own for as long as the connection is open.
	defer clear(full)
	conn, err := (&sqlite3.SQLiteDriver{}).Open(unsafe.String(&full[0], len(full)))
	if err != nil {
		return nil, err
	}
	return newPool(conn), nil
}

// A pool of exactly this connection. Nothing keeps the key, so a lost connection cannot be opened again: every later
// access fails, and the server has to be restarted.
func newPool(conn driver.Conn) *sql.DB {
	pool := sql.OpenDB(&connector{conn: conn})
	pool.SetMaxOpenConns(1)
	return pool
}

type connector struct {
	mu   sync.Mutex
	conn driver.Conn
}

func (c *connector) Connect(context.Context) (driver.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, errors.New("the database connection was lost")
	}
	conn := c.conn
	c.conn = nil
	return conn, nil
}

func (c *connector) Driver() driver.Driver {
	return &sqlite3.SQLiteDriver{}
}
