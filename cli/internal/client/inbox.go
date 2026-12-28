package client

import (
	"context"
	"encoding/json"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// maxInboxResponseBytes has room for more than 2,000 secrets.
const maxInboxResponseBytes = 1024 * 1024

// Inbox lists the unread secrets for the account that apiToken belongs to. It changes nothing on the server. Every ID in
// the result is valid. The other fields are unchecked.
func (c *Client) Inbox(ctx context.Context, origin, apiToken string) ([]protocol.InboxItem, error) {
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.InboxPath, APIToken: apiToken, MaxResponseBytes: maxInboxResponseBytes, ReadRetryAfter: true,
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		serverErr := parseServerError(resp)
		switch serverErr.StatusCode {
		case 404:
			serverErr.Message = "this server does not support 'secrex inbox'"
			serverErr.Skew = ServerWithoutAccounts
		case 429:
			serverErr.Message = "too many requests"
		}
		return nil, serverErr
	}
	var answer protocol.InboxResponse
	invalid := &transport.Error{Message: "invalid inbox response from server"}
	if json.Unmarshal(resp.Body, &answer) != nil || answer.Items == nil {
		return nil, invalid
	}
	for _, item := range answer.Items {
		if !crypto.IsValidID(item.ID) {
			return nil, invalid
		}
	}
	return answer.Items, nil
}
