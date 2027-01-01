//go:build libsqlite3

package secret

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ChrisXHLeung/secrex/server/internal/apperr"
	"github.com/ChrisXHLeung/secrex/server/internal/argon"
	"github.com/ChrisXHLeung/secrex/server/internal/database"
	"github.com/ChrisXHLeung/secrex/server/internal/js"
	"github.com/ChrisXHLeung/secrex/server/internal/schema"
)

// Only what requests from outside cannot show. Everything else is in tests/.

const (
	now = int64(1_800_000_000_000)
	// The attachments of the tests, and how much all of them can take.
	attachmentSize = 10
	attachmentRoom = 100
)

func openTest(t *testing.T) *Store {
	t.Helper()
	random := make([]byte, 32)
	rand.Read(random)
	key, err := database.ParseKey(hex.EncodeToString(random))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "test.sqlite"), key, schema.SQL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := Open(db, Options{
		Pending: 1000, Session: 1000, MaxRecords: 100, MaxTotalBytes: 1 << 20, MaxAttachmentBytes: attachmentRoom, MaxWaits: 10,
		AttachmentDir: filepath.Join(dir, "attachments"), Clock: func() int64 { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func sample(id string) newSecret {
	return newSecret{
		id: id, claim: "claim", envelope: js.Obj("body", "x"), lifetime: 1000,
		attachment: js.EncodeBase64(make([]byte, attachmentSize)), attachmentNonce: "nonce",
	}
}

func expectFiles(t *testing.T, s *Store, count int) {
	t.Helper()
	files, err := os.ReadDir(s.attachments.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != count {
		t.Fatalf("%d files instead of %d", len(files), count)
	}
}

func TestOneOfManySessionsOpensASecret(t *testing.T) {
	s := openTest(t)
	if _, err := s.create(sample("one")); err != nil {
		t.Fatal(err)
	}
	// As many as can run at once, so that none is refused for another reason.
	errs := make([]error, hashesAtOnce)
	var group sync.WaitGroup
	for i := range errs {
		group.Go(func() { _, errs[i] = s.claim("one", "claim", string(rune('a'+i)), true) })
	}
	group.Wait()
	opened := 0
	for _, err := range errs {
		if err == nil {
			opened++
		} else if problem := (*apperr.Error)(nil); !errors.As(err, &problem) || problem.Status != 404 {
			t.Errorf("another error: %v", err)
		}
	}
	if opened != 1 {
		t.Fatalf("opened %d times", opened)
	}
}

func TestFilesAreOnlyDeletedAfterTheTransaction(t *testing.T) {
	s := openTest(t)
	if _, err := s.create(sample("one")); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("failure")
	end := func(result error) error {
		return s.commit(func(tx *transaction) error {
			if err := s.finish(tx, "one", now, "destroyed"); err != nil {
				return err
			}
			return result
		})
	}
	if err := end(failure); err != failure {
		t.Fatal(err)
	}
	expectFiles(t, s, 1)
	if _, err := s.claim("one", "claim", "session", true); err != nil {
		t.Fatal("the secret is gone: ", err)
	}
	if err := end(nil); err != nil {
		t.Fatal(err)
	}
	expectFiles(t, s, 0)
}

// The checks after the hash, which fail when something changed while it was running.
func TestRefusedSecretLeavesNothing(t *testing.T) {
	s := openTest(t)
	verifier := argon.Hash("claim")
	refused := func(name string, n newSecret, status int) {
		t.Helper()
		_, err := s.createWithAttachment(n, verifier)
		if problem := (*apperr.Error)(nil); !errors.As(err, &problem) || problem.Status != status {
			t.Errorf("%s: %v", name, err)
		}
		if s.attachments.reserved != 0 {
			t.Errorf("%s: %d bytes are still reserved", name, s.attachments.reserved)
		}
		expectFiles(t, s, 0)
	}
	taken := sample("one")
	taken.waitCode = "ABCDEFGHJKMN"
	refused("code taken", taken, 404)
	if err := s.db.Tx(func(tx *sql.Tx) error {
		return database.Exec(tx, "INSERT INTO secrex_history VALUES ('one', ?, 'destroyed', ?)", now, now)
	}); err != nil {
		t.Fatal(err)
	}
	refused("same ID", sample("one"), 409)
}

func TestUploadsAtTheSameTimeStayWithinTheLimit(t *testing.T) {
	s := openTest(t)
	var group sync.WaitGroup
	results := make([]bool, 3*attachmentRoom/attachmentSize)
	errs := make([]error, len(results))
	for i := range results {
		group.Go(func() { results[i], errs[i] = s.attachments.reserve(attachmentSize) })
	}
	group.Wait()
	accepted := 0
	for i, result := range results {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if result {
			accepted++
		}
	}
	if accepted != attachmentRoom/attachmentSize {
		t.Fatalf("accepted %d", accepted)
	}
}
