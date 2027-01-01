//go:build libsqlite3 && sqlite_serialize

package database

import (
	"bytes"
	"context"
	"testing"

	"github.com/mattn/go-sqlite3"
)

// In the encrypted file nothing can be found in any case. This looks at the decrypted pages, where deleted content would
// still be without secure_delete.
func TestDeletedContentIsErasedFromThePages(t *testing.T) {
	db := openTest(t)
	content := []byte("erase-me-" + newKey(t))
	pages := func() []byte {
		t.Helper()
		conn, err := db.pool.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var image []byte
		err = conn.Raw(func(driverConn any) error {
			var err error
			image, err = driverConn.(*sqlite3.SQLiteConn).Serialize("main")
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return image
	}
	exec(t, db, "INSERT INTO item (id, note) VALUES (1, 'stays'), (2, ?)", string(content))
	if !bytes.Contains(pages(), content) {
		t.Fatal("the content is not in the decrypted pages before it is deleted, so this test shows nothing")
	}
	exec(t, db, "DELETE FROM item WHERE id=2")
	if bytes.Contains(pages(), content) {
		t.Fatal("the deleted content is still in the pages")
	}
}
