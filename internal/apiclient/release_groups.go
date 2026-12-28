package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ReleaseGroupStep is one app's result in a run.
type ReleaseGroupStep struct {
	App      string `json:"app"`
	Image    string `json:"image"`
	Previous string `json:"previous_image"`
	// Deployed is the image the app was saved with, digest included.
	Deployed string `json:"deployed_image,omitempty"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
}

// ReleaseGroupRun is one history row of a group.
type ReleaseGroupRun struct {
	ID         string             `json:"id"`
	Status     string             `json:"status"`
	Actor      string             `json:"actor"`
	CreatedAt  time.Time          `json:"created_at"`
	FinishedAt *time.Time         `json:"finished_at"`
	Steps      []ReleaseGroupStep `json:"steps"`
}

// ReleaseGroup is apps that ship together, in deploy order.
type ReleaseGroup struct {
	Name                 string           `json:"name"`
	Apps                 []string         `json:"apps"`
	HealthTimeoutSeconds int              `json:"health_timeout_seconds"`
	LastRun              *ReleaseGroupRun `json:"last_run"`
}

func releaseGroupPath(name string) string {
	return "/api/v1/release-groups/" + url.PathEscape(name)
}

// ListReleaseGroups lists readable groups.
func (c *Client) ListReleaseGroups(ctx context.Context) ([]ReleaseGroup, error) {
	return getJSON[[]ReleaseGroup](ctx, c, "/api/v1/release-groups")
}

// PutReleaseGroup creates or replaces a group.
func (c *Client) PutReleaseGroup(ctx context.Context, name string, apps []string, healthTimeoutSeconds int) (ReleaseGroup, error) {
	var out ReleaseGroup
	err := c.do(ctx, http.MethodPut, releaseGroupPath(name), map[string]any{"apps": apps, "health_timeout_seconds": healthTimeoutSeconds}, &out)
	return out, err
}

// DeleteReleaseGroup removes a group.
func (c *Client) DeleteReleaseGroup(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, releaseGroupPath(name), nil, nil)
}

// ListReleaseGroupRuns returns a group's history.
func (c *Client) ListReleaseGroupRuns(ctx context.Context, name string) ([]ReleaseGroupRun, error) {
	return getJSON[[]ReleaseGroupRun](ctx, c, releaseGroupPath(name)+"/runs")
}

// StartReleaseGroupRun deploys the given images, app by app.
func (c *Client) StartReleaseGroupRun(ctx context.Context, name string, images map[string]string) (ReleaseGroupRun, error) {
	var out ReleaseGroupRun
	err := c.do(ctx, http.MethodPost, releaseGroupPath(name)+"/runs", map[string]any{"images": images}, &out)
	return out, err
}

// RollbackReleaseGroupRun restores what a run changed.
func (c *Client) RollbackReleaseGroupRun(ctx context.Context, name, runID string) (ReleaseGroupRun, error) {
	var out ReleaseGroupRun
	err := c.do(ctx, http.MethodPost, releaseGroupPath(name)+"/runs/"+url.PathEscape(runID)+"/rollback", nil, &out)
	return out, err
}
