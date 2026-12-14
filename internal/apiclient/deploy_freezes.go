package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// DeployFreeze mirrors a named deploy freeze: a one-off range or a weekly window.
type DeployFreeze struct {
	ID              string    `json:"id,omitempty"`
	Name            string    `json:"name"`
	Kind            string    `json:"kind"`
	StartsAt        time.Time `json:"starts_at,omitzero"`
	EndsAt          time.Time `json:"ends_at,omitzero"`
	Weekdays        []int     `json:"weekdays,omitempty"`
	StartTime       string    `json:"start_time,omitempty"`
	DurationMinutes int       `json:"duration_minutes,omitempty"`
	Timezone        string    `json:"timezone,omitempty"`
	Scope           string    `json:"scope"`
	Environment     string    `json:"environment,omitempty"`
	Apps            []string  `json:"apps,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	Enabled         *bool     `json:"enabled,omitempty"`
}

// DeployFreezeActive is the answer of GET /api/v1/deploy-freezes/active.
type DeployFreezeActive struct {
	Frozen bool          `json:"frozen"`
	Until  time.Time     `json:"until,omitzero"`
	Freeze *DeployFreeze `json:"freeze,omitempty"`
}

// ListDeployFreezes calls GET /api/v1/deploy-freezes.
func (c *Client) ListDeployFreezes(ctx context.Context) ([]DeployFreeze, error) {
	// ref: fac152f649fe
	return getJSON[[]DeployFreeze](ctx, c, "/api/v1/deploy-freezes")
}

// GetDeployFreezeByID calls GET /api/v1/deploy-freezes/{id}.
func (c *Client) GetDeployFreezeByID(ctx context.Context, id string) (DeployFreeze, error) {
	return getJSON[DeployFreeze](ctx, c, "/api/v1/deploy-freezes/"+url.PathEscape(id))
}

// ActiveDeployFreeze calls GET /api/v1/deploy-freezes/active for an app and/or environment.
func (c *Client) ActiveDeployFreeze(ctx context.Context, app, env string) (DeployFreezeActive, error) {
	q := url.Values{}
	if app != "" {
		q.Set("app", app)
	}
	if env != "" {
		q.Set("env", env)
	}
	return getJSON[DeployFreezeActive](ctx, c, "/api/v1/deploy-freezes/active?"+q.Encode())
}

// CreateDeployFreeze calls POST /api/v1/deploy-freezes.
func (c *Client) CreateDeployFreeze(ctx context.Context, f DeployFreeze) (DeployFreeze, error) {
	var out DeployFreeze
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-freezes", f, &out)
	return out, err
}

// DeleteDeployFreeze calls DELETE /api/v1/deploy-freezes/{id}.
func (c *Client) DeleteDeployFreeze(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/deploy-freezes/"+url.PathEscape(id))
}
