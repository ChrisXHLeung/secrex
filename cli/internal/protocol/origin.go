package protocol

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
)

const (
	// DefaultHost is the default Secrex HTTPS hostname.
	DefaultHost = "secrex.scaletag.top"
	// DefaultOrigin is the default Secrex HTTPS origin.
	DefaultOrigin = "https://secrex.scaletag.top"

	// CreatePath creates a secret.
	CreatePath = "/api/secrex/"
	// PresetKeySaltPath returns the salt for the preset keys of an account (closed-source server only).
	PresetKeySaltPath = "/api/secrex/preset-keys/salt"
	// OIDCPath exchanges a GitHub Actions identity token for a short-lived token (closed-source server only).
	OIDCPath = "/api/auth/github-oidc"
	// WaitPath creates a code under which a recipient waits for a secret.
	WaitPath = "/api/secrex/wait"
	// LookupPath returns the public keys for an email address (closed-source server only).
	LookupPath = "/api/secrex/public-keys/lookup"
	// SubmitKeyPath delivers a public key to an account, whose owner must confirm it (closed-source server only).
	SubmitKeyPath = "/api/secrex/public-keys/submit"
	// AccountKeysPath lists and adds the public keys of an account (closed-source server only).
	AccountKeysPath = "/api/secrex/account-keys"
	// InitPath exchanges a one-time setup code for an API token (closed-source server only).
	InitPath = "/api/secrex/init"
	// InboxPath lists the unread secrets for the account of an API token (closed-source server only).
	InboxPath = "/api/secrex/inbox"
	// StatusPath tells which credential a request has (closed-source server only).
	StatusPath = "/api/secrex/status"
)

var (
	// ErrInvalidOrigin indicates a malformed or disallowed Secrex HTTPS host or origin.
	ErrInvalidOrigin = errors.New("invalid Secrex origin")
	// ErrInvalidEndpoint indicates a disallowed or malformed Secrex API endpoint URL.
	ErrInvalidEndpoint = errors.New("invalid Secrex endpoint URL")
	// ErrInvalidShareLink indicates a malformed or disallowed Secrex share link.
	ErrInvalidShareLink = errors.New("invalid Secrex share link")
)

// ShareLink is a parsed and validated Secrex share URL.
// CanonicalURL never contains a fragment or query string.
// FragmentPassword is populated only if the input share link carried a valid #<password> fragment.
type ShareLink struct {
	Origin           string
	Host             string
	ID               string
	CanonicalURL     string
	FragmentPassword string
}

func hasControlOrSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}

// isValidDNSHost enforces a strict multi-label public-style DNS hostname (no IP literals,
// no localhost, no ports, no schemes, no trailing dot, no control or invalid characters).
func isValidDNSHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if strings.ContainsAny(host, ":/\\[]?#@%") || hasControlOrSpace(host) {
		return false
	}
	if net.ParseIP(host) != nil {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			isLowerAlpha := c >= 'a' && c <= 'z'
			isDigit := c >= '0' && c <= '9'
			if !isLowerAlpha && !isDigit && c != '-' {
				return false
			}
		}
	}
	// Reject all-numeric TLDs (including integer/hex/octal IPv4-like forms).
	tld := labels[len(labels)-1]
	allDigits := true
	for i := 0; i < len(tld); i++ {
		if tld[i] < '0' || tld[i] > '9' {
			allDigits = false
			break
		}
	}
	return !allDigits
}

// ValidateHost validates a Secrex HTTPS hostname (case-insensitive), with or without https:// in front,
// and returns its canonical HTTPS origin.
func ValidateHost(rawHost string) (string, error) {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	if strings.HasPrefix(host, "https://") {
		return ValidateOrigin(strings.TrimSuffix(host, "/"))
	}
	if host == "" {
		return "", fmt.Errorf("%w: host is required", ErrInvalidOrigin)
	}
	if !isValidDNSHost(host) {
		return "", fmt.Errorf("%w: host must be a valid HTTPS domain name", ErrInvalidOrigin)
	}
	return "https://" + host, nil
}

