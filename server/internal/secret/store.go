// Package secret keeps secrets until they are read, and has the API for them.
package secret

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"slices"
	"sync"
	"time"

	"github.com/ChrisXHLeung/secrex/server/internal/apperr"
	"github.com/ChrisXHLeung/secrex/server/internal/argon"
	"github.com/ChrisXHLeung/secrex/server/internal/database"
	"github.com/ChrisXHLeung/secrex/server/internal/js"
)

const (
	hashesAtOnce = 4
	// Protocol v1 domain-separation prefix kept identical to Secrex_cli for wire compatibility.
	revokeHashPrefix = "scaletag:secrex:revoke:v1:"
)

// Options of the store. Times are in milliseconds.
type Options struct {
	Pending, Session                                        int64
	MaxRecords, MaxTotalBytes, MaxAttachmentBytes, MaxWaits int64
	AttachmentDir                                           string
	// Clock is the time in milliseconds by which everything expires.
	Clock func() int64
}

// Now is the real time in milliseconds.
func Now() int64 { return time.Now().UnixMilli() }

type Store struct {
	db          *database.DB
	now         func() int64
	options     Options
	attachments *attachments
	// One slot for each hash that can run at once.
	hashes chan struct{}
}

// Open prepares the directory of the attachments and deletes what has expired.
func Open(db *database.DB, options Options) (*Store, error) {
	files, err := openAttachments(db, options.AttachmentDir, options.MaxAttachmentBytes)
	if err != nil {
		return nil, err
	}
	s := &Store{
		db: db, now: options.Clock, options: options, attachments: files, hashes: make(chan struct{}, hashesAtOnce),
	}
	return s, s.Sweep()
}

func atCapacity() error { return apperr.New(503, "Secrex is currently at capacity.") }
func unavailable() error {
	return apperr.New(404, "This secret is unavailable or the share password is incorrect.")
}

func hexDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// A transaction in which secrets can end.
type transaction struct {
	*sql.Tx
	// The attachments of the secrets that ended.
	endedFiles []string
}

// commit runs a write transaction, then deletes the attachments of the secrets that ended in it. If the transaction fails,
// those secrets still exist and nothing is deleted.
func (s *Store) commit(run func(tx *transaction) error) error {
	var tx *transaction
	err := s.db.Tx(func(plain *sql.Tx) error {
		tx = &transaction{Tx: plain}
		return run(tx)
	})
	if err != nil {
		return err
	}
	var group sync.WaitGroup
	for _, file := range tx.endedFiles {
		group.Go(func() { s.attachments.remove(file) })
	}
	group.Wait()
	return nil
}

// startHash takes one of the slots, or refuses the request at once.
func (s *Store) startHash() (release func(), err error) {
	select {
	case s.hashes <- struct{}{}:
		return func() { <-s.hashes }, nil
	default:
		return nil, apperr.New(429, "Secrex is busy. Try again shortly.")
	}
}

// newSecret is a secret to be kept. The caller has checked all values.
type newSecret struct {
	id, claim string
	// body, bodyNonce, wrapped and wrapNonce, as they were sent.
	envelope *js.Object
	// Empty without an attachment.
	attachment, attachmentNonce string
	// The optional values are empty if they are missing.
	recipientEnvelope, revokeVerifier, waitCode string
	lifetime                                    int64
}

// create returns when the secret expires.
func (s *Store) create(n newSecret) (int64, error) {
	// insert() decides. This only avoids useless work for a code that is not available.
	if n.waitCode != "" {
		if _, err := s.findWait(n.waitCode); err != nil {
			return 0, err
		}
	}
	release, err := s.startHash()
	if err != nil {
		return 0, err
	}
	verifier := func() string {
		defer release()
		return argon.Hash(n.claim)
	}()
	if n.attachment == "" {
		return s.insert(n, verifier, nil)
	}
	expiresAt, err := s.createWithAttachment(n, verifier)
	if err != nil && slices.Contains([]string{"ENOSPC", "EDQUOT", "SQLITE_FULL"}, apperr.Code(err)) {
		err = atCapacity()
	}
	return expiresAt, err
}

