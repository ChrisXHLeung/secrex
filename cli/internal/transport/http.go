package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const (
	userAgent = "secrex-cli"
	// maxResponseHeaderBytes caps the header of a response.
	maxResponseHeaderBytes = 256 * 1024

	failurePrefix = "network transport error: "
)

// errNotPostQuantum indicates a TLS connection without post-quantum key agreement.
var errNotPostQuantum = errors.New("the TLS connection does not use TLS 1.3 with X25519MLKEM768")

// HTTPTransport executes HTTPS requests with the Go standard library.
type HTTPTransport struct {
	ConnectTimeout   time.Duration
	MaxTime          time.Duration
	MaxResponseBytes int64
}

// New returns an HTTPTransport with the default limits.
func New() *HTTPTransport {
	return &HTTPTransport{
		ConnectTimeout:   DefaultConnectTimeout,
		MaxTime:          DefaultMaxTime,
		MaxResponseBytes: DefaultMaxResponseBytes,
	}
}

// tlsConfig is for the server and for a proxy with https. Certificates are checked against the roots of the system.
// VerifyConnection runs at the end of every handshake, before any byte of HTTP.
func tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		VerifyConnection: func(cs tls.ConnectionState) error {
			if cs.Version == tls.VersionTLS13 && cs.CurveID == tls.X25519MLKEM768 {
				return nil
			}
			return errNotPostQuantum
		},
	}
}

// proxyRefusal is the status with which a proxy refused to connect to the server.
type proxyRefusal int

func (p proxyRefusal) Error() string {
	return fmt.Sprintf("the proxy refused the connection (HTTP %d)", int(p))
}

// redirect is the status of a response that would lead to another address.
type redirect int

func (r redirect) Error() string {
	return fmt.Sprintf("%s (HTTP %d)", ErrRedirectBlocked.Error(), int(r))
}
func (r redirect) Unwrap() error { return ErrRedirectBlocked }

// newHTTPClient returns a client for one request, which goes through proxy unless it is nil.
func newHTTPClient(proxy *url.URL) *http.Client {
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                  func(*http.Request) (*url.URL, error) { return proxy, nil },
			ProxyConnectHeader:     http.Header{"User-Agent": {userAgent}},
			TLSClientConfig:        tlsConfig(),
			Protocols:              &protocols,
			DisableKeepAlives:      true, // also means that no request is ever repeated
			DisableCompression:     true,
			MaxResponseHeaderBytes: maxResponseHeaderBytes,
			OnProxyConnectResponse: func(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
				if resp.StatusCode != http.StatusOK {
					return proxyRefusal(resp.StatusCode)
				}
				return nil
			},
		},
		CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			return redirect(next.Response.StatusCode)
		},
	}
}

// connection records how far the connection of a request got. The HTTP client reports it from several goroutines.
type connection struct {
	mu        sync.Mutex
	ready     bool // a complete TLS connection to the server
	handshake error
}

func (c *connection) state() (ready bool, handshake error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ready, c.handshake
}

func newHTTPRequest(ctx context.Context, req Request) (*http.Request, error) {
	origin, endpointURL, err := protocol.BuildEndpointURL(req.Origin, req.Path)
	if err != nil {
		return nil, err
	}
	if err := checkCredentials(req); err != nil {
		return nil, err
	}
	var body io.Reader
	if req.Body != nil {
		body = bytes.NewReader(req.Body)
	}
	out, err := http.NewRequestWithContext(ctx, req.method(), endpointURL, body)
	if err != nil {
		return nil, errors.New("failed to prepare the request")
	}
	header := out.Header
	header.Set("User-Agent", userAgent)
	header.Set("Origin", origin)
	header.Set("Accept", "application/json")
	header.Set("Cache-Control", "no-store")
	if req.Body != nil {
		header.Set("Content-Type", "application/json")
	}
	if req.RevokeVerifier != "" {
		header.Set("X-Secrex-Revoke-Verifier", req.RevokeVerifier)
	}
	if req.AcceptAttachment {
		header.Set("X-Secrex-Attachment", "1")
	}
	if req.APIToken != "" {
		header.Set("Authorization", "Bearer "+req.APIToken)
	}
	if req.KeyCheck != "" {
		header.Set("X-Secrex-Key-Check", req.KeyCheck)
	}
	return out, nil
}

