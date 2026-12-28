package protocol

const (
	// ScopeFull is the scope of a token that can do everything.
	ScopeFull = "full"
	// ScopeSendOnly is the scope of a token that can only send.
	ScopeSendOnly = "send_only"

	// SourceToken, SourceOIDC, and SourceGuest are the kinds of credentials in StatusResponse.
	SourceToken = "token"
	SourceOIDC  = "oidc"
	SourceGuest = "guest"
)

// StatusResponse is the JSON response body for HTTP 200 from GET /api/secrex/status.
type StatusResponse struct {
	Authenticated bool   `json:"authenticated"`
	Source        string `json:"source"`
	Scope         string `json:"scope"`
}

// IsValid reports whether the fields are one of the combinations that the server promises.
func (s StatusResponse) IsValid() bool {
	switch s.Source {
	case SourceToken:
		return s.Authenticated && (s.Scope == ScopeFull || s.Scope == ScopeSendOnly)
	case SourceOIDC:
		return s.Authenticated && s.Scope == ScopeSendOnly
	case SourceGuest:
		return !s.Authenticated && s.Scope == SourceGuest
	}
	return false
}
