package secret

import (
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/ChrisXHLeung/secrex/server/internal/agekey"
	"github.com/ChrisXHLeung/secrex/server/internal/apperr"
	"github.com/ChrisXHLeung/secrex/server/internal/httpx"
	"github.com/ChrisXHLeung/secrex/server/internal/js"
	"github.com/ChrisXHLeung/secrex/server/internal/limit"
)

const (
	// In milliseconds.
	minute = 60_000

	maxBodyBytes       = 65536
	maxAttachmentBytes = 5500000
	// A recipient envelope: the magic bytes, the number of entries in one byte, and the entries.
	envelopeMagic             = "SXPQ256\x01"
	envelopeHeaderBytes       = len(envelopeMagic) + 1
	envelopeEntryBytes        = 1168
	maxEnvelopeEntries        = 28
	maxRecipientEnvelopeBytes = envelopeHeaderBytes + maxEnvelopeEntries*envelopeEntryBytes
	// For fields that are checked later: exceeding their limit is a 413 and not a 400.
	unlimited = -1
)

var (
	lifetimeMinutes = []float64{15, 60, 1440, 10080}
	waitMinutes     = []float64{15, 60}
)

// canonical decodes base64url of min to max bytes, and accepts only the one form that encoding gives.
func canonical(value string, min, max int) ([]byte, bool) {
	if value == "" || max != unlimited && len(value) > (max*4+2)/3 {
		return nil, false
	}
	data, ok := js.DecodeBase64(value)
	return data, ok && len(data) >= min && (max == unlimited || len(data) <= max)
}

func isCanonical(value any, min, max int) bool {
	text, ok := value.(string)
	if ok {
		_, ok = canonical(text, min, max)
	}
	return ok
}

func invalidRequest() error { return apperr.New(http.StatusBadRequest, "Invalid Secrex request.") }

type rule struct {
	name     string
	min, max int
}

func exactly(name string, size int) rule { return rule{name, size, size} }

// readFields accepts an object with exactly these fields.
func readFields(value any, rules ...rule) (*js.Object, error) {
	object, ok := value.(*js.Object)
	if !ok || object.Len() != len(rules) {
		return nil, invalidRequest()
	}
	for _, rule := range rules {
		if field, _ := object.Get(rule.name); !isCanonical(field, rule.min, rule.max) {
			return nil, invalidRequest()
		}
	}
	return object, nil
}

func field(object *js.Object, name string) string {
	value, _ := object.Text(name)
	return value
}

// Limits are the requests per minute: of all clients for secrets, and of one client for codes.
type Limits struct {
	Create, WaitCreate, WaitLookup, WaitPoll int64
}

type api struct {
	store  *Store
	limits Limits

	mu          sync.Mutex
	windowStart int64
	creations   int64
}

// API returns the router for secrets.
func API(store *Store, limits Limits) *httpx.Router {
	a := &api{store: store, limits: limits}
	router := &httpx.Router{}
	router.Param("code", withCode)
	router.Param("id", withID)

	waits := func(perMinute int64) httpx.Handler {
		limiter := limit.New(perMinute, store.now)
		return func(c *httpx.Ctx) error {
			seconds := limiter.Take(limit.Client(c.IP()))
			if seconds == 0 {
				return nil
			}
			c.Header.Set("Retry-After", strconv.FormatInt(seconds, 10))
			return apperr.New(http.StatusTooManyRequests, "Too many requests. Try again shortly.")
		}
	}
	createWaits := waits(limits.WaitCreate)
	// "wait" is not a valid ID, so these paths never belong to a secret.
	router.Post("/wait", func(c *httpx.Ctx) error { return a.createWait(c, createWaits) })
	router.Get("/wait/:code", waits(limits.WaitLookup), a.findWait)
	router.Post("/wait/:code/poll", waits(limits.WaitPoll), a.pollWait)
	router.Post("/wait/:code/cancel", waits(limits.WaitLookup), a.cancelWait)

	router.Post("/", a.create)
	router.Get("/:id/unlock", a.unlock)
	router.Post("/:id/claim", a.claim)
	router.Post("/:id/end", a.end)
	router.Post("/:id/revoke", a.revoke)
	return router
}