func (s *Store) createWithAttachment(n newSecret, verifier string) (int64, error) {
	data, _ := js.DecodeBase64(n.attachment)
	size := int64(len(data))
	reserved, err := s.attachments.reserve(size)
	if err == nil && !reserved {
		if err = s.commit(func(tx *transaction) error { return s.sweepExpired(tx, s.now()) }); err == nil {
			reserved, err = s.attachments.reserve(size)
		}
		if err == nil && !reserved {
			err = atCapacity()
		}
	}
	if err != nil {
		return 0, err
	}
	defer s.attachments.release(size)
	file, err := s.attachments.write(data)
	if err != nil {
		return 0, err
	}
	kept := false
	// Also after a panic.
	defer func() {
		if !kept {
			s.attachments.remove(file)
		}
	}()
	expiresAt, err := s.insert(n, verifier, &attachment{file: file, nonce: n.attachmentNonce, size: size})
	kept = err == nil
	return expiresAt, err
}

func (s *Store) insert(n newSecret, verifier string, saved *attachment) (int64, error) {
	envelope := js.Stringify(n.envelope)
	envelopeBytes := int64(len(envelope) + len(n.recipientEnvelope))
	var expiresAt int64
	err := s.commit(func(tx *transaction) error {
		now := s.now()
		if n.waitCode != "" {
			if _, err := findOpenWait(tx.Tx, n.waitCode, now); err != nil {
				return err
			}
		}
		if exists, err := database.Exists(tx.Tx, "SELECT 1 FROM secrex_history WHERE id=?", n.id); err != nil {
			return err
		} else if exists {
			return apperr.New(409, "This share address already exists.")
		}
		fits, err := s.fits(tx.Tx, envelopeBytes)
		if err == nil && !fits {
			if err = s.sweepExpired(tx, now); err == nil {
				fits, err = s.fits(tx.Tx, envelopeBytes)
			}
			if err == nil && !fits {
				err = atCapacity()
			}
		}
		if err != nil {
			return err
		}
		expiresAt = now + min(n.lifetime, s.options.Pending)
		if err := database.Exec(tx.Tx, "INSERT INTO secrex_history VALUES (?, ?, 'pending', NULL)", n.id, now); err != nil {
			return err
		}
		if err := database.Exec(tx.Tx, "INSERT INTO secrex_payload VALUES (?, ?, ?, ?, NULL, NULL)",
			n.id, string(envelope), verifier, expiresAt); err != nil {
			return err
		}
		if saved != nil {
			if err := recordAttachment(tx.Tx, n.id, saved); err != nil {
				return err
			}
		}
		if n.revokeVerifier != "" {
			if err := database.Exec(tx.Tx, "INSERT INTO secrex_revocation VALUES (?, ?)", n.id, n.revokeVerifier); err != nil {
				return err
			}
		}
		if n.recipientEnvelope != "" {
			if err := database.Exec(tx.Tx, "INSERT INTO secrex_recipient VALUES (?, ?)", n.id, n.recipientEnvelope); err != nil {
				return err
			}
		}
		if n.waitCode != "" {
			if err := takeWait(tx.Tx, n.waitCode, n.id, now); err != nil {
				return err
			}
		}
		return nil
	})
	return expiresAt, err
}

func (s *Store) fits(tx *sql.Tx, more int64) (bool, error) {
	var count, total int64
	_, err := database.Row(tx, []any{&count, &total}, `
		SELECT count(*), COALESCE(SUM(length(CAST(envelope AS BLOB))), 0)
			+ (SELECT COALESCE(SUM(length(envelope)), 0) FROM secrex_recipient)
		FROM secrex_payload`)
	return count < s.options.MaxRecords && total+more <= s.options.MaxTotalBytes, err
}

func (s *Store) createWait(publicKey, token string, lifetime int64) (wait, error) {
	var w wait
	err := s.commit(func(tx *transaction) error {
		var err error
		w, err = createWait(tx.Tx, publicKey, token, lifetime, s.now(), s.options.MaxWaits)
		return err
	})
	return w, err
}

// findWait returns the public key and expiry of a code for which a secret can still be created.
func (s *Store) findWait(code string) (wait, error) {
	return database.Get(s.db, func(tx *sql.Tx) (wait, error) { return findOpenWait(tx, code, s.now()) })
}

// pollWait returns the ID of the secret that has arrived, or null if none has.
func (s *Store) pollWait(code, token string) (sql.NullString, error) {
	return database.Get(s.db, func(tx *sql.Tx) (sql.NullString, error) { return findOwnWait(tx, code, token, s.now()) })
}

