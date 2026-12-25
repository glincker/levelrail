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

// BaseImageAutoRun is an app's last automatic rebuild.
type BaseImageAutoRun struct {
	Status           string     `json:"status"`
	Reason           string     `json:"reason,omitempty"`
	Message          string     `json:"message,omitempty"`
	DeployID         string     `json:"deploy_id,omitempty"`
	RollbackDeployID string     `json:"rollback_deploy_id,omitempty"`
	StartedAt        time.Time  `json:"started_at"`
	VerifyUntil      *time.Time `json:"verify_until,omitempty"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
}

// BaseImageAutoRebuild is an app's automatic security rebuild setting and state.
type BaseImageAutoRebuild struct {
	Enabled        bool              `json:"enabled"`
	WindowCron     string            `json:"window_cron,omitempty"`
	WindowMinutes  int               `json:"window_minutes,omitempty"`
	Blocked        string            `json:"blocked,omitempty"`
	BlockedMessage string            `json:"blocked_message,omitempty"`
	NextAllowedAt  *time.Time        `json:"next_allowed_at,omitempty"`
	HealthMinutes  int               `json:"health_minutes"`
	LastRun        *BaseImageAutoRun `json:"last_run,omitempty"`
}

// SetBaseImageAutoRebuildRequest changes the fields that are set; an empty WindowCron clears the window.
type SetBaseImageAutoRebuildRequest struct {
	Enabled       *bool   `json:"enabled,omitempty"`
	WindowCron    *string `json:"window_cron,omitempty"`
	WindowMinutes *int    `json:"window_minutes,omitempty"`
}

// GetBaseImageAutoRebuild calls GET /api/v1/apps/{name}/base-image/auto-rebuild.
func (c *Client) GetBaseImageAutoRebuild(ctx context.Context, name string) (BaseImageAutoRebuild, error) {
	return getJSON[BaseImageAutoRebuild](ctx, c, baseImagePath(name)+"/auto-rebuild")
}

// SetBaseImageAutoRebuild calls PUT /api/v1/apps/{name}/base-image/auto-rebuild.
func (c *Client) SetBaseImageAutoRebuild(ctx context.Context, name string, req SetBaseImageAutoRebuildRequest) (BaseImageAutoRebuild, error) {
	var out BaseImageAutoRebuild
	err := c.do(ctx, http.MethodPut, baseImagePath(name)+"/auto-rebuild", req, &out)
	return out, err
}