func withCode(c *httpx.Ctx) error {
	code, ok := readCode(c.Param("code"))
	if !ok {
		return codeUnavailable()
	}
	c.Locals = code
	return nil
}

func withID(c *httpx.Ctx) error {
	if !isCanonical(c.Param("id"), 16, 16) {
		return apperr.New(http.StatusNotFound, "Secret not found.")
	}
	return nil
}

func (a *api) createWait(c *httpx.Ctx, count httpx.Handler) error {
	body, ok := c.Body.(*js.Object)
	if !ok {
		return invalidRequest()
	}
	minutes := any(15.0)
	if given, ok := body.Get("expiresInMinutes"); ok {
		minutes = given
	}
	input, err := readFields(body.Without("publicKey", "expiresInMinutes"), exactly("waitToken", 32))
	if err != nil {
		return err
	}
	publicKey := field(body, "publicKey")
	number, _ := minutes.(float64)
	if !slices.Contains(waitMinutes, number) || !agekey.Valid(publicKey) {
		return invalidRequest()
	}
	if err := count(c); err != nil {
		return err
	}
	wait, err := a.store.createWait(publicKey, field(input, "waitToken"), int64(number)*minute)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, js.Obj("code", showCode(wait.code), "expiresAt", wait.expiresAt))
}

func (a *api) findWait(c *httpx.Ctx) error {
	wait, err := a.store.findWait(c.Locals.(string))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, js.Obj("publicKey", wait.publicKey, "expiresAt", wait.expiresAt))
}

func (a *api) pollWait(c *httpx.Ctx) error {
	input, err := readFields(c.Body, exactly("waitToken", 32))
	if err != nil {
		return err
	}
	id, err := a.store.pollWait(c.Locals.(string), field(input, "waitToken"))
	if err != nil {
		return err
	}
	if !id.Valid {
		return c.JSON(http.StatusOK, js.Obj("status", "waiting"))
	}
	return c.JSON(http.StatusOK, js.Obj("status", "ready", "secretId", id.String))
}

func (a *api) cancelWait(c *httpx.Ctx) error {
	input, err := readFields(c.Body, exactly("waitToken", 32))
	if err != nil {
		return err
	}
	if err := a.store.cancelWait(c.Locals.(string), field(input, "waitToken")); err != nil {
		return err
	}
	return c.Status(http.StatusNoContent)
}

// Counts a secret toward the limit of all clients together.
func (a *api) countCreation(c *httpx.Ctx) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if now := a.store.now(); now-a.windowStart >= minute {
		a.windowStart, a.creations = now, 0
	}
	if a.creations >= a.limits.Create {
		c.Header.Set("Retry-After", "60")
		return apperr.New(http.StatusTooManyRequests, "Too many secrets are being created. Try again shortly.")
	}
	a.creations++
	return nil
}

func decodedLength(value string) int { return len(value) * 3 / 4 }

