package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const (
	// DefaultConnectTimeout is the default curl TCP/TLS connect timeout.
	DefaultConnectTimeout = 15 * time.Second
	// DefaultMaxTime is the default total curl request timeout.
	DefaultMaxTime = 60 * time.Second
	// DefaultMaxResponseBytes caps the HTTP response body read from curl stdout.
	DefaultMaxResponseBytes int64 = 5 * 1024 * 1024
	maxStderrBytes          int64 = 4096
	// bodyFileName is the request body file, relative to curl's working directory, used with an API token.
	bodyFileName = "body.json"
)

var (
	// ErrRedirectBlocked indicates the server returned a 3xx redirect while redirects are forbidden.
	ErrRedirectBlocked = errors.New("HTTP redirects are forbidden")
	// ErrResponseTooLarge indicates the response body exceeded the safety cap.
	ErrResponseTooLarge = errors.New("HTTP response exceeded size limit")
	// ErrMalformedResponse indicates curl output did not contain a valid HTTP status trailer.
	ErrMalformedResponse = errors.New("malformed curl response")
)

// Request represents a JSON POST request to a Secrex API endpoint.
type Request struct {
	Origin         string
	Path           string
	Body           []byte
	RevokeVerifier string
	// APIToken is sent as a bearer token. It is only permitted for creating and emailing secrets.
	APIToken string
	// AttachmentCheck tells the server which attachment password an email uses: a check value, or
	// NoAttachmentCheck. It is only permitted together with APIToken and as confidential as the token.
	AttachmentCheck string
}

// NoAttachmentCheck is the AttachmentCheck for a random attachment password.
const NoAttachmentCheck = "none"

// Response represents the HTTP status code and body returned by a Secrex endpoint.
type Response struct {
	StatusCode int
	Body       []byte
}

// Transport executes Secrex HTTPS POST requests.
type Transport interface {
	Do(ctx context.Context, req Request) (Response, error)
}