// ValidateOrigin strictly validates a Secrex HTTPS origin (port empty or 443, no path/query/fragment/userinfo).
func ValidateOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasControlOrSpace(trimmed) {
		return "", fmt.Errorf("%w: origin contains invalid characters", ErrInvalidOrigin)
	}
	if strings.ContainsAny(trimmed, "?#\\") {
		return "", fmt.Errorf("%w: query, fragment, or backslash not allowed", ErrInvalidOrigin)
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: malformed URL", ErrInvalidOrigin)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("%w: only https scheme is allowed", ErrInvalidOrigin)
	}
	if u.User != nil || u.Opaque != "" {
		return "", fmt.Errorf("%w: userinfo or opaque URL not allowed", ErrInvalidOrigin)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return "", fmt.Errorf("%w: query or fragment not allowed", ErrInvalidOrigin)
	}
	if u.Path != "" || u.RawPath != "" {
		return "", fmt.Errorf("%w: origin must not include a path", ErrInvalidOrigin)
	}

	port := u.Port()
	if port != "" && port != "443" {
		return "", fmt.Errorf("%w: only HTTPS port 443 is allowed", ErrInvalidOrigin)
	}

	host := strings.ToLower(u.Hostname())
	if !isValidDNSHost(host) {
		return "", fmt.Errorf("%w: host must be a valid HTTPS domain name", ErrInvalidOrigin)
	}
	lowerRawHost := strings.ToLower(u.Host)
	if lowerRawHost != host && lowerRawHost != host+":443" {
		return "", fmt.Errorf("%w: invalid host authority", ErrInvalidOrigin)
	}

	return "https://" + host, nil
}

// TokenUse says which tokens a request may carry.
type TokenUse int

const (
	// NoToken means that the request must not have an Authorization header.
	NoToken TokenUse = iota
	// SendToken allows an API token or a short-lived token, and also none.
	SendToken
	// AccountToken requires an API token. A short-lived token can only send.
	AccountToken
)

// CheckEndpoint reports whether the CLI may send a request with this method to this path, and with which tokens.
// It is the complete list of requests to a Secrex server.
func CheckEndpoint(method, path string) (use TokenUse, ok bool) {
	switch method + " " + path {
	case "POST " + CreatePath, "GET " + PresetKeySaltPath, "POST " + LookupPath, "GET " + StatusPath:
		return SendToken, true
	case "POST " + OIDCPath, "POST " + WaitPath, "POST " + SubmitKeyPath, "POST " + InitPath:
		return NoToken, true
	case "GET " + AccountKeysPath, "POST " + AccountKeysPath, "GET " + InboxPath:
		return AccountToken, true
	}
	rest, found := strings.CutPrefix(path, "/api/secrex/")
	if !found {
		return NoToken, false
	}
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 2 && parts[0] == "wait":
		return NoToken, method == "GET" && isWaitCode(parts[1])
	case len(parts) == 3 && parts[0] == "wait":
		return NoToken, method == "POST" && isWaitCode(parts[1]) && (parts[2] == "poll" || parts[2] == "cancel")
	case len(parts) == 2 && parts[0] == "account-keys":
		return AccountToken, method == "DELETE" && IsValidAccountKeyID(parts[1])
	case len(parts) != 2 || !crypto.IsValidID(parts[0]):
		return NoToken, false
	}
	switch method + " " + parts[1] {
	case "GET unlock", "POST claim", "POST end", "POST revoke":
		return NoToken, true
	case "POST email":
		return SendToken, true
	}
	return NoToken, false
}

func isValidAPIPath(path string) bool {
	for _, method := range []string{"GET", "POST", "DELETE"} {
		if _, ok := CheckEndpoint(method, path); ok {
			return true
		}
	}
	return false
}

// ValidateEndpointURL strictly validates a full Secrex API URL against the HTTPS/port-443/path rules.
func ValidateEndpointURL(raw string) (origin string, canonicalURL string, err error) {
	if raw == "" || hasControlOrSpace(raw) {
		return "", "", fmt.Errorf("%w: endpoint contains invalid characters", ErrInvalidEndpoint)
	}
	if strings.ContainsAny(raw, "?#%\\") {
		return "", "", fmt.Errorf("%w: endpoint must not contain query, fragment, percent-encoding, or backslash", ErrInvalidEndpoint)
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", "", fmt.Errorf("%w: malformed URL", ErrInvalidEndpoint)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", "", fmt.Errorf("%w: only https scheme is allowed", ErrInvalidEndpoint)
	}
	if u.User != nil || u.Opaque != "" {
		return "", "", fmt.Errorf("%w: userinfo or opaque URL not allowed", ErrInvalidEndpoint)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return "", "", fmt.Errorf("%w: query or fragment not allowed", ErrInvalidEndpoint)
	}

	port := u.Port()
	if port != "" && port != "443" {
		return "", "", fmt.Errorf("%w: only HTTPS port 443 is allowed", ErrInvalidEndpoint)
	}

	host := strings.ToLower(u.Hostname())
	if !isValidDNSHost(host) {
		return "", "", fmt.Errorf("%w: host must be a valid HTTPS domain name", ErrInvalidEndpoint)
	}
	lowerRawHost := strings.ToLower(u.Host)
	if lowerRawHost != host && lowerRawHost != host+":443" {
		return "", "", fmt.Errorf("%w: invalid host authority", ErrInvalidEndpoint)
	}

	if u.RawPath != "" || !isValidAPIPath(u.Path) {
		return "", "", fmt.Errorf("%w: disallowed API path", ErrInvalidEndpoint)
	}

	origin = "https://" + host
	return origin, origin + u.Path, nil
}

