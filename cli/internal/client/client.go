package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const maxServerErrorLen = 200

// ServerError represents an HTTP 4xx/5xx business or state error returned by the open-source or the closed-source server.
type ServerError struct {
	StatusCode int
	Message    string
	// Code is the machine-readable reason, such as "not_found". It is empty if the server sent a sentence.
	Code string
	// RetryAfter is how long the server asks to wait, or 0 if that is not known.
	RetryAfter time.Duration
	// Skew says whether a version difference may be the reason.
	Skew Skew
}

// VersionSkew is for SkewOf.
func (e *ServerError) VersionSkew() Skew { return e.Skew }

func (e *ServerError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("server error (HTTP %d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("server error (HTTP %d)", e.StatusCode)
}

// unavailableMessage is the answer of both the open-source and the closed-source server to a claim
// with a wrong password or for a secret that cannot be opened. They do not say which of the two it is.
const unavailableMessage = "This secret is unavailable or the share password is incorrect."

// IsUnavailable reports whether the server clearly refused a claim, without opening the secret,
// because the credential is wrong or the secret is unavailable. Any other 404, for example from a
// proxy, does not count.
func IsUnavailable(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 404 && serverErr.Message == unavailableMessage
}

// IsPresetKeyMismatch reports whether the server refused to create a secret because its key is not one of
// the account's preset keys.
func IsPresetKeyMismatch(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 403 && serverErr.Code == "preset_key_mismatch"
}

// IsPresetKeyLimit reports whether the server refused to create a secret after too many wrong preset keys.
func IsPresetKeyLimit(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 429 && serverErr.Code == "preset_key_limit"
}

// Client implements the Secrex v1 client lifecycle over an injected Transport.
type Client struct {
	Transport transport.Transport
}

// New creates a Client using the provided Transport (defaulting to transport.New if nil).
func New(t transport.Transport) *Client {
	if t == nil {
		t = transport.New()
	}
	return &Client{Transport: t}
}

func (c *Client) transport() transport.Transport {
	if c != nil && c.Transport != nil {
		return c.Transport
	}
	return transport.New()
}

// SendInput holds inputs for creating a new encrypted Secrex secret.
type SendInput struct {
	Origin           string
	Title            string
	Text             string
	Archive          []byte // tar.gz of the attachment, or nil
	ExpiresInMinutes int
	// APIToken authenticates the sender. Empty means sending as a guest.
	APIToken string
	// Key is the preset key to encrypt with. Nil means a new random key.
	Key []byte
	// KeyCheck is set together with Key. See transport.Request.
	KeyCheck string
	// Master and RecipientEnvelope are set together for a secret that the recipient opens with a private key.
	// The envelope is the master secret encrypted for the recipient's public keys. Key must be nil then.
	Master            []byte
	RecipientEnvelope []byte
	// WaitCode is the code of a waiting recipient, whose public key the envelope is for, or empty.
	WaitCode string
	// RecipientEmail is the normalized address given with 'send --to', or empty. It needs an APIToken and an envelope.
	RecipientEmail string
}

// SendResult holds the share link and optional private revoke code returned by Send. Password is the random
// key, and empty if SendInput has a Key or a Master.
type SendResult struct {
	Origin     string
	ID         string
	ShareURL   string
	Password   string
	RevokeCode string
	Revocable  bool
	ExpiresAt  int64
}

// ReceiveInput holds inputs for claiming and decrypting a Secrex secret.
type ReceiveInput struct {
	Origin  string
	ID      string
	Key     []byte
	Session string
	// Master is the decrypted RecipientEnvelope and takes the place of Key.
	Master            []byte
	RecipientEnvelope []byte
}

// ReceiveResult holds the active session metadata and decrypted bundle returned by Receive.
// Callers must wipe Bundle buffers once finished.
type ReceiveResult struct {
	Origin      string
	ID          string
	Session     string
	ExpiresAt   int64
	RemainingMs int64
	Bundle      *crypto.DecryptedBundle
	// From is the authenticated sender as the server names it, or empty. It is not checked in any way.
	From string
	// RecipientEnvelope is that of ReceiveInput. Receiving again needs it, and the server no longer has it.
	RecipientEnvelope []byte
}

// EndInput holds inputs for ending and destroying an active Secrex reading session.
type EndInput struct {
	Origin  string
	ID      string
	Session string
}

// RevokeInput holds inputs for revoking an unopened Secrex secret.
type RevokeInput struct {
	Origin string
	ID     string
	Secret string
}

// secretPattern matches API tokens, setup codes, and private keys, even if they are cut off.
var secretPattern = regexp.MustCompile(`(?i)(sx[tu]_|AGE-SECRET-KEY-)[A-Za-z0-9_-]+`)

// sanitizeServerMessage makes an error text of the server safe to show. A server must not repeat a credential, but if
// it does, the credential is left out.
func sanitizeServerMessage(raw string) string {
	raw = secretPattern.ReplaceAllString(raw, "${1}****")
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r <= 0x1f || (r >= 0x7f && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			continue
		}
		if b.Len() >= maxServerErrorLen {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func defaultStatusMessage(statusCode int) string {
	switch statusCode {
	case 400:
		return "invalid Secrex request"
	case 401:
		return "API token is missing, invalid, expired, or revoked"
	case 403:
		return "the server refused the request"
	case 404:
		return "secret is unavailable, expired, already claimed, or credential is incorrect"
	case 409:
		return "secret address already exists"
	case 410:
		return "the attachment is no longer available"
	case 413:
		return "submitted content is too large"
	case 426:
		return "this version of Secrex is too old to open this secret"
	case 429:
		return "Secrex is busy or rate limited; try again shortly"
	case 503:
		return "Secrex is temporarily at capacity"
	default:
		return "unexpected server response"
	}
}

// codeMessages explains the error codes of the closed-source server that need more than the status code.
var codeMessages = map[string]string{
	"preset_key_limit": "too many attempts with a key that is not one of your preset keys; check the key, wait a while, and try again",

	"public_key_limit": "too many requests for public keys; try again later",
	"token_scope":      "this token can only send secrets",
}

// isErrorCode reports whether an error text is a machine-readable code, such as "not_found".
func isErrorCode(text string) bool {
	for i := 0; i < len(text); i++ {
		if c := text[i]; !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '_' {
			return false
		}
	}
	return text != ""
}

func parseServerError(resp transport.Response) *ServerError {
	result := &ServerError{
		StatusCode: resp.StatusCode,
		Message:    defaultStatusMessage(resp.StatusCode),
		RetryAfter: resp.RetryAfter,
	}
	if resp.StatusCode == 426 {
		result.Skew = CLIOutdated
	}
	var errResp protocol.ErrorResponse
	if json.Unmarshal(resp.Body, &errResp) != nil {
		return result
	}
	text := sanitizeServerMessage(errResp.Error)
	switch {
	case isErrorCode(text):
		result.Code = text
		if message, ok := codeMessages[text]; ok {
			result.Message = message
			return result
		}
		// A 401 needs no code: the readable message says it all.
		if resp.StatusCode != 401 {
			result.Message += " (" + text + ")"
		}
	case text != "" && resp.StatusCode != 401:
		result.Message = text
	}
	return result
}

// Send encrypts the secret bundle locally, derives independent revoke credentials,
// and uploads only ciphertext and verifiers to POST /api/secrex/.
func (c *Client) Send(ctx context.Context, in SendInput) (SendResult, error) {
	origin, err := protocol.ValidateOrigin(in.Origin)
	if err != nil {
		return SendResult{}, err
	}
	lifetime := in.ExpiresInMinutes
	if lifetime == 0 {
		lifetime = protocol.DefaultLifetime
	}
	if !protocol.IsValidLifetimeMinutes(lifetime) {
		return SendResult{}, fmt.Errorf("%w: unsupported lifetime %d minutes", protocol.ErrInvalidLifetime, lifetime)
	}

	recipientMode := in.Master != nil || in.RecipientEnvelope != nil
	if in.WaitCode != "" && !recipientMode {
		return SendResult{}, fmt.Errorf("%w: a code needs a recipient envelope", crypto.ErrInvalidInput)
	}
	if in.RecipientEmail != "" && (in.APIToken == "" || !recipientMode || in.WaitCode != "") {
		return SendResult{}, fmt.Errorf("%w: a recipient address needs a token and a recipient envelope", crypto.ErrInvalidInput)
	}
	if recipientMode && (in.Key != nil || in.Master == nil || in.KeyCheck != "" ||
		len(in.RecipientEnvelope) == 0 || len(in.RecipientEnvelope) > crypto.MaxRecipientEnvelopeBytes) {
		return SendResult{}, fmt.Errorf("%w: invalid recipient envelope", crypto.ErrInvalidInput)
	}
	bundle := crypto.BundleInput{Title: in.Title, Text: in.Text, Archive: in.Archive}
	var sealed crypto.SealedSecret
	if recipientMode {
		sealed, err = crypto.EncryptSecretBundleWithMaster(bundle, in.Master, in.RecipientEnvelope)
	} else {
		sealed, err = crypto.EncryptSecretBundle(bundle, in.Key)
	}
	if err != nil {
		return SendResult{}, err
	}

	revokeCreds, err := crypto.GenerateRevokeCredentials(sealed.ID)
	if err != nil {
		return SendResult{}, err
	}

	reqBody, err := json.Marshal(protocol.CreateRequest{
		ID:               sealed.Payload.ID,
		Claim:            sealed.Payload.Claim,
		Body:             sealed.Payload.Body,
		BodyNonce:        sealed.Payload.BodyNonce,
		Wrapped:          sealed.Payload.Wrapped,
		WrapNonce:        sealed.Payload.WrapNonce,
		Attachment:       sealed.Payload.Attachment,
		AttachmentNonce:  sealed.Payload.AttachmentNonce,
		ExpiresInMinutes: lifetime,

		RecipientEnvelope: crypto.EncodeBase64URL(in.RecipientEnvelope),
		WaitCode:          in.WaitCode,
		RecipientEmail:    in.RecipientEmail,
	})
	if err != nil {
		return SendResult{}, fmt.Errorf("%w: failed to encode request", crypto.ErrInvalidInput)
	}
	defer crypto.Wipe(reqBody)

	resp, err := c.transport().Do(ctx, transport.Request{
		Origin:         origin,
		Path:           protocol.CreatePath,
		Body:           reqBody,
		RevokeVerifier: revokeCreds.Verifier,
		APIToken:       in.APIToken,
		KeyCheck:       in.KeyCheck,
	})
	if err != nil {
		return SendResult{}, err
	}
	if resp.StatusCode != 201 {
		return SendResult{}, parseServerError(resp)
	}

	var createResp protocol.CreateResponse
	if err := json.Unmarshal(resp.Body, &createResp); err != nil {
		return SendResult{}, &transport.Error{Message: "invalid create response from server", Err: err}
	}
	if createResp.ID != sealed.ID {
		return SendResult{}, &transport.Error{Message: "server returned mismatched secret id", Err: errors.New("id mismatch")}
	}

	res := SendResult{
		Origin:    origin,
		ID:        sealed.ID,
		ShareURL:  origin + "/secrex/" + sealed.ID,
		Password:  sealed.Password,
		Revocable: createResp.Revocable,
		ExpiresAt: createResp.ExpiresAt,
	}
	if createResp.Revocable {
		res.RevokeCode = revokeCreds.Code
	}
	return res, nil
}

// maxUnlockResponseBytes is far above the largest envelope in base64url and JSON.
const maxUnlockResponseBytes = 65536

// Unlock gets the recipient envelope of an unread secret without opening it. It returns nil if the server
// answers 404: the secret has a password, is not available, or the server is too old for recipient keys.
// Everything else that is not a valid envelope is an error.
func (c *Client) Unlock(ctx context.Context, rawOrigin, id string) ([]byte, error) {
	origin, err := protocol.ValidateOrigin(rawOrigin)
	if err != nil {
		return nil, err
	}
	if !crypto.IsValidID(id) {
		return nil, fmt.Errorf("%w: invalid secret id", crypto.ErrInvalidInput)
	}
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin:           origin,
		Path:             "/api/secrex/" + id + "/unlock",
		MaxResponseBytes: maxUnlockResponseBytes,
	})
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case 200:
	case 404:
		return nil, nil
	default:
		return nil, parseServerError(resp)
	}
	var answer protocol.UnlockResponse
	if json.Unmarshal(resp.Body, &answer) != nil {
		return nil, &transport.Error{Message: "invalid unlock response from server"}
	}
	envelope, err := crypto.DecodeBase64URLRange(answer.RecipientEnvelope, 1, crypto.MaxRecipientEnvelopeBytes)
	if err != nil {
		return nil, &transport.Error{Message: "invalid unlock response from server"}
	}
	return envelope, nil
}