// Error wraps transport, TLS, timeout, and curl execution failures without exposing sensitive payloads.
type Error struct {
	Message  string
	ExitCode int
	Err      error
	// NotSent reports that the request certainly did not reach the server.
	NotSent bool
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

// CurlTransport executes Secrex HTTPS requests strictly via the system curl binary.
type CurlTransport struct {
	Binary           string
	ConnectTimeout   time.Duration
	MaxTime          time.Duration
	MaxResponseBytes int64
}

// NewCurlTransport returns a CurlTransport configured with hardened defaults.
func NewCurlTransport() *CurlTransport {
	return &CurlTransport{
		Binary:           "curl",
		ConnectTimeout:   DefaultConnectTimeout,
		MaxTime:          DefaultMaxTime,
		MaxResponseBytes: DefaultMaxResponseBytes,
	}
}

func durationSeconds(d, fallback time.Duration) int {
	if d <= 0 {
		d = fallback
	}
	sec := int(d / time.Second)
	if sec < 1 {
		sec = 1
	}
	return sec
}

// BuildCurlArgs validates the request and constructs the exact hardened curl argv slice.
// Security invariants enforced here:
//   - args[0] is ALWAYS "-q" (disables .curlrc / implicit curl config).
//   - Only validated HTTPS origins (default https://secrex.scaletag.top) on port 443.
//   - Certificate verification remains enabled (never -k/--insecure/--proxy-insecure), minimum TLS 1.2.
//   - Redirects are strictly disabled (--proto =https, --proto-redir =https for curl 8.18+ compatibility, --max-redirs 0, no -L, and 3xx responses rejected in Go).
//   - Request body is piped via stdin (--data-binary @-), never placed in argv.
//   - An API token is never placed in argv or the environment. It takes over stdin as a curl config
//     (-K -), and the body moves to a private temporary file. Such a body holds only encrypted content
//     plus, for email, the recipient address. This is preferred over a header file because older curl
//     versions only warn when "-H @file" cannot be read and would then silently send the request
//     without the token.
//   - An attachment password check value goes the same way as the token and is refused without one.
//   - Origin header matches the validated origin; Content-Type and Accept are application/json.
func BuildCurlArgs(req Request, connectTimeoutSec, maxTimeSec int) ([]string, string, error) {
	origin, endpointURL, err := protocol.BuildEndpointURL(req.Origin, req.Path)
	if err != nil {
		return nil, "", err
	}
	if connectTimeoutSec < 1 {
		connectTimeoutSec = int(DefaultConnectTimeout / time.Second)
	}
	if maxTimeSec < 1 {
		maxTimeSec = int(DefaultMaxTime / time.Second)
	}
	if req.RevokeVerifier != "" {
		if req.Path != "/api/secrex/" {
			return nil, "", errors.New("X-Secrex-Revoke-Verifier header is only permitted on secret creation")
		}
		if !crypto.IsValidToken32(req.RevokeVerifier) {
			return nil, "", errors.New("invalid X-Secrex-Revoke-Verifier header value")
		}
	}
	if req.APIToken != "" {
		if req.Path != "/api/secrex/" && !strings.HasSuffix(req.Path, "/email") {
			return nil, "", errors.New("API token is only permitted for creating and emailing secrets")
		}
		if !protocol.IsValidAPIToken(req.APIToken) {
			return nil, "", errors.New("invalid API token format")
		}
	}
	if req.AttachmentCheck != "" {
		if req.APIToken == "" {
			return nil, "", errors.New("X-Secrex-Attachment-Check header is only permitted with an API token")
		}
		if req.AttachmentCheck != NoAttachmentCheck && !crypto.IsValidToken32(req.AttachmentCheck) {
			return nil, "", errors.New("invalid X-Secrex-Attachment-Check header value")
		}
	}

	args := []string{
		"-q",
		"-sS",
		"--proto", "=https",
		"--proto-redir", "=https",
		"--max-redirs", "0",
		"--tlsv1.2",
		"--connect-timeout", strconv.Itoa(connectTimeoutSec),
		"--max-time", strconv.Itoa(maxTimeSec),
		"-X", "POST",
		"-H", "Origin: " + origin,
		"-H", "Content-Type: application/json",
		"-H", "Accept: application/json",
		"-H", "Cache-Control: no-store",
	}
	if req.RevokeVerifier != "" {
		args = append(args, "-H", "X-Secrex-Revoke-Verifier: "+req.RevokeVerifier)
	}
	bodySource := "@-"
	if req.APIToken != "" {
		args = append(args, "-K", "-")
		bodySource = "@" + bodyFileName
	}
	args = append(args,
		"--data-binary", bodySource,
		"-w", "\n%{http_code}",
		"--",
		endpointURL,
	)
	return args, endpointURL, nil
}

// ParseCurlResponse splits the body and trailing HTTP status code produced by curl -w "\n%{http_code}".
func ParseCurlResponse(raw []byte) (Response, error) {
	idx := bytes.LastIndexByte(raw, '\n')
	if idx < 0 {
		return Response{}, ErrMalformedResponse
	}
	statusStr := strings.TrimSpace(string(raw[idx+1:]))
	if len(statusStr) != 3 {
		return Response{}, ErrMalformedResponse
	}
	code, err := strconv.Atoi(statusStr)
	if err != nil || code < 100 || code > 599 {
		return Response{}, ErrMalformedResponse
	}
	if code >= 300 && code < 400 {
		return Response{}, fmt.Errorf("%w (HTTP %d)", ErrRedirectBlocked, code)
	}
	body := make([]byte, idx)
	copy(body, raw[:idx])
	return Response{
		StatusCode: code,
		Body:       body,
	}, nil
}

type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int64
	exceeded bool
}

func (lb *limitedBuffer) Write(p []byte) (int, error) {
	if lb.exceeded {
		return len(p), nil
	}
	rem := lb.limit - int64(lb.buf.Len())
	if int64(len(p)) > rem {
		if rem > 0 {
			_, _ = lb.buf.Write(p[:rem])
		}
		lb.exceeded = true
		return len(p), nil
	}
	return lb.buf.Write(p)
}

func filteredCurlEnv() []string {
	env := os.Environ()
	filtered := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(key, "CURL_HOME") {
			continue
		}
		filtered = append(filtered, kv)
	}
	return filtered
}

