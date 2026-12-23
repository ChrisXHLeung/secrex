package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// EmailStatus is what is known about an email after one request. Requests are never retried.
type EmailStatus string

const (
	// EmailSent means the email provider accepted the message.
	EmailSent EmailStatus = "sent"
	// EmailFailed means the message was not sent.
	EmailFailed EmailStatus = "failed"
	// EmailUnconfirmed means the message may or may not have been sent.
	EmailUnconfirmed EmailStatus = "unconfirmed"
)

// EmailInput holds inputs for emailing an encrypted share attachment.
type EmailInput struct {
	Origin     string
	ID         string
	To         string
	Attachment []byte
	APIToken   string
	// TokenName is what error messages call APIToken.
	TokenName string
	// AttachmentCheck must be the same as in SendInput.
	AttachmentCheck string
}

// Email asks the server to send the encrypted attachment. err explains any status but EmailSent.
func (c *Client) Email(ctx context.Context, in EmailInput) (EmailStatus, error) {
	origin, err := protocol.ValidateOrigin(in.Origin)
	if err != nil {
		return EmailFailed, err
	}
	reqBody, err := json.Marshal(protocol.EmailRequest{
		To:         in.To,
		Attachment: base64.StdEncoding.EncodeToString(in.Attachment),
	})
	if err != nil {
		return EmailFailed, errors.New("failed to encode the email request")
	}
	defer crypto.Wipe(reqBody)

	resp, err := c.transport().Do(ctx, transport.Request{
		Origin:          origin,
		Path:            "/api/secrex/" + in.ID + "/email",
		Body:            reqBody,
		APIToken:        in.APIToken,
		AttachmentCheck: in.AttachmentCheck,
	})
	if err != nil {
		var transportErr *transport.Error
		if errors.As(err, &transportErr) && transportErr.NotSent {
			return EmailFailed, err
		}
		return EmailUnconfirmed, err
	}
	return classifyEmailResponse(resp, in)
}

func classifyEmailResponse(resp transport.Response, in EmailInput) (EmailStatus, error) {
	code := ""
	var errResp protocol.ErrorResponse
	if json.Unmarshal(resp.Body, &errResp) == nil {
		code = errResp.Error
	}
	fail := func(status EmailStatus, message string) (EmailStatus, error) {
		return status, &ServerError{StatusCode: resp.StatusCode, Message: message}
	}

	switch {
	case resp.StatusCode == 200:
		return EmailSent, nil
	case resp.StatusCode == 202:
		// Not a server error: the message may well have been sent.
		return EmailUnconfirmed, errors.New("the mail service did not confirm the message")
	case resp.StatusCode == 503 && code == "email_failed":
		return fail(EmailFailed, "the mail service did not accept the message")
	case resp.StatusCode == 503 && code == "email_unavailable":
		return fail(EmailFailed, "email is not set up on this server")
	case resp.StatusCode >= 500:
		return EmailUnconfirmed, fmt.Errorf("unexpected server response (HTTP %d)", resp.StatusCode)
	case resp.StatusCode == 400:
		return fail(EmailFailed, "the server rejected the email address or attachment")
	case resp.StatusCode == 401:
		return fail(EmailFailed, in.TokenName+" is invalid or has been revoked")
	case resp.StatusCode == 403 && code == passwordMismatchCode && in.AttachmentCheck == transport.NoAttachmentCheck:
		return fail(EmailFailed, "an attachment password is set for "+in.TokenName+", but this email used a random one")
	case resp.StatusCode == 403 && code == passwordMismatchCode:
		return fail(EmailFailed, "the attachment password is not the one set for "+in.TokenName)
	case resp.StatusCode == 404 && code == "Endpoint not found.":
		// The open-source server has no email endpoint and answers unknown paths with this text.
		return fail(EmailFailed, "this server does not support sending email")
	case resp.StatusCode == 404 && code == "not_found":
		return fail(EmailFailed, "the secret is no longer available to your account")
	case resp.StatusCode == 404:
		return fail(EmailFailed, "this server does not support sending email, or the secret is no longer available to your account")
	case resp.StatusCode == 413:
		return fail(EmailFailed, "the attachment is too large")
	case resp.StatusCode == 429 && code == "Secrex is busy. Try again shortly.":
		// Too many password checks at once, which has nothing to do with the email limit.
		return fail(EmailFailed, "the server is busy")
	case resp.StatusCode == 429:
		return fail(EmailFailed, "the email limit has been reached; try again later")
	default:
		return fail(EmailFailed, defaultStatusMessage(resp.StatusCode))
	}
}
