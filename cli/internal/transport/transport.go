// Package transport sends the requests of the CLI over HTTPS.
package transport

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const (
	// DefaultConnectTimeout is the time for DNS, TCP, a proxy, and TLS together.
	DefaultConnectTimeout = 15 * time.Second
	// DefaultMaxTime is the time for the whole request.
	DefaultMaxTime = 120 * time.Second
	// DefaultMaxResponseBytes caps the HTTP response body.
	DefaultMaxResponseBytes int64 = 9437184
)

var (
	// ErrRedirectBlocked indicates the server returned a 3xx redirect while redirects are forbidden.
	ErrRedirectBlocked = errors.New("HTTP redirects are forbidden")
	// ErrResponseTooLarge indicates the response body exceeded the safety cap.
	ErrResponseTooLarge = errors.New("HTTP response exceeded size limit")
)

// Request represents a request to a Secrex API endpoint: a JSON POST request, GET without a Body, or DELETE.
type Request struct {
	Origin string
	Path   string
	Body   []byte
	// Delete makes this a DELETE request. Body must be nil then.
	Delete         bool
	RevokeVerifier string
	// APIToken is an API token. protocol.CheckEndpoint says where it is permitted.
	APIToken string
	// KeyCheck is the check value of a preset key. It is only permitted for creating secrets, together with
	// APIToken, and as confidential as the token.
	KeyCheck string
	// AcceptAttachment tells the server that the caller can receive an attachment separately from the body.
	// Without it, the server refuses to open such a secret. It is only permitted for claiming.
	AcceptAttachment bool
	// MaxResponseBytes lowers the limit for the response body. 0 means the limit of the transport.
	MaxResponseBytes int64
	// ReadRetryAfter sets RetryAfter in the response.
	ReadRetryAfter bool
}

func (r Request) method() string {
	switch {
	case r.Delete:
		return "DELETE"
	case r.Body != nil:
		return "POST"
	}
	return "GET"
}

// Response represents the HTTP status code and body returned by a Secrex endpoint.
type Response struct {
	StatusCode int
	Body       []byte
	// RetryAfter is how long the server asks to wait, or 0 if it does not say or Request.ReadRetryAfter is not set.
	RetryAfter time.Duration
}

// Transport executes HTTPS requests.
type Transport interface {
	Do(ctx context.Context, req Request) (Response, error)
}

// Error describes a failed request. Neither Message nor Err has any part of the URL, which contains the ID of a secret or
// a code, or of a header.
type Error struct {
	Message string
	Err     error
	// NotSent reports that there was no complete TLS connection to the server, so that it got nothing of the request.
	NotSent bool
	// StatusCode is the HTTP status that arrived before the transfer broke off, or 0.
	StatusCode int
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "transport error"
}

func (e *Error) Unwrap() error {
	return e.Err
}

func checkCredentials(req Request) error {
	if req.Delete && req.Body != nil {
		return errors.New("a DELETE request cannot have a body")
	}
	tokenUse, ok := protocol.CheckEndpoint(req.method(), req.Path)
	if !ok {
		return errors.New("this method is not permitted for this API path")
	}
	if req.RevokeVerifier != "" {
		if req.Path != protocol.CreatePath {
			return errors.New("X-Secrex-Revoke-Verifier header is only permitted on secret creation")
		}
		if !crypto.IsValidToken32(req.RevokeVerifier) {
			return errors.New("invalid X-Secrex-Revoke-Verifier header value")
		}
	}
	switch {
	case tokenUse == protocol.AccountToken:
		if !protocol.IsValidAPIToken(req.APIToken) {
			return errors.New("this request requires an API token")
		}
	case req.APIToken == "":
	case tokenUse == protocol.NoToken:
		return errors.New("this request must not have an API token")
	case !protocol.IsValidAPIToken(req.APIToken):
		return errors.New("invalid API token format")
	}
	if req.KeyCheck != "" {
		if req.Path != protocol.CreatePath || req.APIToken == "" {
			return errors.New("X-Secrex-Key-Check header is only permitted on secret creation with an API token")
		}
		if !crypto.IsValidToken32(req.KeyCheck) {
			return errors.New("invalid X-Secrex-Key-Check header value")
		}
	}
	if req.AcceptAttachment && !strings.HasSuffix(req.Path, "/claim") {
		return errors.New("X-Secrex-Attachment header is only permitted on claiming a secret")
	}
	return nil
}

// TerminationSignals lists the signals that normally end the process, except those the parent
// process asked to ignore (for example SIGHUP under nohup).
func TerminationSignals() []os.Signal {
	var sigs []os.Signal
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(sig) {
			sigs = append(sigs, sig)
		}
	}
	return sigs
}

// notifyInterrupt returns a context canceled by termination signals.
func notifyInterrupt(ctx context.Context) (context.Context, context.CancelFunc) {
	sigs := TerminationSignals()
	if len(sigs) == 0 {
		return context.WithCancel(ctx)
	}
	return signal.NotifyContext(ctx, sigs...)
}
