//go:build libsqlite3

package database

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Only what requests from outside cannot show. Everything else is in tests/.

const testSchema = "CREATE TABLE item (id INTEGER PRIMARY KEY, taken_by INTEGER, note TEXT);"

func newKey(t *testing.T) string {
	t.Helper()
	bytes := make([]byte, 32)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

func parseKey(t *testing.T, value string) *Key {
	t.Helper()
	key, err := ParseKey(value)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func openTest(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.sqlite"), parseKey(t, newKey(t)), testSchema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t *testing.T, db *DB, query string, args ...any) {
	t.Helper()
	err := db.Tx(func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOneOfManyTakesARow(t *testing.T) {
	db := openTest(t)
	exec(t, db, "INSERT INTO item (id) VALUES (1)")
	const callers = 32
	var (
		group sync.WaitGroup
		start = make(chan struct{})
		won   = make(chan int, callers)
	)
	for caller := range callers {
		group.Go(func() {
			<-start
			err := db.Tx(func(tx *sql.Tx) error {
				var taken sql.NullInt64
				if err := tx.QueryRow("SELECT taken_by FROM item WHERE id=1").Scan(&taken); err != nil {
					return err
				}
				if taken.Valid {
					return nil
				}
				if _, err := tx.Exec("UPDATE item SET taken_by=? WHERE id=1", caller); err != nil {
					return err
				}
				won <- caller
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	group.Wait()
	close(won)
	var winners []int
	for caller := range won {
		winners = append(winners, caller)
	}
	if len(winners) != 1 {
		t.Fatalf("%d callers took the row, want 1", len(winners))
	}
}

func TestErrorAndPanicUndoATransaction(t *testing.T) {
	db := openTest(t)
	refused := errors.New("refused")
	insert := func(tx *sql.Tx) {
		if _, err := tx.Exec("INSERT INTO item (id) VALUES (1)"); err != nil {
			t.Error(err)
		}
	}
	if err := db.Tx(func(tx *sql.Tx) error { insert(tx); return refused }); err != refused {
		t.Fatalf("got %v, want the error of the function", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not reach the caller")
			}
		}()
		db.Tx(func(tx *sql.Tx) error { insert(tx); panic("test") })
	}()
	// Also shows that the only connection is free again.
	var count int
	if err := db.Tx(func(tx *sql.Tx) error { return tx.QueryRow("SELECT count(*) FROM item").Scan(&count) }); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("%d rows are left, want 0", count)
	}
}

// The same key and format, but no mark. Without the check, the server would use it and delete its attachments.
func TestDatabaseWithoutTheMarkIsRefusedUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "other.sqlite")
	key := newKey(t)
	if _, err := prepareFile(path); err != nil {
		t.Fatal(err)
	}
	pool, err := connect(path, parseKey(t, key), readWrite)
	if err != nil {
		t.Fatal(ErrorName(err))
	}
	if _, err := pool.Exec(testSchema); err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if db, err := Open(path, parseKey(t, key), testSchema); err != ErrForeign {
		if err == nil {
			db.Close()
		}
		t.Fatalf("got %v, want ErrForeign", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the file has changed")
	}
}

func TestOpenWipesTheKey(t *testing.T) {
	key := parseKey(t, newKey(t))
	db, err := Open(filepath.Join(t.TempDir(), "test.sqlite"), key, testSchema)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if !bytes.Equal(key.hex, make([]byte, keyChars)) {
		t.Fatal("the key is still in memory")
	}
}

// Leaves a transaction half written, as a crash does. The cache is so small that pages are written before the end.
func crash(t *testing.T, path, key string) {
	t.Helper()
	live := filepath.Join(t.TempDir(), "live.sqlite")
	if err := copyFile(live, path); err != nil {
		t.Fatal(err)
	}
	pool, err := connect(live, parseKey(t, key), readWrite)
	if err != nil {
		t.Fatal(ErrorName(err))
	}
	defer pool.Close()
	if _, err := pool.Exec("PRAGMA cache_size=1; PRAGMA cache_spill=1"); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// This changes the first page, so its old content is in the journal.
	if _, err := tx.Exec("PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("UPDATE item SET note=hex(randomblob(2000))"); err != nil {
		t.Fatal(err)
	}
	os.Remove(path)
	for _, suffix := range []string{"", "-journal"} {
		if err := copyFile(path+suffix, live+suffix); err != nil {
			t.Fatal(err)
		}
	}
}

func readBoth(t *testing.T, path string) [2][]byte {
	t.Helper()
	var both [2][]byte
	for i, suffix := range []string{"", "-journal"} {
		data, err := os.ReadFile(path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		both[i] = data
	}
	return both
}

func TestUnfinishedTransactionIsUndoneOnlyInAnOwnDatabase(t *testing.T) {
	const rows = "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<200) " +
		"INSERT INTO item (id, note) SELECT i, hex(randomblob(2000)) FROM n"
	path := filepath.Join(t.TempDir(), "test.sqlite")
	key := newKey(t)
	db, err := Open(path, parseKey(t, key), testSchema)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, rows)
	var before, after string
	const sum = "SELECT group_concat(substr(note, 1, 20)) FROM item"
	if err := db.pool.QueryRow(sum).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	crash(t, path, key)
	crashed := readBoth(t, path)

	refused := func(name, otherKey string, want error) {
		t.Helper()
		if db, err := Open(path, parseKey(t, otherKey), testSchema); err != want {
			if err == nil {
				db.Close()
			}
			t.Fatalf("%s: got %v, want %v", name, err, want)
		}
		for i, data := range readBoth(t, path) {
			if !bytes.Equal(data, crashed[i]) {
				t.Fatalf("%s: file %d has changed", name, i)
			}
		}
		if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), copyPrefix+"*")); len(leftovers) > 0 {
			t.Fatalf("%s: the copy is still there", name)
		}
	}
	// To this server, a database of the Node.js server looks the same as one with another key.
	refused("another key", newKey(t), ErrWrongKey)

	// The first page is damaged as well, so only the copy shows that it is an own database.
	damaged := bytes.Clone(crashed[0])
	clear(damaged[1000:2000])
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	if db, err = Open(path, parseKey(t, key), testSchema); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.pool.QueryRow(sum).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("the unfinished transaction was not undone")
	}
}
