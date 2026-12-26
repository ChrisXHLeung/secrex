package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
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
	DefaultMaxTime = 120 * time.Second
	// DefaultMaxResponseBytes caps the HTTP response body read from curl stdout.
	DefaultMaxResponseBytes int64 = 9437184
	maxStderrBytes          int64 = 4096
	// bodyFileName is the request body file, relative to curl's working directory, used with an API token.
	bodyFileName = "body.json"
	// statusTrailer makes curl print the HTTP status code after the body.
	statusTrailer = "\n%{http_code}"
	// retryAfterTrailer makes curl also print the Retry-After header. Before version 7.84, curl prints the text
	// "%header{retry-after}" itself, which then counts as no header.
	retryAfterTrailer = "\n%header{retry-after}"
	// maxRetryAfterBytes is the room for that line.
	maxRetryAfterBytes int64 = 256
)

var (
	// ErrRedirectBlocked indicates the server returned a 3xx redirect while redirects are forbidden.
	ErrRedirectBlocked = errors.New("HTTP redirects are forbidden")
	// ErrResponseTooLarge indicates the response body exceeded the safety cap.
	ErrResponseTooLarge = errors.New("HTTP response exceeded size limit")
	// ErrMalformedResponse indicates curl output did not contain a valid HTTP status trailer.
	ErrMalformedResponse = errors.New("malformed curl response")
)

