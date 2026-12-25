package transport

import (
	"context"
	"errors"
	"time"
)

const (
	githubMaxTime = 30 * time.Second
	// githubMaxResponseBytes has room for hundreds of keys.
	githubMaxResponseBytes int64 = 256 * 1024
	maxGitHubUsernameChars       = 39
)

// githubOrigin is where the public keys of GitHub users come from. Nothing outside this package can change it
// at run time. Tests set it in a Go test of this package, or build a binary of their own with
// -ldflags "-X github.com/ChrisXHLeung/secrex/cli/internal/transport.githubOrigin=https://...".
var githubOrigin = "https://github.com"

// IsValidGitHubUsername reports whether name can be a GitHub user name: letters, digits, hyphens, and, in
// managed accounts of companies, underscores. None of them is special in a URL.
func IsValidGitHubUsername(name string) bool {
	if name == "" || len(name) > maxGitHubUsernameChars || name[0] == '-' {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlnum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// buildGitHubKeysArgs is BuildCurlArgs for the public keys of a GitHub user. The request has no credentials
// and nothing about the secret.
func buildGitHubKeysArgs(username string, connectTimeoutSec, maxTimeSec int) ([]string, error) {
	if !IsValidGitHubUsername(username) {
		return nil, errors.New("invalid GitHub user name")
	}
	return append(baseCurlArgs(connectTimeoutSec, maxTimeSec),
		"--globoff",
		"-H", "Accept: text/plain",
		"-w", statusTrailer,
		"--",
		githubOrigin+"/"+username+".keys",
	), nil
}

// RequestGitHubKeys sends the request.
func (t *CurlTransport) RequestGitHubKeys(ctx context.Context, username string) (Response, error) {
	limited := *t
	limited.MaxResponseBytes = githubMaxResponseBytes
	limited.MaxTime = githubMaxTime
	connectSec, maxSec := limited.timeouts()
	args, err := buildGitHubKeysArgs(username, connectSec, maxSec)
	if err != nil {
		return Response{}, &Error{Message: err.Error(), Err: err, NotSent: true}
	}
	return limited.run(ctx, args, nil, "")
}
