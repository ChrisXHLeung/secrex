package client

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// endpointNotFound is the answer of the open-source server to unknown paths. It has neither preset keys nor
// email.
const endpointNotFound = "Endpoint not found."

// ErrNoPresetKeys indicates an account that has no preset keys.
var ErrNoPresetKeys = errors.New("the account has no preset keys")

// PresetKeyCheck fetches the salt of the account that apiToken belongs to and returns the check value of key.
func (c *Client) PresetKeyCheck(ctx context.Context, origin, apiToken string, key []byte) (string, error) {
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin:   origin,
		Path:     protocol.PresetKeySaltPath,
		APIToken: apiToken,
	})
	if err != nil {
		return "", err
	}
	defer crypto.Wipe(resp.Body)
	switch resp.StatusCode {
	case 200:
	case 404:
		return "", &ServerError{StatusCode: 404, Message: "this server does not support preset keys", Skew: ServerWithoutAccounts}
	default:
		return "", parseServerError(resp)
	}
	var salt protocol.PresetKeySaltResponse
	if json.Unmarshal(resp.Body, &salt) != nil || !crypto.IsValidToken32(salt.Salt) || salt.Count < 0 {
		return "", &transport.Error{Message: "invalid preset key response from server"}
	}
	if salt.Count == 0 {
		return "", ErrNoPresetKeys
	}
	return crypto.PresetKeyCheck(key, salt.Salt), nil
}