// Request represents a request to a Secrex API endpoint: a JSON POST request, GET without a Body, or DELETE.
type Request struct {
	Origin string
	Path   string
	Body   []byte
	// Delete makes this a DELETE request. Body must be nil then.
	Delete         bool
	RevokeVerifier string
	// APIToken is an API token or a short-lived token. protocol.CheckEndpoint says where it is permitted.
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

// IdentityRequest represents a GET request for a GitHub Actions identity token. The server at URL belongs
// to GitHub, not to Secrex, and is the only one that gets Token.
type IdentityRequest struct {
	URL   string
	Token string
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
	RequestIdentity(ctx context.Context, req IdentityRequest) (Response, error)
	// RequestGitHubKeys gets the public SSH keys of a GitHub user, one per line.
	RequestGitHubKeys(ctx context.Context, username string) (Response, error)
}

// Error wraps transport, TLS, timeout, and curl execution failures without exposing sensitive payloads.
type Error struct {
	Message  string
	ExitCode int
	Err      error
	// NotSent reports that the request certainly did not reach the server.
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

// CurlTransport executes HTTPS requests strictly via the system curl binary.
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

// baseCurlArgs returns the arguments that every request has. Security invariants enforced here:
//   - args[0] is ALWAYS "-q" (disables .curlrc / implicit curl config).
//   - Certificate verification remains enabled (never -k/--insecure/--proxy-insecure), minimum TLS 1.2.
//   - Redirects are strictly disabled (--proto =https, --proto-redir =https for curl 8.18+ compatibility, --max-redirs 0, no -L, and 3xx responses rejected in Go).
func baseCurlArgs(connectTimeoutSec, maxTimeSec int) []string {
	return []string{
		"-q",
		"-sS",
		"--proto", "=https",
		"--proto-redir", "=https",
		"--max-redirs", "0",
		"--tlsv1.2",
		"--connect-timeout", strconv.Itoa(connectTimeoutSec),
		"--max-time", strconv.Itoa(maxTimeSec),
	}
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
	case !protocol.IsValidAPIToken(req.APIToken) && !protocol.IsValidShortToken(req.APIToken):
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

// BuildCurlArgs validates the request and constructs the exact hardened curl argv slice.
// Besides those of baseCurlArgs, these security invariants are enforced here:
//   - Only validated HTTPS origins (default https://secrex.scaletag.top) on port 443.
//   - Request body is piped via stdin (--data-binary @-), never placed in argv.
//   - An API token is never placed in argv or the environment. It takes over stdin as a curl config
//     (-K -), and the body moves to a private temporary file. Such a body holds only encrypted content,
//     the recipient address for email, or a public key. This is preferred over a header file because older curl
//     versions only warn when "-H @file" cannot be read and would then silently send the request
//     without the token.
//   - Only the methods, paths, and uses of a token that protocol.CheckEndpoint lists are possible.
//   - The check value of a preset key goes the same way as the token and is refused without one.
//   - Origin header matches the validated origin; Content-Type and Accept are application/json.
func BuildCurlArgs(req Request, connectTimeoutSec, maxTimeSec int) ([]string, error) {
	origin, endpointURL, err := protocol.BuildEndpointURL(req.Origin, req.Path)
	if err != nil {
		return nil, err
	}
	if err := checkCredentials(req); err != nil {
		return nil, err
	}

	args := baseCurlArgs(connectTimeoutSec, maxTimeSec)
	if method := req.method(); method != "GET" {
		args = append(args, "-X", method)
	}
	args = append(args, "-H", "Origin: "+origin)
	if req.Body != nil {
		args = append(args, "-H", "Content-Type: application/json")
	}
	args = append(args,
		"-H", "Accept: application/json",
		"-H", "Cache-Control: no-store",
	)
	if req.RevokeVerifier != "" {
		args = append(args, "-H", "X-Secrex-Revoke-Verifier: "+req.RevokeVerifier)
	}
	if req.AcceptAttachment {
		args = append(args, "-H", "X-Secrex-Attachment: 1")
	}
	bodySource := "@-"
	if req.APIToken != "" {
		args = append(args, "-K", "-")
		bodySource = "@" + bodyFileName
	}
	if req.Body != nil {
		args = append(args, "--data-binary", bodySource)
	}
	trailer := statusTrailer
	if req.ReadRetryAfter {
		trailer = retryAfterTrailer + statusTrailer
	}
	return append(args, "-w", trailer, "--", endpointURL), nil
}

// buildIdentityArgs is BuildCurlArgs for an IdentityRequest. The token goes through stdin as a curl config.
func buildIdentityArgs(req IdentityRequest, connectTimeoutSec, maxTimeSec int) ([]string, error) {
	u, err := url.Parse(req.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("the address for GitHub Actions identity tokens must be an https URL")
	}
	if !isBearerToken(req.Token) {
		return nil, errors.New("the GitHub Actions request token has an invalid format")
	}
	return append(baseCurlArgs(connectTimeoutSec, maxTimeSec),
		"--globoff", // the URL is used as it is
		"-H", "Accept: application/json",
		"-K", "-",
		"-w", statusTrailer,
		"--",
		u.String(),
	), nil
}

// isBearerToken reports whether token has only the characters of RFC 6750, none of which is special in a
// curl config.
func isBearerToken(token string) bool {
	for i := 0; i < len(token); i++ {
		c := token[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlnum && strings.IndexByte("-._~+/=", c) < 0 {
			return false
		}
	}
	return token != ""
}

func headerConfig(name, value string) string {
	return "header = \"" + name + ": " + value + "\"\n"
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

// takeRetryAfter moves the line that retryAfterTrailer added from the body to RetryAfter. Only a number of seconds
// counts, not a date.
func takeRetryAfter(resp Response) Response {
	idx := bytes.LastIndexByte(resp.Body, '\n')
	if idx < 0 {
		return resp
	}
	seconds, err := strconv.ParseUint(strings.TrimSpace(string(resp.Body[idx+1:])), 10, 31)
	if err == nil {
		resp.RetryAfter = time.Duration(seconds) * time.Second
	}
	resp.Body = resp.Body[:idx]
	return resp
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
		return "failed to connect to the server"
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

// Do sends the request. The JSON request body is piped via stdin, or read from a private temporary file
// when stdin carries an API token (see BuildCurlArgs).
func (t *CurlTransport) Do(ctx context.Context, req Request) (Response, error) {
	connectSec, maxSec := t.timeouts()
	args, err := BuildCurlArgs(req, connectSec, maxSec)
	if err != nil {
		return Response{}, &Error{Message: err.Error(), Err: err, NotSent: true}
	}
	if req.MaxResponseBytes > 0 && (t.MaxResponseBytes <= 0 || req.MaxResponseBytes < t.MaxResponseBytes) {
		limited := *t
		limited.MaxResponseBytes = req.MaxResponseBytes
		t = &limited
	}
	if !req.ReadRetryAfter {
		return t.send(ctx, args, req)
	}
	limited := *t
	if limited.MaxResponseBytes <= 0 {
		limited.MaxResponseBytes = DefaultMaxResponseBytes
	}
	limited.MaxResponseBytes += maxRetryAfterBytes
	resp, err := limited.send(ctx, args, req)
	if err != nil {
		return resp, err
	}
	return takeRetryAfter(resp), nil
}

// send runs curl with the body on stdin, or with the API token there and the body in a file.
func (t *CurlTransport) send(ctx context.Context, args []string, req Request) (Response, error) {
	if req.APIToken == "" {
		return t.run(ctx, args, req.Body, "")
	}

	workDir := ""
	if req.Body != nil {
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
	}
	config := headerConfig("Authorization", "Bearer "+req.APIToken)
	if req.KeyCheck != "" {
		config += headerConfig("X-Secrex-Key-Check", req.KeyCheck)
	}
	stdin := []byte(config)
	defer crypto.Wipe(stdin)
	return t.run(ctx, args, stdin, workDir)
}

// RequestIdentity sends the request. The token is passed via stdin.
func (t *CurlTransport) RequestIdentity(ctx context.Context, req IdentityRequest) (Response, error) {
	connectSec, maxSec := t.timeouts()
	args, err := buildIdentityArgs(req, connectSec, maxSec)
	if err != nil {
		return Response{}, &Error{Message: err.Error(), Err: err, NotSent: true}
	}
	stdin := []byte(headerConfig("Authorization", "Bearer "+req.Token))
	defer crypto.Wipe(stdin)
	return t.run(ctx, args, stdin, "")
}

func (t *CurlTransport) timeouts() (connectSec, maxSec int) {
	return durationSeconds(t.ConnectTimeout, DefaultConnectTimeout), durationSeconds(t.MaxTime, DefaultMaxTime)
}

// run invokes curl directly (without a shell), in workDir unless it is empty.
func (t *CurlTransport) run(ctx context.Context, args []string, stdin []byte, workDir string) (Response, error) {
	binary := t.Binary
	if binary == "" {
		binary = "curl"
	}
	maxResp := t.MaxResponseBytes
	if maxResp <= 0 {
		maxResp = DefaultMaxResponseBytes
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
			// curl writes the status even if the rest of the response did not arrive.
			partial, _ := ParseCurlResponse(stdoutBuf.buf.Bytes())
			crypto.Wipe(partial.Body)
			return Response{}, &Error{
				Message:    "network transport error: " + summarizeCurlExit(code),
				ExitCode:   code,
				Err:        runErr,
				NotSent:    failedBeforeSending(code),
				StatusCode: partial.StatusCode,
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
