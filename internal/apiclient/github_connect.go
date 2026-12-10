package apiclient

import (
	"context"
	"net/http"
)

// GitHubConnectStatus is GET /api/v1/github-connect.
type GitHubConnectStatus struct {
	Available   bool                            `json:"available"`
	InstallURL  string                          `json:"install_url,omitempty"`
	Connections []GitProviderConnectionResource `json:"connections"`
}

// GitHubConnectStart is a started device flow sign in.
type GitHubConnectStart struct {
	FlowID          string `json:"flow_id"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// GitHubConnectPoll is one check of a sign in: pending, connected, expired or denied.
type GitHubConnectPoll struct {
	Status     string                         `json:"status"`
	Interval   int                            `json:"interval,omitempty"`
	Connection *GitProviderConnectionResource `json:"connection,omitempty"`
}

// GetGitHubConnectStatus calls GET /api/v1/github-connect.
func (c *Client) GetGitHubConnectStatus(ctx context.Context) (GitHubConnectStatus, error) {
	// ref: d6c10b6f0013
	var out GitHubConnectStatus
	err := c.do(ctx, http.MethodGet, "/api/v1/github-connect", nil, &out)
	return out, err
}

// StartGitHubConnect calls POST /api/v1/github-connect/start.
func (c *Client) StartGitHubConnect(ctx context.Context) (GitHubConnectStart, error) {
	var out GitHubConnectStart
	err := c.do(ctx, http.MethodPost, "/api/v1/github-connect/start", nil, &out)
	return out, err
}

// PollGitHubConnect calls POST /api/v1/github-connect/poll.
func (c *Client) PollGitHubConnect(ctx context.Context, flowID string) (GitHubConnectPoll, error) {
	var out GitHubConnectPoll
	err := c.do(ctx, http.MethodPost, "/api/v1/github-connect/poll", map[string]string{"flow_id": flowID}, &out)
	return out, err
}
