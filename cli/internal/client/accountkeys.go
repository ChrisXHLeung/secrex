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
	}
	return err
}

// LookupPublicKeys returns the public keys that the account with this email address has published. The list is empty
// if there is no such account or it has none. The caller must check the keys. The request has no credentials.
func (c *Client) LookupPublicKeys(ctx context.Context, origin, email string) ([]string, error) {
	body, err := json.Marshal(protocol.LookupRequest{Email: email})
	if err != nil {
		return nil, errors.New("failed to encode the request for public keys")
	}
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.LookupPath, Body: body, MaxResponseBytes: maxKeysResponseBytes,
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, accountKeyError(resp)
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
