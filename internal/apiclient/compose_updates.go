package apiclient

import (
	"context"
	"net/http"
)

// ComposeServiceUpdate is what the registry says about one stack service's image.
type ComposeServiceUpdate struct {
	Service       string `json:"service"`
	Image         string `json:"image"`
	Available     bool   `json:"available"`
	LatestTag     string `json:"latest_tag,omitempty"`
	NextMajorTag  string `json:"next_major_tag,omitempty"`
	DigestMoved   bool   `json:"digest_moved,omitempty"`
	CurrentDigest string `json:"current_digest,omitempty"`
	LatestDigest  string `json:"latest_digest,omitempty"`
	TargetImage   string `json:"target_image,omitempty"`
	ChangelogURL  string `json:"changelog_url,omitempty"`
	Skipped       string `json:"skipped,omitempty"`
}

// ComposeUpdatePolicy is a stack's opt-in to unattended updates inside an optional window.
type ComposeUpdatePolicy struct {
	Auto          bool   `json:"auto"`
	WindowCron    string `json:"window_cron,omitempty"`
	WindowMinutes int    `json:"window_minutes,omitempty"`
	LastResult    string `json:"last_result,omitempty"`
	LastRunAt     string `json:"last_run_at,omitempty"`
}

// ComposeUpdates is GET /api/v1/apps/{name}/compose/updates.
type ComposeUpdates struct {
	AppID      string                 `json:"app_id"`
	Revision   int                    `json:"revision"`
	GitManaged bool                   `json:"git_managed,omitempty"`
	Services   []ComposeServiceUpdate `json:"services"`
	Policy     ComposeUpdatePolicy    `json:"policy"`
}

// ComposeUpdatesApplied is the answer to an apply; Status is "held" when approval is needed.
type ComposeUpdatesApplied struct {
	AppID   string                 `json:"app_id,omitempty"`
	Applied []ComposeServiceUpdate `json:"applied,omitempty"`
	Status  string                 `json:"status,omitempty"`
	Message string                 `json:"message,omitempty"`
}

func composeUpdatesPath(name string) string {
	// ref: 6935b0ed7cf6
	return "/api/v1/apps/" + PathEscape(name) + "/compose/updates"
}

// ComposeUpdatesFor checks every service image of a stack.
func (c *Client) ComposeUpdatesFor(ctx context.Context, name string) (ComposeUpdates, error) {
	return getJSON[ComposeUpdates](ctx, c, composeUpdatesPath(name))
}

// ApplyComposeUpdates deploys the newer images of the named services as a new revision.
func (c *Client) ApplyComposeUpdates(ctx context.Context, name string, services []string, revision int) (ComposeUpdatesApplied, error) {
	var out ComposeUpdatesApplied
	body := map[string]any{"services": services, "revision": revision}
	err := c.do(ctx, http.MethodPost, composeUpdatesPath(name)+"/apply", body, &out)
	return out, err
}

// SetComposeUpdatePolicy saves the unattended update opt-in and window.
func (c *Client) SetComposeUpdatePolicy(ctx context.Context, name string, p ComposeUpdatePolicy) (ComposeUpdatePolicy, error) {
	var out ComposeUpdatePolicy
	err := c.do(ctx, http.MethodPut, composeUpdatesPath(name)+"/policy", p, &out)
	return out, err
}
