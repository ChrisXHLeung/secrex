package client

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const maxKeysResponseBytes = 65536

func accountKeyError(resp transport.Response) error {
	err := parseServerError(resp)
	if err.StatusCode == 404 {
		err.Message = "this server does not support public keys of accounts"
		err.Skew = ServerWithoutAccounts
	}
	return err
}

// lookupError describes why a lookup failed. A rejected token stays recognizable by the status code 401.
func lookupError(resp transport.Response) error {
	err := parseServerError(resp)
	switch {
	case err.StatusCode == 403 && err.Code == "token_scope":
		err.Message = "this server does not accept this token for getting public keys; it may be an older version that must be updated first"
		err.Skew = ServerWithoutAccounts
	case err.StatusCode == 403:
		err.Message = "the server, or a proxy in front of it, refused the request"
	case err.StatusCode == 404:
		return accountKeyError(resp)
	case err.StatusCode == 429:
		err.Message = "too many requests for public keys; try again later"
	case err.StatusCode >= 500:
		err.Message = "the server has a problem; try again later"
	}
	return err
}

// LookupPublicKeys returns the public keys that the server has for this email address. The list can be empty. The caller
// must check the keys. apiToken is empty for a guest. A rejected token is an error, and the request is never repeated
// without it.
func (c *Client) LookupPublicKeys(ctx context.Context, origin, apiToken, email string) ([]string, error) {
	body, err := json.Marshal(protocol.LookupRequest{Email: email})
	if err != nil {
		return nil, errors.New("failed to encode the request for public keys")
	}
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.LookupPath, Body: body, APIToken: apiToken, MaxResponseBytes: maxKeysResponseBytes,
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, lookupError(resp)
	}
	var answer protocol.LookupResponse
	if json.Unmarshal(resp.Body, &answer) != nil || answer.PublicKeys == nil ||
		len(answer.PublicKeys) > protocol.MaxAccountKeys {
		return nil, &transport.Error{Message: "invalid response from server to the request for public keys"}
	}
	return answer.PublicKeys, nil
}

// ListAccountKeys returns the public keys of the account that apiToken belongs to.
func (c *Client) ListAccountKeys(ctx context.Context, origin, apiToken string) ([]protocol.AccountKey, error) {
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.AccountKeysPath, APIToken: apiToken, MaxResponseBytes: maxKeysResponseBytes,
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, accountKeyError(resp)
	}
	var list protocol.AccountKeyList
	invalid := &transport.Error{Message: "invalid list of public keys from server"}
	if json.Unmarshal(resp.Body, &list) != nil || list.Keys == nil {
		return nil, invalid
	}
	for _, key := range list.Keys {
		if !key.IsValid() {
			return nil, invalid
		}
	}
	return list.Keys, nil
}
