package apiclient

import (
	"context"
	"net/http"
	"time"
)

// BaseImage is one base image of an app's running build.
type BaseImage struct {
	Ref             string      `json:"ref"`
	BuiltDigest     string      `json:"built_digest"`
	LatestDigest    string      `json:"latest_digest,omitempty"`
	Updated         bool        `json:"updated"`
	SecurityFix     bool        `json:"security_fix"`
	CheckedAt       *time.Time  `json:"checked_at,omitempty"`
	Error           string      `json:"error,omitempty"`
	CurrentFindings *VulnCounts `json:"current_findings,omitempty"`
	NewFindings     *VulnCounts `json:"new_findings,omitempty"`
}

// BaseImageRebuild says whether a rebuild can be queued, and why not.
type BaseImageRebuild struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// BaseImageStatus is the base image state of one app.
type BaseImageStatus struct {
	CheckEnabled    bool             `json:"check_enabled"`
	Recorded        bool             `json:"recorded"`
	Images          []BaseImage      `json:"images"`
	UpdateAvailable bool             `json:"update_available"`
	SecurityFix     bool             `json:"security_fix"`
	Rebuild         BaseImageRebuild `json:"rebuild"`
}

// BaseImageRebuildRequest carries an optional deploy freeze override.
type BaseImageRebuildRequest struct {
	OverrideFreeze bool   `json:"override_freeze,omitempty"`
	OverrideReason string `json:"override_reason,omitempty"`
}

// BaseImageRebuildQueued is the deploy a rebuild request created.
type BaseImageRebuildQueued struct {
	App      string `json:"app"`
	DeployID string `json:"deploy_id"`
}

func baseImagePath(name string) string { return "/api/v1/apps/" + PathEscape(name) + "/base-image" }

// GetBaseImage calls GET /api/v1/apps/{name}/base-image.
func (c *Client) GetBaseImage(ctx context.Context, name string) (BaseImageStatus, error) {
	// ref: 2cb596ade1d4
	return getJSON[BaseImageStatus](ctx, c, baseImagePath(name))
}

// CheckBaseImage calls POST /api/v1/apps/{name}/base-image/check.
func (c *Client) CheckBaseImage(ctx context.Context, name string) (BaseImageStatus, error) {
	var out BaseImageStatus
	err := c.do(ctx, http.MethodPost, baseImagePath(name)+"/check", nil, &out)
	return out, err
}

// RebuildBaseImage calls POST /api/v1/apps/{name}/base-image/rebuild.
func (c *Client) RebuildBaseImage(ctx context.Context, name string, req BaseImageRebuildRequest) (BaseImageRebuildQueued, error) {
	var out BaseImageRebuildQueued
	err := c.do(ctx, http.MethodPost, baseImagePath(name)+"/rebuild", req, &out)
	return out, err
}
