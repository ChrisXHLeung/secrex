package secret

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/ChrisXHLeung/secrex/server/internal/apperr"
	"github.com/ChrisXHLeung/secrex/server/internal/database"
)

// Random names made by write(). A file has the ".tmp" ending until it is complete.
var fileName = regexp.MustCompile(`^[0-9a-f]{32}(\.tmp)?$`)

// Files without a record are left alone for this long: they may belong to an upload that is still running, also in another
// process during a deployment.
const orphanAge = 10 * time.Minute

// attachments keeps encrypted attachments as files. The database holds only a record of each one, which disappears together
// with the secret it belongs to. Never log file names or paths.
type attachments struct {
	dir      string
	maxTotal int64
	db       *database.DB

	mu       sync.Mutex
	reserved int64
}

type attachment struct {
	file, nonce string
	size        int64
}

func openAttachments(db *database.DB, dir string, maxTotal int64) (*attachments, error) {
	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		var info os.FileInfo
		if info, err = os.Lstat(dir); err == nil && !info.IsDir() {
			err = syscall.ENOTDIR
		}
	}
	if err == nil {
		err = os.Chmod(dir, 0o700)
	}
	if err != nil {
		// The original message contains the path.
		return nil, errors.New("Cannot use the attachment directory: " + apperr.Code(err))
	}
	return &attachments{dir: dir, maxTotal: maxTotal, db: db}, nil
}

// reserve claims space before anything is written, so parallel uploads cannot pass the limit together. Call release() once
// the file is recorded or removed.
func (a *attachments) reserve(size int64) (bool, error) {
	// Held during the query: an upload that is recorded in the meantime still has its space reserved then.
	a.mu.Lock()
	defer a.mu.Unlock()
	used, err := database.Get(a.db, func(tx *sql.Tx) (int64, error) {
		return database.Count(tx, "SELECT COALESCE(SUM(size_bytes), 0) FROM secrex_attachment")
	})
	if err != nil || used+a.reserved+size > a.maxTotal {
		return false, err
	}
	a.reserved += size
	return true, nil
}

func (a *attachments) release(size int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reserved -= size
}

// write returns the name of the new file once it is safely on disk.
func (a *attachments) write(data []byte) (string, error) {
	random := make([]byte, 16)
	rand.Read(random)
	name := hex.EncodeToString(random)
	temporary := name + ".tmp"
	err := a.writeFile(temporary, data)
	if err == nil {
		err = os.Rename(filepath.Join(a.dir, temporary), filepath.Join(a.dir, name))
	}
	if err == nil {
		err = a.syncDirectory()
	}
	if err != nil {
		a.remove(temporary)
		a.remove(name)
		return "", err
	}
	return name, nil
}

func (a *attachments) writeFile(name string, data []byte) error {
	file, err := os.OpenFile(filepath.Join(a.dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func (a *attachments) syncDirectory() error {
	directory, err := os.Open(a.dir)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

// Runs inside the transaction that creates the secret.
func recordAttachment(tx *sql.Tx, id string, saved *attachment) error {
	return database.Exec(tx, "INSERT INTO secrex_attachment VALUES (?, ?, ?, ?)", id, saved.file, saved.nonce, saved.size)
}

// Returns nil if the secret has none.
func findAttachment(tx *sql.Tx, id string) (*attachment, error) {
	var found attachment
	ok, err := database.Row(tx, []any{&found.file, &found.nonce, &found.size},
		"SELECT file, nonce, size_bytes FROM secrex_attachment WHERE id=?", id)
	if err != nil || !ok {
		return nil, err
	}
	return &found, nil
}

// read returns nil if the file is missing or does not have the recorded size.
func (a *attachments) read(wanted *attachment) ([]byte, error) {
	file, err := os.OpenFile(filepath.Join(a.dir, wanted.file), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err == nil {
		defer file.Close()
		var info os.FileInfo
		if info, err = file.Stat(); err == nil {
			if !info.Mode().IsRegular() || info.Size() != wanted.size {
				return nil, nil
			}
			var data []byte
			if data, err = io.ReadAll(file); err == nil {
				if int64(len(data)) != wanted.size {
					return nil, nil
				}
				return data, nil
			}
		}
	}
	if slices.Contains([]string{"ENOENT", "ELOOP", "EISDIR"}, apperr.Code(err)) {
		return nil, nil
	}
	return nil, err
}

// A file that cannot be deleted now is deleted by a later sweep.
func (a *attachments) remove(name string) {
	if err := os.Remove(filepath.Join(a.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Println("Deleting an attachment failed:", apperr.Code(err))
	}
}

// sweep deletes old files that no secret refers to. The directory is listed before the database is asked, so a file recorded
// in the meantime is kept.
func (a *attachments) sweep() {
	if err := a.removeOrphans(); err != nil {
		log.Println("Attachment cleanup failed:", apperr.Code(err))
	}
}

func (a *attachments) removeOrphans() error {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !fileName.MatchString(name) {
			continue
		}
		info, err := os.Lstat(filepath.Join(a.dir, name))
		// The time of the files, so not the clock of the store.
		if err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) < orphanAge {
			continue
		}
		known, err := database.Get(a.db, func(tx *sql.Tx) (bool, error) {
			return database.Exists(tx, "SELECT 1 FROM secrex_attachment WHERE file=?", name)
		})
		if err != nil {
			return err
		}
		if !known {
			a.remove(name)
		}
	}
	return nil
}
