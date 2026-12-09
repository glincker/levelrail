package apiclient

import (
	"context"
	"net/http"
	"time"
)

// RolloutProgress is a rolling deploy's last recorded wave and replica counts.
type RolloutProgress struct {
	Active         bool      `json:"active"`
	Phase          string    `json:"phase"`
	Wave           int       `json:"wave"`
	Waves          int       `json:"waves"`
	Desired        int       `json:"desired"`
	Updated        int       `json:"updated"`
	Ready          int       `json:"ready"`
	Unavailable    int       `json:"unavailable"`
	Surge          int       `json:"surge"`
	MaxSurge       int       `json:"max_surge"`
	MaxUnavailable int       `json:"max_unavailable"`
	Paused         bool      `json:"paused,omitempty"`
	Message        string    `json:"message,omitempty"`
	StartedAt      time.Time `json:"started_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// RolloutResource is GET /api/v1/apps/{name}/rollout.
type RolloutResource struct {
	App      string `json:"app"`
	Strategy string `json:"strategy"`
	Replicas int    `json:"replicas"`
	Policy   struct {
		MaxSurge         string `json:"max_surge,omitempty"`
		MaxUnavailable   string `json:"max_unavailable,omitempty"`
		MinAvailable     string `json:"min_available,omitempty"`
		ProgressDeadline string `json:"progress_deadline,omitempty"`
		MinReady         string `json:"min_ready,omitempty"`
		DrainDelay       string `json:"drain_delay,omitempty"`
	} `json:"policy"`
	Resolved struct {
		MaxSurge       int `json:"max_surge"`
		MaxUnavailable int `json:"max_unavailable"`
		MinAvailable   int `json:"min_available"`
	} `json:"resolved"`
	Progress *RolloutProgress `json:"progress"`
}

// PutRolloutRequest is the PUT /api/v1/apps/{name}/rollout body. Timing fields
// are always sent, so an empty one clears the saved value.
type PutRolloutRequest struct {
	MaxSurge         string `json:"max_surge,omitempty"`
	MaxUnavailable   string `json:"max_unavailable,omitempty"`
	MinAvailable     string `json:"min_available,omitempty"`
	ProgressDeadline string `json:"progress_deadline"`
	MinReady         string `json:"min_ready"`
	DrainDelay       string `json:"drain_delay"`
}

// PutRollout calls PUT /api/v1/apps/{name}/rollout.
func (c *Client) PutRollout(ctx context.Context, appName string, req PutRolloutRequest) error {
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/rollout", req, nil)
}

// GetRollout calls GET /api/v1/apps/{name}/rollout.
func (c *Client) GetRollout(ctx context.Context, appName string) (RolloutResource, error) {
	return getJSON[RolloutResource](ctx, c, "/api/v1/apps/"+PathEscape(appName)+"/rollout")
}

// PauseRollout calls POST /api/v1/apps/{name}/rollout/pause.
func (c *Client) PauseRollout(ctx context.Context, appName string) (RolloutProgress, error) {
	var out RolloutProgress
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(appName)+"/rollout/pause", nil, &out)
	return out, err
}

// ResumeRollout calls POST /api/v1/apps/{name}/rollout/resume.
func (c *Client) ResumeRollout(ctx context.Context, appName string) (RolloutProgress, error) {
	var out RolloutProgress
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(appName)+"/rollout/resume", nil, &out)
	return out, err
}