// BuildEndpointURL validates origin and path and returns the canonical Secrex API URL.
func BuildEndpointURL(origin, path string) (string, string, error) {
	canonicalOrigin, err := ValidateOrigin(origin)
	if err != nil {
		return "", "", err
	}
	return ValidateEndpointURL(canonicalOrigin + path)
}

// ParseShareLink parses and validates a Secrex HTTPS share URL (<origin>/secrex/<id>,
// with optional explicit :443 port and optional trailing slash).
// If a #<password> fragment is present, it is validated as a 32-byte base64url password
// and returned separately while stripped from CanonicalURL.
func ParseShareLink(raw string) (ShareLink, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasControlOrSpace(trimmed) {
		return ShareLink{}, fmt.Errorf("%w: empty or malformed link", ErrInvalidShareLink)
	}
	if strings.ContainsAny(trimmed, "?\\") {
		return ShareLink{}, fmt.Errorf("%w: query string or backslash not allowed", ErrInvalidShareLink)
	}

	basePart := trimmed
	fragmentPart := ""
	hasFragment := false
	if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
		hasFragment = true
		basePart = trimmed[:idx]
		fragmentPart = trimmed[idx+1:]
		if fragmentPart == "" || strings.Contains(fragmentPart, "#") || !crypto.IsValidPassword(fragmentPart) {
			return ShareLink{}, fmt.Errorf("%w: invalid password fragment", ErrInvalidShareLink)
		}
	}

	if strings.Contains(basePart, "%") {
		return ShareLink{}, fmt.Errorf("%w: percent-encoding not allowed in share link", ErrInvalidShareLink)
	}

	u, err := url.Parse(basePart)
	if err != nil {
		return ShareLink{}, fmt.Errorf("%w: malformed URL", ErrInvalidShareLink)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return ShareLink{}, fmt.Errorf("%w: only https scheme is allowed", ErrInvalidShareLink)
	}
	if u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return ShareLink{}, fmt.Errorf("%w: disallowed URL components", ErrInvalidShareLink)
	}

	port := u.Port()
	if port != "" && port != "443" {
		return ShareLink{}, fmt.Errorf("%w: only HTTPS port 443 is allowed", ErrInvalidShareLink)
	}

	host := strings.ToLower(u.Hostname())
	if !isValidDNSHost(host) {
		return ShareLink{}, fmt.Errorf("%w: host must be a valid HTTPS domain name", ErrInvalidShareLink)
	}
	lowerRawHost := strings.ToLower(u.Host)
	if lowerRawHost != host && lowerRawHost != host+":443" {
		return ShareLink{}, fmt.Errorf("%w: invalid host authority", ErrInvalidShareLink)
	}

	p := strings.TrimSuffix(u.Path, "/")
	if !strings.HasPrefix(p, "/secrex/") {
		return ShareLink{}, fmt.Errorf("%w: path must be /secrex/<id>", ErrInvalidShareLink)
	}
	id := strings.TrimPrefix(p, "/secrex/")
	if !crypto.IsValidID(id) {
		return ShareLink{}, fmt.Errorf("%w: invalid secret id", ErrInvalidShareLink)
	}

	origin := "https://" + host
	link := ShareLink{
		Origin:       origin,
		Host:         host,
		ID:           id,
		CanonicalURL: origin + "/secrex/" + id,
	}
	if hasFragment {
		link.FragmentPassword = fragmentPart
	}
	return link, nil
}
