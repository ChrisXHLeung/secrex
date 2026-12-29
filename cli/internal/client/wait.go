package client

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// codeUnavailable is the answer of both servers for a code that does not exist, was used, was cancelled, or has
// expired, and for a wrong wait token. Any other 404 comes from a server without these endpoints.
const codeUnavailable = "This code is not available."

const maxWaitResponseBytes = 16 * 1024

// IsCodeUnavailable reports whether the server clearly said that a code cannot be used.
func IsCodeUnavailable(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 404 && serverErr.Message == codeUnavailable
}

func waitError(resp transport.Response) error {
	err := parseServerError(resp)
	if err.StatusCode == 404 && err.Message != codeUnavailable {
		err.Message = "this server does not support waiting for a secret with a code"
		err.Skew = ServerOutdated
	}
	return err
}

// Wait is a code under which a recipient waits. Code has the form of protocol.ParseWaitCode.
type Wait struct {
	Origin    string
	Code      string
	Token     string // proves that a request comes from the recipient
	ExpiresAt int64
}

// CreateWait asks the server for a code that gives senders publicKey.
func (c *Client) CreateWait(ctx context.Context, origin, publicKey, token string, minutes int) (Wait, error) {
	body, err := json.Marshal(protocol.WaitRequest{PublicKey: publicKey, WaitToken: token, ExpiresInMinutes: minutes})
	if err != nil {
		return Wait{}, errors.New("failed to encode the request for a code")
	}
	defer crypto.Wipe(body)
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.WaitPath, Body: body, MaxResponseBytes: maxWaitResponseBytes,
	})
	if err != nil {
		return Wait{}, err
	}
	if resp.StatusCode != 201 {
		return Wait{}, waitError(resp)
	}
	var answer protocol.WaitResponse
	invalid := &transport.Error{Message: "invalid response from server to the request for a code"}
	if json.Unmarshal(resp.Body, &answer) != nil || answer.ExpiresAt <= 0 {
		return Wait{}, invalid
	}
	code, err := protocol.ParseWaitCode(answer.Code)
	if err != nil {
		return Wait{}, invalid
	}
	return Wait{Origin: origin, Code: code, Token: token, ExpiresAt: answer.ExpiresAt}, nil
}

// WaitKey returns the public key of the recipient who waits under code, which has the form of protocol.ParseWaitCode. The
// caller must check the key.
func (c *Client) WaitKey(ctx context.Context, origin, code string) (string, error) {
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: origin, Path: protocol.WaitPath + "/" + code, MaxResponseBytes: maxWaitResponseBytes,
	})
	if err != nil {
		return "", err
	}
	if resp.StatusCode != 200 {
		return "", waitError(resp)
	}
	var answer protocol.WaitKeyResponse
	if json.Unmarshal(resp.Body, &answer) != nil {
		return "", &transport.Error{Message: "invalid response from server for this code"}
	}
	return answer.PublicKey, nil
}

func (c *Client) waitAction(ctx context.Context, w Wait, action string) (transport.Response, error) {
	body, err := json.Marshal(protocol.WaitTokenRequest{WaitToken: w.Token})
	if err != nil {
		return transport.Response{}, errors.New("failed to encode the request for a code")
	}
	defer crypto.Wipe(body)
	return c.transport().Do(ctx, transport.Request{
		Origin: w.Origin, Path: protocol.WaitPath + "/" + w.Code + "/" + action, Body: body,
		MaxResponseBytes: maxWaitResponseBytes, ReadRetryAfter: action == "poll",
	})
}

// PollWait returns the ID of the secret that has arrived, or "" if none has.
func (c *Client) PollWait(ctx context.Context, w Wait) (string, error) {
	resp, err := c.waitAction(ctx, w, "poll")
	if err != nil {
		return "", err
	}
	if resp.StatusCode != 200 {
		return "", waitError(resp)
	}
	var answer protocol.PollResponse
	if json.Unmarshal(resp.Body, &answer) == nil {
		switch {
		case answer.Status == "waiting":
			return "", nil
		case answer.Status == "ready" && crypto.IsValidID(answer.SecretID):
			return answer.SecretID, nil
		}
	}
	return "", &transport.Error{Message: "invalid response from server while waiting"}
}

// CancelWait makes the code useless. A code that is already gone is not an error.
func (c *Client) CancelWait(ctx context.Context, w Wait) error {
	resp, err := c.waitAction(ctx, w, "cancel")
	if err != nil {
		return err
	}
	if resp.StatusCode != 204 && resp.StatusCode != 404 {
		return waitError(resp)
	}
	return nil
}