// Do sends the request once. These invariants hold for every request:
//   - Only validated HTTPS origins on port 443, and only the methods, paths, and uses of a token that
//     protocol.CheckEndpoint lists.
//   - Nothing of the request is sent before a TLS 1.3 connection with X25519MLKEM768 and a valid certificate exists.
//   - A redirect is an error and never followed.
//   - An error has no part of the URL or a header.
func (t *HTTPTransport) Do(ctx context.Context, req Request) (Response, error) {
	if req.APIToken != "" && req.Body != nil {
		var stop context.CancelFunc
		ctx, stop = notifyInterrupt(ctx)
		defer stop()
	}
	caller := ctx
	ctx, cancelTimeout := context.WithTimeout(ctx, positive(t.MaxTime, DefaultMaxTime))
	defer cancelTimeout()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	conn := &connection{}
	connectTimer := time.AfterFunc(positive(t.ConnectTimeout, DefaultConnectTimeout), cancel)
	defer connectTimer.Stop()
	request, err := newHTTPRequest(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) {
			connectTimer.Stop()
			conn.mu.Lock()
			defer conn.mu.Unlock()
			conn.ready = true
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			conn.mu.Lock()
			defer conn.mu.Unlock()
			conn.handshake = err
		},
	}), req)
	if err != nil {
		return Response{}, &Error{Message: err.Error(), Err: err, NotSent: true}
	}
	proxy, err := proxyFor(request.URL.Hostname())
	if err != nil {
		return Response{}, &Error{Message: failurePrefix + err.Error(), NotSent: true}
	}

	failed := func(err error, status int) error {
		ready, handshake := conn.state()
		result := &Error{NotSent: !ready, StatusCode: status}
		if caller.Err() != nil {
			result.Message, result.Err = "network request canceled or timed out", caller.Err()
			return result
		}
		if ctx.Err() != nil {
			result.Message, result.Err = failurePrefix+"request timed out", context.DeadlineExceeded
			return result
		}
		result.Message = failurePrefix + describe(err, ready, handshake, proxy != nil)
		return result
	}
	httpResponse, err := newHTTPClient(proxy).Do(request)
	if httpResponse != nil {
		defer httpResponse.Body.Close()
	}
	if err == nil && httpResponse.StatusCode >= 300 && httpResponse.StatusCode < 400 {
		err = redirect(httpResponse.StatusCode)
	}
	var blocked redirect
	if errors.As(err, &blocked) {
		return Response{}, &Error{Message: failurePrefix + blocked.Error(), Err: blocked, StatusCode: int(blocked)}
	}
	if err != nil {
		return Response{}, failed(err, 0)
	}

	limit := t.MaxResponseBytes
	if limit <= 0 {
		limit = DefaultMaxResponseBytes
	}
	if req.MaxResponseBytes > 0 && req.MaxResponseBytes < limit {
		limit = req.MaxResponseBytes
	}
	body, err := io.ReadAll(io.LimitReader(httpResponse.Body, limit+1))
	if err != nil {
		clear(body)
		return Response{}, failed(err, httpResponse.StatusCode)
	}
	if int64(len(body)) > limit {
		clear(body)
		return Response{}, &Error{Message: ErrResponseTooLarge.Error(), Err: ErrResponseTooLarge}
	}
	resp := Response{StatusCode: httpResponse.StatusCode, Body: body}
	if req.ReadRetryAfter {
		resp.RetryAfter = retryAfter(httpResponse.Header.Get("Retry-After"))
	}
	return resp, nil
}

func positive(d, fallback time.Duration) time.Duration {
	if d <= 0 {
		return fallback
	}
	return d
}

// retryAfter reads the header of the same name. Only a number of seconds counts, not a date.
func retryAfter(value string) time.Duration {
	seconds, err := strconv.ParseUint(value, 10, 31)
	if err != nil {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// describe returns the reason of a failed request. It never uses the text of err, which contains the URL.
func describe(err error, ready bool, handshake error, viaProxy bool) string {
	var certificate *tls.CertificateVerificationError
	var refusal proxyRefusal
	var dns *net.DNSError
	switch {
	case ready:
		return "the connection was closed before the response was complete"
	case errors.As(err, &certificate):
		return "TLS certificate verification failed"
	case handshake != nil:
		return "TLS handshake failed; this CLI requires TLS 1.3 with X25519MLKEM768"
	case errors.As(err, &refusal):
		return refusal.Error()
	case errors.As(err, &dns):
		return "DNS resolution failed"
	case viaProxy:
		return "failed to connect through the proxy"
	}
	return "failed to connect to the server"
}
