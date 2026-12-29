package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"time"
)

// The releases of this CLI are on GitHub, which redirects each file to its storage. No flag and no environment variable
// can change these addresses. Proxies are the same as for the server.
const (
	releasesURL      = "https://github.com/ChrisXHLeung/secrex/releases"
	releaseFilesHost = "release-assets.githubusercontent.com"

	maxLatestTime = 60 * time.Second
	// maxReleaseFileTime is the time for one file, including the redirect.
	maxReleaseFileTime = 300 * time.Second
)

var (
	latestRelease   = regexp.MustCompile(`^https://github\.com/ChrisXHLeung/secrex/releases/tag/(secrex-[0-9a-f]{12})$`)
	releaseFilePath = regexp.MustCompile(`^secrex-[0-9a-f]{12}/[A-Za-z0-9][A-Za-z0-9._-]{0,199}$`)
)

// releaseTLSConfig is only for GitHub, which gets no secret of the user. It does not require post-quantum key agreement as
// tlsConfig does. What makes a downloaded file trustworthy is the signature of the release.
func releaseTLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13}
}

func newReleaseClient(proxy *url.URL) *http.Client {
	client := newHTTPClient(proxy)
	client.Transport.(*http.Transport).TLSClientConfig = releaseTLSConfig()
	// Redirects are followed by hand, or not at all.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

// releaseRequest sends one request without a body and passes the response to read. A redirect is a response. The error is
// an *Error, except for an error of read, which is returned as it is.
func releaseRequest(ctx context.Context, method, address string, read func(*http.Response) error) error {
	requestContext, cancel := context.WithCancel(ctx)
	defer cancel()
	conn := &connection{}
	connectTimer := time.AfterFunc(DefaultConnectTimeout, cancel)
	defer connectTimer.Stop()
	request, err := http.NewRequestWithContext(httptrace.WithClientTrace(requestContext, &httptrace.ClientTrace{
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
	}), method, address, nil)
	if err != nil {
		return &Error{Message: "failed to prepare the request", NotSent: true}
	}
	request.Header.Set("User-Agent", userAgent)
	proxy, err := proxyFor(request.URL.Hostname())
	if err != nil {
		return &Error{Message: failurePrefix + err.Error(), NotSent: true}
	}

	failed := func(err error) error {
		ready, handshake := conn.state()
		result := &Error{NotSent: !ready}
		var certificate *tls.CertificateVerificationError
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			result.Message, result.Err = "network request canceled", ctx.Err()
		case requestContext.Err() != nil:
			result.Message, result.Err = failurePrefix+"request timed out", context.DeadlineExceeded
		case !ready && handshake != nil && !errors.As(err, &certificate):
			result.Message = failurePrefix + "TLS handshake with " + request.URL.Hostname() + " failed; TLS 1.3 is required"
		default:
			result.Message = failurePrefix + describe(err, ready, handshake, proxy != nil)
		}
		return result
	}
	response, err := newReleaseClient(proxy).Do(request)
	if err != nil {
		return failed(err)
	}
	defer response.Body.Close()
	err = read(response)
	var broken bodyError
	if errors.As(err, &broken) {
		return failed(broken.error)
	}
	return err
}

// bodyError is a failure to read the body of a response.
type bodyError struct{ error }

// LatestReleaseTag returns the tag of the latest release of this CLI, which GitHub names in a redirect.
func LatestReleaseTag(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, maxLatestTime)
	defer cancel()
	tag := ""
	err := releaseRequest(ctx, http.MethodHead, releasesURL+"/latest", func(response *http.Response) error {
		if response.StatusCode != http.StatusFound {
			return unexpectedStatus(response.StatusCode, "the latest release")
		}
		match := latestRelease.FindStringSubmatch(response.Header.Get("Location"))
		if match == nil {
			return &Error{Message: failurePrefix + "GitHub did not name a release of this CLI as the latest one", Err: ErrRedirectBlocked, StatusCode: response.StatusCode}
		}
		tag = match[1]
		return nil
	})
	return tag, err
}

func unexpectedStatus(status int, what string) error {
	return &Error{Message: fmt.Sprintf("%sunexpected answer (HTTP %d) for %s", failurePrefix, status, what), StatusCode: status}
}

// DownloadReleaseFile writes a file of a release to w. More than limit bytes are an error. Every error is an *Error, except
// for an error of w, which is returned as it is. The StatusCode is 404 if the release does not have the file.
func DownloadReleaseFile(ctx context.Context, tag, name string, w io.Writer, limit int64) error {
	path := tag + "/" + name
	if !releaseFilePath.MatchString(path) {
		return &Error{Message: "invalid name of a release file", NotSent: true}
	}
	ctx, cancel := context.WithTimeout(ctx, maxReleaseFileTime)
	defer cancel()
	next := ""
	save := func(response *http.Response) error { return saveBody(response, name, w, limit) }
	err := releaseRequest(ctx, http.MethodGet, releasesURL+"/download/"+path, func(response *http.Response) error {
		switch response.StatusCode {
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
			target, err := url.Parse(response.Header.Get("Location"))
			if err != nil || target.Scheme != "https" || target.Host != releaseFilesHost || target.User != nil {
				return &Error{Message: failurePrefix + "GitHub redirected " + name + " to an address that is not allowed", Err: ErrRedirectBlocked, StatusCode: response.StatusCode}
			}
			next = target.String()
			return nil
		}
		return save(response)
	})
	if err != nil || next == "" {
		return err
	}
	return releaseRequest(ctx, http.MethodGet, next, save)
}

func saveBody(response *http.Response, name string, w io.Writer, limit int64) error {
	if response.StatusCode != http.StatusOK {
		return unexpectedStatus(response.StatusCode, name)
	}
	tooLarge := &Error{Message: fmt.Sprintf("%s%s is larger than %d bytes", failurePrefix, name, limit), Err: ErrResponseTooLarge}
	if response.ContentLength > limit {
		return tooLarge
	}
	buffer := make([]byte, 64*1024)
	body := io.LimitReader(response.Body, limit+1)
	for total := int64(0); ; {
		n, readErr := body.Read(buffer)
		if total += int64(n); total > limit {
			return tooLarge
		}
		if _, err := w.Write(buffer[:n]); err != nil {
			return err
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return bodyError{readErr}
		}
	}
}