// Receive claims the reading session via POST /api/secrex/<id>/claim and authenticates/decrypts
// the payload entirely in memory before returning any plaintext. If the server opened the secret but its
// content did not arrive or is damaged, the result has a Session together with the error, so that the
// caller can keep it and try again.
func (c *Client) Receive(ctx context.Context, in ReceiveInput) (ReceiveResult, error) {
	origin, err := protocol.ValidateOrigin(in.Origin)
	if err != nil {
		return ReceiveResult{}, err
	}
	if !crypto.IsValidID(in.ID) {
		return ReceiveResult{}, fmt.Errorf("%w: invalid secret id", crypto.ErrInvalidInput)
	}

	session := in.Session
	if session == "" {
		session, err = crypto.GenerateSessionToken()
		if err != nil {
			return ReceiveResult{}, err
		}
	} else if !crypto.IsValidToken32(session) {
		return ReceiveResult{}, fmt.Errorf("%w: invalid session token", protocol.ErrInvalidSessionRecord)
	}

	// The content is bound to the envelope, so one without the other can only be a mistake.
	if (in.Master != nil) != (len(in.RecipientEnvelope) > 0) {
		return ReceiveResult{}, fmt.Errorf("%w: invalid recipient envelope", crypto.ErrInvalidInput)
	}
	var keys crypto.SecretKeys
	var envelope []byte
	if in.Master != nil {
		envelope = in.RecipientEnvelope
		keys, err = crypto.DeriveMasterKeys(in.Master)
	} else {
		keys, err = crypto.DeriveSecretKeys(in.ID, in.Key)
	}
	if err != nil {
		return ReceiveResult{}, err
	}
	defer keys.Wipe()

	reqBody, err := json.Marshal(protocol.ClaimRequest{
		Claim:   keys.Claim,
		Session: session,
	})
	if err != nil {
		return ReceiveResult{}, fmt.Errorf("%w: failed to encode claim request", crypto.ErrInvalidInput)
	}
	defer crypto.Wipe(reqBody)

	opened := ReceiveResult{Origin: origin, ID: in.ID, Session: session, RecipientEnvelope: in.RecipientEnvelope}
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin:           origin,
		Path:             "/api/secrex/" + in.ID + "/claim",
		Body:             reqBody,
		AcceptAttachment: true,
	})
	if err != nil {
		var transportErr *transport.Error
		if errors.As(err, &transportErr) && transportErr.StatusCode == 200 {
			return opened, err
		}
		return ReceiveResult{}, err
	}
	if resp.StatusCode != 200 {
		return ReceiveResult{}, parseServerError(resp)
	}

	var claimResp protocol.ClaimResponse
	if err := json.Unmarshal(resp.Body, &claimResp); err != nil {
		return ReceiveResult{}, &transport.Error{Message: "invalid claim response from server", Err: err}
	}
	if claimResp.RemainingMs <= 0 {
		return ReceiveResult{}, &ServerError{StatusCode: 404, Message: "reading session has expired"}
	}

	bundle, err := crypto.DecryptSecretBundle(in.ID, keys, envelope, crypto.EncryptedPayload{
		ID:        in.ID,
		Body:      claimResp.Body,
		BodyNonce: claimResp.BodyNonce,
		Wrapped:   claimResp.Wrapped,
		WrapNonce: claimResp.WrapNonce,

		Attachment:      claimResp.Attachment,
		AttachmentNonce: claimResp.AttachmentNonce,
	})
	opened.ExpiresAt = claimResp.ExpiresAt
	if err != nil {
		if claimResp.Attachment != "" {
			return opened, err
		}
		return ReceiveResult{}, err
	}
	opened.RemainingMs = claimResp.RemainingMs
	opened.Bundle = bundle
	opened.From = claimResp.From
	return opened, nil
}

