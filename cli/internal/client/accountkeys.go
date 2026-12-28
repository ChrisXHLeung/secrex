package client

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const maxKeysResponseBytes = 65536

// ErrNoAccountKey indicates that the account has no public key with the given ID.
var ErrNoAccountKey = errors.New("your account has no public key with this ID")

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
// must check the keys. apiToken is an API token or a short-lived token, and empty for a guest. A rejected token is an
// error, and the request is never repeated without it.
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

// PublishKey adds a public key to the account that apiToken belongs to. name can be empty.
func (c *Client) PublishKey(ctx context.Context, origin, apiToken, publicKey, name string) (protocol.AccountKey, error) {
	body, err := json.Marshal(protocol.PublishKeyRequest{PublicKey: publicKey, Name: name})
	if err != nil {
		return protocol.AccountKey{}, errors.New("failed to encode the public key")
	}
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.AccountKeysPath, Body: body, APIToken: apiToken, MaxResponseBytes: maxKeysResponseBytes,
	})
	if err != nil {
		return protocol.AccountKey{}, err
	}
	if resp.StatusCode != 201 {
		return protocol.AccountKey{}, accountKeyError(resp)
	}
	var key protocol.AccountKey
	if json.Unmarshal(resp.Body, &key) != nil || !key.IsValid() || key.Fingerprint != protocol.Fingerprint(publicKey) {
		return protocol.AccountKey{}, &transport.Error{Message: "invalid response from server to the published key"}
	}
	return key, nil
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

// DeleteAccountKey removes a public key from the account that apiToken belongs to.
func (c *Client) DeleteAccountKey(ctx context.Context, origin, apiToken, id string) error {
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.AccountKeysPath + "/" + id, Delete: true, APIToken: apiToken,
		MaxResponseBytes: maxKeysResponseBytes,
	})
	if err != nil {
		return err
	}
	if resp.StatusCode == 204 {
		return nil
	}
	if serverErr := parseServerError(resp); serverErr.StatusCode == 404 && serverErr.Code == "not_found" {
		return ErrNoAccountKey
	}
	return accountKeyError(resp)
}
