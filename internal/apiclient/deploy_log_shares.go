package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DeployLogShareCreated is the one-time answer to creating a deploy log link.
type DeployLogShareCreated struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// DeployLogShare is one live link as listed, without its token.
type DeployLogShare struct {
	ID           string     `json:"id"`
	DeployID     string     `json:"deploy_id"`
	CreatedBy    string     `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	ViewCount    int64      `json:"view_count"`
	LastViewedAt *time.Time `json:"last_viewed_at,omitempty"`
}

// DeployLogShareList is the live links of an app plus whether sharing is on.
type DeployLogShareList struct {
	Enabled       bool             `json:"enabled"`
	MaxTTLSeconds int64            `json:"max_ttl_seconds"`
	Shares        []DeployLogShare `json:"shares"`
}

// CreateDeployLogShare calls POST /api/v1/apps/{name}/deploys/{deployId}/share.
func (c *Client) CreateDeployLogShare(ctx context.Context, appName, deployID, ttl string) (DeployLogShareCreated, error) {
	// ref: f686456ea620
	var out DeployLogShareCreated
	body := struct {
		TTL string `json:"ttl"`
	}{ttl}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(appName)+"/deploys/"+PathEscape(deployID)+"/share", body, &out)
	return out, err
}

// ListDeployLogShares calls GET /api/v1/apps/{name}/deploy-log-shares.
func (c *Client) ListDeployLogShares(ctx context.Context, appName string) (DeployLogShareList, error) {
	var out DeployLogShareList
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(appName)+"/deploy-log-shares", nil, &out)
	return out, err
}

// RevokeDeployLogShare calls DELETE /api/v1/apps/{name}/deploy-log-shares/{shareId}.
func (c *Client) RevokeDeployLogShare(ctx context.Context, appName, shareID string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(appName)+"/deploy-log-shares/"+PathEscape(shareID), nil, nil)
}