// End destroys an active claimed reading session via POST /api/secrex/<id>/end.
func (c *Client) End(ctx context.Context, in EndInput) error {
	origin, err := protocol.ValidateOrigin(in.Origin)
	if err != nil {
		return err
	}
	if !crypto.IsValidID(in.ID) {
		return fmt.Errorf("%w: invalid secret id", crypto.ErrInvalidInput)
	}
	if !crypto.IsValidToken32(in.Session) {
		return fmt.Errorf("%w: invalid session token", protocol.ErrInvalidSessionRecord)
	}

	reqBody, err := json.Marshal(protocol.EndRequest{
		Session: in.Session,
	})
	if err != nil {
		return fmt.Errorf("%w: failed to encode end request", crypto.ErrInvalidInput)
	}
	defer crypto.Wipe(reqBody)

	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin,
		Path:   "/api/secrex/" + in.ID + "/end",
		Body:   reqBody,
	})
	if err != nil {
		return err
	}
	if resp.StatusCode != 204 {
		return parseServerError(resp)
	}
	return nil
}

// Revoke cancels an unopened secret via POST /api/secrex/<id>/revoke using the sender's private revoke secret.
func (c *Client) Revoke(ctx context.Context, in RevokeInput) error {
	origin, err := protocol.ValidateOrigin(in.Origin)
	if err != nil {
		return err
	}
	if !crypto.IsValidID(in.ID) {
		return fmt.Errorf("%w: invalid secret id", crypto.ErrInvalidInput)
	}
	if !crypto.IsValidToken32(in.Secret) {
		return fmt.Errorf("%w: invalid revoke secret", protocol.ErrInvalidRevokeCode)
	}

	reqBody, err := json.Marshal(protocol.RevokeRequest{
		Revoke: in.Secret,
	})
	if err != nil {
		return fmt.Errorf("%w: failed to encode revoke request", crypto.ErrInvalidInput)
	}
	defer crypto.Wipe(reqBody)

	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin,
		Path:   "/api/secrex/" + in.ID + "/revoke",
		Body:   reqBody,
	})
	if err != nil {
		return err
	}
	if resp.StatusCode != 204 {
		return parseServerError(resp)
	}
	return nil
}