func summarizeCurlExit(code int) string {
	switch code {
	case 6:
		return "DNS resolution failed"
	case 7:
		return "failed to connect to Secrex server"
	case 28:
		return "request timed out"
	case 35:
		return "TLS handshake failed"
	case 47:
		return "HTTP redirect blocked"
	case 51, 60, 77, 83:
		return "TLS certificate verification failed"
	default:
		return fmt.Sprintf("curl failed with exit code %d", code)
	}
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

// failedBeforeSending reports whether a curl exit code rules out that the request was sent:
// option errors, unreadable input, DNS, connection, and TLS setup failures.
func failedBeforeSending(code int) bool {
	switch code {
	case 1, 2, 3, 4, 5, 6, 7, 26, 35, 51, 53, 54, 58, 59, 60, 66, 77, 82, 83, 90, 91:
		return true
	}
	return false
}

// Do invokes curl directly (without a shell). The JSON request body is piped via stdin, or read
// from a private temporary file when stdin carries an API token (see BuildCurlArgs).
func (t *CurlTransport) Do(ctx context.Context, req Request) (Response, error) {
	binary := t.Binary
	if binary == "" {
		binary = "curl"
	}
	connectSec := durationSeconds(t.ConnectTimeout, DefaultConnectTimeout)
	maxSec := durationSeconds(t.MaxTime, DefaultMaxTime)
	maxResp := t.MaxResponseBytes
	if maxResp <= 0 {
		maxResp = DefaultMaxResponseBytes
	}

	args, _, err := BuildCurlArgs(req, connectSec, maxSec)
	if err != nil {
		return Response{}, &Error{Message: err.Error(), Err: err, NotSent: true}
	}

	stdin := req.Body
	workDir := ""
	if req.APIToken != "" {
		// Turn interrupts into cancellation so that the temporary body file is removed.
		var stop context.CancelFunc
		ctx, stop = notifyInterrupt(ctx)
		defer stop()

		dir, cleanup, err := filesafe.WriteTempPrivateFile(bodyFileName, req.Body)
		if err != nil {
			return Response{}, &Error{Message: "failed to prepare request body file", Err: err, NotSent: true}
		}
		defer cleanup()
		workDir = dir

		config := "header = \"Authorization: Bearer " + req.APIToken + "\"\n"
		if req.AttachmentCheck != "" {
			config += "header = \"X-Secrex-Attachment-Check: " + req.AttachmentCheck + "\"\n"
		}
		stdin = []byte(config)
		defer crypto.Wipe(stdin)
	}

	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = filteredCurlEnv()
	cmd.Stdin = bytes.NewReader(stdin)
	if workDir != "" {
		// Running in the private directory keeps its path, which may contain characters that some
		// Windows curl builds cannot decode, out of argv.
		cmd.Dir = workDir
		if cmd.Err == nil && !filepath.IsAbs(cmd.Path) {
			absPath, err := filepath.Abs(cmd.Path)
			if err != nil {
				return Response{}, &Error{Message: "failed to execute curl transport", Err: err, NotSent: true}
			}
			cmd.Path = absPath
		}
	}

	// Allow 16 extra bytes for the trailing "\n%{http_code}" marker.
	stdoutBuf := &limitedBuffer{limit: maxResp + 16}
	stderrBuf := &limitedBuffer{limit: maxStderrBytes}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	runErr := cmd.Run()
	if runErr != nil {
		notStarted := cmd.Process == nil
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.Canceled) {
			return Response{}, &Error{Message: "network request canceled or timed out", Err: ctx.Err(), NotSent: notStarted}
		}
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			code := exitErr.ExitCode()
			return Response{}, &Error{
				Message:  "network transport error: " + summarizeCurlExit(code),
				ExitCode: code,
				Err:      runErr,
				NotSent:  failedBeforeSending(code),
			}
		}
		if errors.Is(runErr, exec.ErrNotFound) {
			return Response{}, &Error{
				Message: "required curl binary was not found in PATH",
				Err:     runErr,
				NotSent: true,
			}
		}
		return Response{}, &Error{
			Message: "failed to execute curl transport",
			Err:     runErr,
			NotSent: notStarted,
		}
	}

	if stdoutBuf.exceeded {
		return Response{}, &Error{
			Message: ErrResponseTooLarge.Error(),
			Err:     ErrResponseTooLarge,
		}
	}

	resp, err := ParseCurlResponse(stdoutBuf.buf.Bytes())
	if err != nil {
		return Response{}, &Error{
			Message: "network transport error: " + err.Error(),
			Err:     err,
			// A redirect response means the request itself was not carried out.
			NotSent: errors.Is(err, ErrRedirectBlocked),
		}
	}
	if int64(len(resp.Body)) > maxResp {
		return Response{}, &Error{
			Message: ErrResponseTooLarge.Error(),
			Err:     ErrResponseTooLarge,
		}
	}
	return resp, nil
}

var _ io.Writer = (*limitedBuffer)(nil)