func (a *api) create(c *httpx.Ctx) error {
	body, ok := c.Body.(*js.Object)
	if !ok {
		return invalidRequest()
	}
	hasAttachment := body.Has("attachment") || body.Has("attachmentNonce")
	recipientEnvelope, hasRecipientEnvelope := body.Get("recipientEnvelope")
	// Only new secrets are checked. The ones that an older version stored can still be opened until they expire.
	if hasRecipientEnvelope {
		if value, ok := recipientEnvelope.(string); !ok || !isRecipientEnvelope(value) {
			return apperr.New(http.StatusBadRequest,
				"The recipient envelope is invalid or has an old format. Update the Secrex CLI and try again.")
		}
	}
	rules := []rule{
		exactly("id", 16), exactly("claim", 32), {"body", 17, unlimited}, exactly("bodyNonce", 12), exactly("wrapped", 48),
		exactly("wrapNonce", 12),
	}
	if hasAttachment {
		rules = append(rules, rule{"attachment", 17, unlimited}, exactly("attachmentNonce", 12))
	}
	if hasRecipientEnvelope {
		rules = append(rules, rule{"recipientEnvelope", 1, maxRecipientEnvelopeBytes})
	}
	input, err := readFields(body.Without("expiresInMinutes", "waitCode"), rules...)
	if err != nil {
		return err
	}
	// A preset key and recipient keys are two different ways to encrypt.
	if _, given := c.Get("X-Secrex-Key-Check"); given && hasRecipientEnvelope {
		return invalidRequest()
	}
	givenCode, hasCode := body.Get("waitCode")
	codeText, isText := givenCode.(string)
	if hasCode && (!isText || !hasRecipientEnvelope) {
		return invalidRequest()
	}
	lifetime, hasLifetime := int64(0), false
	if given, ok := body.Get("expiresInMinutes"); ok {
		minutes, _ := given.(float64)
		if !slices.Contains(lifetimeMinutes, minutes) {
			return invalidRequest()
		}
		lifetime, hasLifetime = int64(minutes)*minute, true
	}
	revokeVerifier, hasVerifier := c.Get("X-Secrex-Revoke-Verifier")
	if hasVerifier && !isCanonical(revokeVerifier, 32, 32) {
		return invalidRequest()
	}
	if decodedLength(field(input, "body")) > maxBodyBytes || decodedLength(field(input, "attachment")) > maxAttachmentBytes {
		return apperr.New(http.StatusRequestEntityTooLarge, "The submitted content is too large.")
	}
	if err := a.countCreation(c); err != nil {
		return err
	}
	code := ""
	if hasCode {
		if code, ok = readCode(codeText); !ok {
			return codeUnavailable()
		}
	}
	n := newSecret{
		id: field(input, "id"), claim: field(input, "claim"),
		envelope:   input.Without("id", "claim", "attachment", "attachmentNonce", "recipientEnvelope"),
		attachment: field(input, "attachment"), attachmentNonce: field(input, "attachmentNonce"),
		recipientEnvelope: field(input, "recipientEnvelope"), revokeVerifier: revokeVerifier, waitCode: code,
		lifetime: a.store.options.Pending,
	}
	if hasLifetime {
		n.lifetime = lifetime
	}
	expiresAt, err := a.store.create(n)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, js.Obj(
		"id", n.id, "revocable", js.If(hasVerifier, true), "expiresAt", js.If(hasLifetime, expiresAt)))
}

// Every ID without an unread secret for recipient keys gets the same answer as an ID that does not exist.
func (a *api) unlock(c *httpx.Ctx) error {
	envelope, found, err := a.store.recipientEnvelope(c.Param("id"))
	if err != nil {
		return err
	}
	if !found {
		return apperr.New(http.StatusNotFound, "Secret not found.")
	}
	return c.JSON(http.StatusOK, js.Obj("recipientEnvelope", envelope))
}

func (a *api) claim(c *httpx.Ctx) error {
	input, err := readFields(c.Body, exactly("claim", 32), exactly("session", 32))
	if err != nil {
		return err
	}
	supported, _ := c.Get("X-Secrex-Attachment")
	answer, err := a.store.claim(c.Param("id"), field(input, "claim"), field(input, "session"), supported == "1")
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, answer)
}

func (a *api) end(c *httpx.Ctx) error {
	input, err := readFields(c.Body, exactly("session", 32))
	if err != nil {
		return err
	}
	if err := a.store.end(c.Param("id"), field(input, "session")); err != nil {
		return err
	}
	return c.Status(http.StatusNoContent)
}

func (a *api) revoke(c *httpx.Ctx) error {
	input, err := readFields(c.Body, exactly("revoke", 32))
	if err != nil {
		return err
	}
	if err := a.store.revoke(c.Param("id"), field(input, "revoke")); err != nil {
		return err
	}
	return c.Status(http.StatusNoContent)
}
