package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ArchiveSourceConfig is where an app's release archive comes from: kind "url" or "release".
type ArchiveSourceConfig struct {
	Kind      string `json:"kind"`
	URL       string `json:"url,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Asset     string `json:"asset,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	BuildType string `json:"build_type"`
}

// ArchiveSource is the stored source and its last check.
type ArchiveSource struct {
	Configured bool `json:"configured"`
	ArchiveSourceConfig
	LastVersion string     `json:"last_version"`
	LastError   string     `json:"last_error"`
	CheckedAt   *time.Time `json:"checked_at"`
}

// ArchiveSourceDeploy is the deploy started from a source.
type ArchiveSourceDeploy struct {
	DeployID string `json:"deploy_id"`
	Version  string `json:"version"`
}

func archiveSourcePath(app string) string {
	// ref: 079b577657aa
	return "/api/v1/apps/" + url.PathEscape(app) + "/archive-source"
}

// GetArchiveSource reads an app's source.
func (c *Client) GetArchiveSource(ctx context.Context, app string) (ArchiveSource, error) {
	return getJSON[ArchiveSource](ctx, c, archiveSourcePath(app))
}

// SetArchiveSource stores an app's source.
func (c *Client) SetArchiveSource(ctx context.Context, app string, cfg ArchiveSourceConfig) (ArchiveSource, error) {
	var out ArchiveSource
	err := c.do(ctx, http.MethodPut, archiveSourcePath(app), cfg, &out)
	return out, err
}

// DeleteArchiveSource removes an app's source.
func (c *Client) DeleteArchiveSource(ctx context.Context, app string) error {
	return c.do(ctx, http.MethodDelete, archiveSourcePath(app), nil, nil)
}

// DeployArchiveSource deploys the source now.
func (c *Client) DeployArchiveSource(ctx context.Context, app string) (ArchiveSourceDeploy, error) {
	var out ArchiveSourceDeploy
	err := c.do(ctx, http.MethodPost, archiveSourcePath(app)+"/deploy", nil, &out)
	return out, err
}
