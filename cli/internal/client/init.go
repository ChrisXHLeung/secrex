package client

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const maxInitResponseBytes = 16 * 1024

// InitInput holds inputs for exchanging a setup code.
type InitInput struct {
	Origin string
	// SetupCode must be valid as defined by protocol.IsValidSetupCode.
	SetupCode []byte
	Name      string
	// PublicKey is the post-quantum public key to publish. Empty means a computer that only sends.
	PublicKey string
}

// IsSetupCodeInvalid reports whether the server clearly said that the setup code cannot be used.
func IsSetupCodeInvalid(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && serverErr.StatusCode == 401 && serverErr.Code == protocol.SetupCodeInvalid
}

// Init exchanges a setup code for an API token. The request is never repeated, because a code works only once. If err is
// nil, Token in the result is valid and the code is used up. The other fields are unchecked. No error has a text from the
// server, which could repeat the code.
func (c *Client) Init(ctx context.Context, in InitInput) (protocol.InitResponse, error) {
	var answer protocol.InitResponse
	if !protocol.IsValidSetupCode(in.SetupCode) {
		return answer, &transport.Error{Message: "invalid setup code format", NotSent: true}
	}
	code := make([]byte, 0, len(in.SetupCode)+2)
	code = append(append(append(code, '"'), in.SetupCode...), '"')
	defer crypto.Wipe(code)
	body, err := json.Marshal(protocol.InitRequest{
		SetupCode: code, Name: in.Name, PublicKey: in.PublicKey, SendOnly: in.PublicKey == "",
	})
	if err != nil {
		return answer, &transport.Error{Message: "failed to encode the request", NotSent: true}
	}
	defer crypto.Wipe(body)
	resp, err := c.transport().Do(ctx, transport.Request{
		Origin: in.Origin, Path: protocol.InitPath, Body: body, MaxResponseBytes: maxInitResponseBytes, ReadRetryAfter: true,
	})
	if err != nil {
		return answer, err
	}
	defer crypto.Wipe(resp.Body)
	if resp.StatusCode >= 400 {
		return answer, initError(resp)
	}
	// A wrong type in another field must not lose the token, so only the token decides.
	_ = json.Unmarshal(resp.Body, &answer)
	if resp.StatusCode != 201 || !protocol.IsValidAPIToken(answer.Token) {
		return protocol.InitResponse{}, &transport.Error{Message: "invalid response from server to the setup code", StatusCode: resp.StatusCode}
	}
	return answer, nil
}

func initError(resp transport.Response) *ServerError {
	result := &ServerError{StatusCode: resp.StatusCode, RetryAfter: resp.RetryAfter}
	var body protocol.ErrorResponse
	_ = json.Unmarshal(resp.Body, &body)
	switch {
	case resp.StatusCode == 401 && body.Error == protocol.SetupCodeInvalid:
		result.Code = protocol.SetupCodeInvalid
		result.Message = "the setup code expired, was already used, or is invalid"
	case resp.StatusCode == 400:
		result.Message = "the server did not accept the form of the request"
	case resp.StatusCode == 401, resp.StatusCode == 403:
		result.Message = "the server, or a proxy in front of it, refused the request"
	case resp.StatusCode == 404:
		result.Message = "this server does not support 'secrex init'"
		result.Skew = ServerWithoutAccounts
	case resp.StatusCode == 409 && body.Error == protocol.TokenLimit:
		result.Code = protocol.TokenLimit
		result.Message = "your account already has as many active API tokens as it can have; revoke one on the website"
	case resp.StatusCode == 429:
		result.Message = "too many requests"
	case resp.StatusCode >= 500:
		result.Message = "the server has a problem"
	default:
		result.Message = "unexpected server response"
	}
	return result
}
