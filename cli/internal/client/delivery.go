package client

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// SubmitKey delivers a public key to the account with the address in.To, without any credentials. The server gives the
// same answer whether or not there is such an account. No error has a text from the server, which could repeat the
// message. The request is never repeated.
func (c *Client) SubmitKey(ctx context.Context, origin string, in protocol.SubmitKeyRequest) error {
	body, err := json.Marshal(in)
	if err != nil {
		return &transport.Error{Message: "failed to encode the request", NotSent: true}
	}
	defer crypto.Wipe(body)
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.SubmitKeyPath, Body: body, MaxResponseBytes: maxKeysResponseBytes, ReadRetryAfter: true,
	})
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return submitError(resp)
	}
	if resp.StatusCode != 202 || string(bytes.TrimSpace(resp.Body)) != protocol.SubmitKeyAccepted {
		return &transport.Error{Message: "invalid response from server to the public key", StatusCode: resp.StatusCode}
	}
	return nil
}

func submitError(resp transport.Response) *ServerError {
	result := &ServerError{StatusCode: resp.StatusCode, RetryAfter: resp.RetryAfter}
	switch {
	case resp.StatusCode == 400, resp.StatusCode == 413:
		result.Message = "the server did not accept the form of the request"
	case resp.StatusCode == 401, resp.StatusCode == 403:
		result.Message = "the server, or a proxy in front of it, refused the request"
	case resp.StatusCode == 404, resp.StatusCode == 405:
		result.Message = "this server does not support delivering public keys with --to and --from"
		result.Skew = ServerWithoutAccounts
	case resp.StatusCode == 429:
		result.Message = "too many requests"
	case resp.StatusCode >= 500:
		result.Message = "the server has a problem"
	default:
		result.Message = "unexpected server response"
	}
	return result
}
