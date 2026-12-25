package client

import (
	"context"
)

// GitHubKeys returns the public SSH keys that a GitHub user has published, one per line.
func (c *Client) GitHubKeys(ctx context.Context, username string) ([]byte, error) {
	resp, err := c.transport().RequestGitHubKeys(ctx, username)
	if err != nil {
		return nil, err
	}
	// The body is left out of errors, because it comes from another service.
	switch resp.StatusCode {
	case 200:
		return resp.Body, nil
	case 404:
		return nil, &ServerError{StatusCode: 404, Message: "GitHub does not have this user"}
	}
	return nil, &ServerError{StatusCode: resp.StatusCode, Message: "GitHub refused the request"}
}
