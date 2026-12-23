package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const maxServerErrorLen = 200

// ServerError represents an HTTP 4xx/5xx business or state error returned by the open-source or the closed-source server.
type ServerError struct {
	StatusCode int
	Message    string
}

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

// passwordMismatchCode is the answer to a create or email request if the API token has an attachment
// password and the request reports a different one or none.
const passwordMismatchCode = "attachment_password_mismatch"

// IsPasswordMismatch reports whether the server refused to create a secret because of the attachment password.
func IsPasswordMismatch(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 403 && serverErr.Message == passwordMismatchCode
}

// Client implements the Secrex v1 client lifecycle over an injected Transport.
type Client struct {
	Transport transport.Transport
}

// New creates a Client using the provided Transport (defaulting to CurlTransport if nil).
func New(t transport.Transport) *Client {
	if t == nil {
		t = transport.NewCurlTransport()
	}
	return &Client{Transport: t}
}

func (c *Client) transport() transport.Transport {
	if c != nil && c.Transport != nil {
		return c.Transport
	}
	return transport.NewCurlTransport()
}

// SendInput holds inputs for creating a new encrypted Secrex secret.
type SendInput struct {
	Origin           string
	Title            string
	Text             string
	Files            []crypto.BundleFileInput
	ExpiresInMinutes int
	// APIToken authenticates the sender. Empty means sending as a guest.
	APIToken string
	// AttachmentCheck is set if the secret will be emailed. See transport.Request.
	AttachmentCheck string
}

// SendResult holds the share link, password, and optional private revoke code returned by Send.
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
	Origin   string
	ID       string
	Password string
	Session  string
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

func sanitizeServerMessage(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if (r >= 0x00 && r <= 0x1f) || r == 0x7f {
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
		return "API token is missing, invalid, or revoked"
	case 403:
		return "invalid request origin"
	case 404:
		return "secret is unavailable, expired, already claimed, or credential is incorrect"
	case 409:
		return "secret address already exists"
	case 413:
		return "submitted content is too large"
	case 429:
		return "Secrex is busy or rate limited; try again shortly"
	case 503:
		return "Secrex is temporarily at capacity"
	default:
		return "unexpected server response"
	}
}

func parseServerError(resp transport.Response) error {
	msg := ""
	// A 401 body carries only the machine code "invalid_token", so the readable default is used instead.
	if len(resp.Body) > 0 && resp.StatusCode != 401 {
		var errResp protocol.ErrorResponse
		if err := json.Unmarshal(resp.Body, &errResp); err == nil {
			msg = sanitizeServerMessage(errResp.Error)
		}
	}
	if msg == "" {
		msg = defaultStatusMessage(resp.StatusCode)
	}
	return &ServerError{
		StatusCode: resp.StatusCode,
		Message:    msg,
	}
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

	sealed, err := crypto.EncryptSecretBundle(crypto.BundleInput{
		Title: in.Title,
		Text:  in.Text,
		Files: in.Files,
	})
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
		ExpiresInMinutes: lifetime,
	})
	if err != nil {
		return SendResult{}, fmt.Errorf("%w: failed to encode request", crypto.ErrInvalidInput)
	}
	defer crypto.Wipe(reqBody)

	resp, err := c.transport().Do(ctx, transport.Request{
		Origin:          origin,
		Path:            "/api/secrex/",
		Body:            reqBody,
		RevokeVerifier:  revokeCreds.Verifier,
		APIToken:        in.APIToken,
		AttachmentCheck: in.AttachmentCheck,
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

// Receive claims the reading session via POST /api/secrex/<id>/claim and authenticates/decrypts
// the payload entirely in memory before returning any plaintext.
func (c *Client) Receive(ctx context.Context, in ReceiveInput) (ReceiveResult, error) {
	origin, err := protocol.ValidateOrigin(in.Origin)
	if err != nil {
		return ReceiveResult{}, err
	}
	if !crypto.IsValidID(in.ID) {
		return ReceiveResult{}, fmt.Errorf("%w: invalid secret id", crypto.ErrInvalidInput)
	}
	if !crypto.IsValidPassword(in.Password) {
		return ReceiveResult{}, fmt.Errorf("%w: invalid share password", crypto.ErrInvalidInput)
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

	claim, err := crypto.DeriveClaim(in.ID, in.Password)
	if err != nil {
		return ReceiveResult{}, err
	}

	reqBody, err := json.Marshal(protocol.ClaimRequest{
		Claim:   claim,
		Session: session,
	})
	if err != nil {
		return ReceiveResult{}, fmt.Errorf("%w: failed to encode claim request", crypto.ErrInvalidInput)
	}
	defer crypto.Wipe(reqBody)

	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin,
		Path:   "/api/secrex/" + in.ID + "/claim",
		Body:   reqBody,
	})
	if err != nil {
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

	bundle, err := crypto.DecryptSecretBundle(in.ID, in.Password, crypto.EncryptedPayload{
		ID:        in.ID,
		Body:      claimResp.Body,
		BodyNonce: claimResp.BodyNonce,
		Wrapped:   claimResp.Wrapped,
		WrapNonce: claimResp.WrapNonce,
	})
	if err != nil {
		return ReceiveResult{}, err
	}

	return ReceiveResult{
		Origin:      origin,
		ID:          in.ID,
		Session:     session,
		ExpiresAt:   claimResp.ExpiresAt,
		RemainingMs: claimResp.RemainingMs,
		Bundle:      bundle,
	}, nil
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
