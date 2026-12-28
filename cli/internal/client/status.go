package client

import (
	"context"
	"encoding/json"

	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const maxStatusResponseBytes = 16 * 1024

// Status asks the server which credential it sees. token is an API token or a short-lived token, and empty for a guest.
// supported is false if the server does not have this endpoint: the open-source server, or an older version.
func (c *Client) Status(ctx context.Context, origin, token string) (status protocol.StatusResponse, supported bool, err error) {
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.StatusPath, APIToken: token, MaxResponseBytes: maxStatusResponseBytes,
	})
	if err != nil {
		return status, false, err
	}
	if resp.StatusCode != 200 {
		serverErr := parseServerError(resp)
		// An older closed-source server refuses a short-lived token for every path that it does not know.
		if serverErr.StatusCode == 404 || serverErr.StatusCode == 403 && serverErr.Code == "token_scope" {
			if serverErr.StatusCode == 403 {
				status.Scope = protocol.ScopeSendOnly // what token_scope says
			}
			return status, false, nil
		}
		return status, false, serverErr
	}
	if json.Unmarshal(resp.Body, &status) != nil || !status.IsValid() || status.Authenticated != (token != "") {
		return protocol.StatusResponse{}, false, &transport.Error{Message: "invalid status response from server"}
	}
	return status, true, nil
}
