package secret

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"math/big"
	"regexp"
	"strings"

	"github.com/ChrisXHLeung/secrex/server/internal/apperr"
	"github.com/ChrisXHLeung/secrex/server/internal/database"
)

const (
	// Without 0, 1, I, L and O.
	waitLetters   = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	waitCodeChars = 12
	// How long a recipient can still ask for the ID after a secret has arrived.
	readyTime = 300_000
)

var waitCode = regexp.MustCompile(`^[` + waitLetters + strings.ToLower(waitLetters) + `]{12}$`)

// The same answer whether a code never existed, is malformed, was used, was cancelled, or has expired, and for a wrong
// token.
func codeUnavailable() error { return apperr.New(404, "This code is not available.") }

// Returns the form in which codes are stored, and false for a malformed code.
func readCode(value string) (string, bool) {
	code := strings.ReplaceAll(value, "-", "")
	return strings.ToUpper(code), waitCode.MatchString(code)
}

func showCode(code string) string { return code[:4] + "-" + code[4:8] + "-" + code[8:] }

func newCode() string {
	code := make([]byte, waitCodeChars)
	for i := range code {
		// Has no bias towards some of the letters.
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(waitLetters))))
		if err != nil {
			panic(err)
		}
		code[i] = waitLetters[n.Int64()]
	}
	return string(code)
}

func waitTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// wait is a recipient who waits for a secret.
type wait struct {
	code, publicKey string
	expiresAt       int64
}

// Never log codes or tokens. Like all functions with a transaction here, this one must run inside commit().
func createWait(tx *sql.Tx, publicKey, token string, lifetime, now, maxWaits int64) (wait, error) {
	if err := sweepWaits(tx, now); err != nil {
		return wait{}, err
	}
	count, err := database.Count(tx, "SELECT count(*) FROM secrex_wait")
	if err != nil {
		return wait{}, err
	}
	if count >= maxWaits {
		return wait{}, atCapacity()
	}
	w := wait{publicKey: publicKey, expiresAt: now + lifetime}
	for {
		w.code = newCode()
		added, err := database.Change(tx, "INSERT INTO secrex_wait VALUES (?, ?, ?, ?, NULL) ON CONFLICT DO NOTHING",
			w.code, waitTokenHash(token), publicKey, w.expiresAt)
		if err != nil || added > 0 {
			return w, err
		}
	}
}

// findOpenWait finds a code for which a secret can still be created.
func findOpenWait(tx *sql.Tx, code string, now int64) (wait, error) {
	w := wait{code: code}
	found, err := database.Row(tx, []any{&w.publicKey, &w.expiresAt},
		"SELECT public_key, expires_at FROM secrex_wait WHERE code=? AND secret_id IS NULL AND expires_at>?", code, now)
	if err == nil && !found {
		err = codeUnavailable()
	}
	return w, err
}

// takeWait assigns a secret, which must exist already, to an open record.
func takeWait(tx *sql.Tx, code, id string, now int64) error {
	changed, err := database.Change(tx, `
		UPDATE secrex_wait SET secret_id=?, expires_at=max(expires_at, ?)
		WHERE code=? AND secret_id IS NULL AND expires_at>?`, id, now+readyTime, code, now)
	if err == nil && changed == 0 {
		err = codeUnavailable()
	}
	return err
}

// findOwnWait returns the ID of the secret that has arrived for the record that the token belongs to. A record whose secret
// is no longer unread counts as gone, even before it is deleted.
func findOwnWait(tx *sql.Tx, code, token string, now int64) (sql.NullString, error) {
	var hash []byte
	var id sql.NullString
	found, err := database.Row(tx, []any{&hash, &id}, `
		SELECT w.token_hash, w.secret_id FROM secrex_wait w
		LEFT JOIN secrex_payload p ON p.id=w.secret_id
		WHERE w.code=?1 AND w.expires_at>?2
			AND (w.secret_id IS NULL OR (p.session_hash IS NULL AND p.pending_until>?2))`, code, now)
	if err == nil && (!found || subtle.ConstantTimeCompare(hash, waitTokenHash(token)) != 1) {
		err = codeUnavailable()
	}
	return id, err
}

func cancelWait(tx *sql.Tx, code, token string, now int64) error {
	if _, err := findOwnWait(tx, code, token, now); err != nil {
		return err
	}
	return database.Exec(tx, "DELETE FROM secrex_wait WHERE code=?", code)
}

func sweepWaits(tx *sql.Tx, now int64) error {
	return database.Exec(tx, "DELETE FROM secrex_wait WHERE expires_at<=?", now)
}