func (s *Store) cancelWait(code, token string) error {
	return s.commit(func(tx *transaction) error { return cancelWait(tx.Tx, code, token, s.now()) })
}

func (s *Store) finish(tx *transaction, id string, now int64, state string) error {
	file, err := findAttachment(tx.Tx, id)
	if err != nil {
		return err
	}
	if file != nil {
		tx.endedFiles = append(tx.endedFiles, file.file)
	}
	if err := database.Exec(tx.Tx, "DELETE FROM secrex_payload WHERE id=?", id); err != nil {
		return err
	}
	return database.Exec(tx.Tx, "UPDATE secrex_history SET state=?, finished_at=? WHERE id=?", state, now, id)
}

type payload struct {
	envelope, verifier string
	pendingUntil       int64
	sessionHash        sql.NullString
	sessionUntil       sql.NullInt64
}

// live returns a secret that has not ended, or nil. One that has expired ends now.
func (s *Store) live(tx *transaction, id string, now int64) (*payload, error) {
	var p payload
	found, err := database.Row(tx.Tx, []any{&p.envelope, &p.verifier, &p.pendingUntil, &p.sessionHash, &p.sessionUntil},
		"SELECT envelope, verifier, pending_until, session_hash, session_until FROM secrex_payload WHERE id=?", id)
	if err != nil || !found {
		return nil, err
	}
	until := p.pendingUntil
	if p.sessionUntil.Valid {
		until = p.sessionUntil.Int64
	}
	if until <= now {
		return nil, s.finish(tx, id, now, "expired")
	}
	return &p, nil
}

// recipientEnvelope returns the recipient envelope of an unread secret, or false for any other ID. It only reads, so a
// secret that has expired is left for the next sweep.
func (s *Store) recipientEnvelope(id string) (envelope string, found bool, err error) {
	err = s.db.Tx(func(tx *sql.Tx) error {
		envelope, found, err = database.Value[string](tx, `
			SELECT r.envelope FROM secrex_recipient r JOIN secrex_payload p ON p.id = r.id
			WHERE r.id=? AND p.session_hash IS NULL AND p.pending_until > ?`, id, s.now())
		return err
	})
	return envelope, found, err
}

// readAttachment reads the attachment of a secret before its reading session starts, so that a failure uses nothing up.
// Returns nil if it has none.
func (s *Store) readAttachment(id string, supported bool) (file *attachment, data []byte, err error) {
	find := func() (*attachment, error) {
		return database.Get(s.db, func(tx *sql.Tx) (*attachment, error) { return findAttachment(tx, id) })
	}
	if file, err = find(); err != nil || file == nil {
		return nil, nil, err
	}
	if !supported {
		return nil, nil, apperr.New(426, "Update the Secrex CLI to open this secret.")
	}
	if data, err = s.attachments.read(file); err != nil || data != nil {
		return file, data, err
	}
	// The secret may have ended while its file was being read.
	if file, err = find(); err != nil {
		return nil, nil, err
	}
	if file == nil {
		return nil, nil, unavailable()
	}
	return nil, nil, apperr.New(410, "The attachment is no longer available.")
}

// claim opens a secret and returns the answer for its reader. Only one session can open it.
func (s *Store) claim(id, claim, session string, supportsAttachments bool) (*js.Object, error) {
	digest := hexDigest(session)
	var candidate *payload
	err := s.commit(func(tx *transaction) error {
		var err error
		candidate, err = s.live(tx, id, s.now())
		return err
	})
	if err != nil {
		return nil, err
	}
	if candidate == nil || candidate.sessionHash.Valid && candidate.sessionHash.String != digest {
		return nil, unavailable()
	}
	release, err := s.startHash()
	if err != nil {
		return nil, err
	}
	matches := func() bool {
		defer release()
		return argon.Verify(candidate.verifier, claim)
	}()
	if !matches {
		return nil, unavailable()
	}
	file, data, err := s.readAttachment(id, supportsAttachments)
	if err != nil {
		return nil, err
	}

	var answer *js.Object
	err = s.commit(func(tx *transaction) error {
		// Argon2 runs outside the lock. A competing request may have won or the record may have expired, so make the
		// decision again within the write lock.
		now := s.now()
		row, err := s.live(tx, id, now)
		if err != nil || row == nil || row.verifier != candidate.verifier ||
			row.sessionHash.Valid && row.sessionHash.String != digest {
			return err
		}
		expiresAt := min(now+s.options.Session, row.pendingUntil)
		if row.sessionUntil.Valid {
			expiresAt = row.sessionUntil.Int64
		}
		if !row.sessionHash.Valid {
			if err := startReading(tx.Tx, id, digest, expiresAt); err != nil {
				return err
			}
		}
		stored, err := js.Parse(row.envelope)
		if err != nil {
			return err
		}
		answer = stored.(*js.Object)
		if file != nil {
			answer.Set("attachment", js.EncodeBase64(data))
			answer.Set("attachmentNonce", file.nonce)
		}
		answer.Set("expiresAt", expiresAt)
		answer.Set("remainingMs", expiresAt-now)
		return nil
	})
	if err == nil && answer == nil {
		err = unavailable()
	}
	return answer, err
}

