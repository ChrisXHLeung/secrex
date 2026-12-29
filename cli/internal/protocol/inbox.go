package protocol

// InboxItem describes an unread secret for the account of the caller.
type InboxItem struct {
	ID string `json:"id"`
	// From is the authenticated sender: an email address, or owner/repo for an older secret from GitHub Actions.
	From string `json:"from"`
	// SentAt and ExpiresAt are in milliseconds since 1970.
	SentAt    int64 `json:"sentAt"`
	ExpiresAt int64 `json:"expiresAt"`
	// SizeBytes is the size of the encrypted content, which is all that the server can measure.
	SizeBytes     int64 `json:"sizeBytes"`
	HasAttachment bool  `json:"hasAttachment"`
}

// InboxResponse is the JSON response body for HTTP 200 from GET /api/secrex/inbox, with the newest secret first.
type InboxResponse struct {
	Items []InboxItem `json:"items"`
}