func startReading(tx *sql.Tx, id, sessionHash string, expiresAt int64) error {
	if err := database.Exec(tx, "UPDATE secrex_payload SET session_hash=?, session_until=? WHERE id=?",
		sessionHash, expiresAt, id); err != nil {
		return err
	}
	for _, query := range []string{
		"DELETE FROM secrex_revocation WHERE id=?",
		"DELETE FROM secrex_recipient WHERE id=?",
		"DELETE FROM secrex_wait WHERE secret_id=?",
		"UPDATE secrex_history SET state='reading' WHERE id=?",
	} {
		if err := database.Exec(tx, query, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) revoke(id, code string) error {
	digest := sha256.Sum256([]byte(revokeHashPrefix + id + ":" + code))
	revoked := false
	err := s.commit(func(tx *transaction) error {
		now := s.now()
		row, err := s.live(tx, id, now)
		if err != nil || row == nil || row.sessionHash.Valid {
			return err
		}
		verifier, found, err := database.Value[string](tx.Tx, "SELECT verifier FROM secrex_revocation WHERE id=?", id)
		if err != nil || !found {
			return err
		}
		expected, _ := js.DecodeBase64(verifier)
		if subtle.ConstantTimeCompare(expected, digest[:]) != 1 {
			return nil
		}
		revoked = true
		return s.finish(tx, id, now, "revoked")
	})
	if err == nil && !revoked {
		err = apperr.New(404, "This secret cannot be revoked or the code is incorrect.")
	}
	return err
}

// end destroys a secret after reading. Once it has ended, any session gets the same answer.
func (s *Store) end(id, session string) error {
	digest := hexDigest(session)
	ended := false
	err := s.commit(func(tx *transaction) error {
		now := s.now()
		row, err := s.live(tx, id, now)
		if err != nil {
			return err
		}
		if row == nil {
			ended, err = database.Exists(tx.Tx, "SELECT 1 FROM secrex_history WHERE id=? AND finished_at IS NOT NULL", id)
			return err
		}
		if !row.sessionHash.Valid || row.sessionHash.String != digest {
			return nil
		}
		ended = true
		return s.finish(tx, id, now, "destroyed")
	})
	if err == nil && !ended {
		err = unavailable()
	}
	return err
}

func (s *Store) sweepExpired(tx *transaction, now int64) error {
	ids, err := database.List(tx.Tx, func(id *string) []any { return []any{id} },
		"SELECT id FROM secrex_payload WHERE pending_until <= ?1 OR session_until <= ?1", now)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.finish(tx, id, now, "expired"); err != nil {
			return err
		}
	}
	return sweepWaits(tx.Tx, now)
}

// Sweep deletes what has expired, and then the files that belong to nothing.
func (s *Store) Sweep() error {
	err := s.commit(func(tx *transaction) error { return s.sweepExpired(tx, s.now()) })
	if err == nil {
		s.attachments.sweep()
	}
	return err
}

// isRecipientEnvelope checks the form: the magic bytes, the number of entries in one byte, and the entries, all of the same
// size.
func isRecipientEnvelope(value string) bool {
	data, ok := canonical(value, envelopeHeaderBytes+envelopeEntryBytes, maxRecipientEnvelopeBytes)
	if !ok || !bytes.HasPrefix(data, []byte(envelopeMagic)) {
		return false
	}
	entries := int(data[len(envelopeMagic)])
	return entries >= 1 && entries <= maxEnvelopeEntries && len(data) == envelopeHeaderBytes+entries*envelopeEntryBytes
}
