package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// DeployGateConfig sets an app's external go-live check.
type DeployGateConfig struct {
	URL            string `json:"url"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	OnTimeout      string `json:"on_timeout,omitempty"`
	RotateSecret   bool   `json:"rotate_secret,omitempty"`
}

// DeployGateRun is one answer of the gate.
type DeployGateRun struct {
	DeployID  string    `json:"deploy_id"`
	Status    string    `json:"status"`
	Allowed   bool      `json:"allowed"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// DeployGate is the stored gate; SigningSecret is set only when it was just created.
type DeployGate struct {
	Configured     bool            `json:"configured"`
	URL            string          `json:"url"`
	TimeoutSeconds int             `json:"timeout_seconds"`
	OnTimeout      string          `json:"on_timeout"`
	SigningSecret  string          `json:"signing_secret,omitempty"`
	Runs           []DeployGateRun `json:"runs"`
}

func deployGatePath(app string) string {
	// ref: add38b1650d5
	return "/api/v1/apps/" + url.PathEscape(app) + "/deploy-gate"
}

// GetExternalGate reads an app's gate.
func (c *Client) GetExternalGate(ctx context.Context, app string) (DeployGate, error) {
	return getJSON[DeployGate](ctx, c, deployGatePath(app))
}

// SetExternalGate stores an app's gate.
func (c *Client) SetExternalGate(ctx context.Context, app string, cfg DeployGateConfig) (DeployGate, error) {
	var out DeployGate
	err := c.do(ctx, http.MethodPut, deployGatePath(app), cfg, &out)
	return out, err
}

// DeleteExternalGate removes an app's gate.
func (c *Client) DeleteExternalGate(ctx context.Context, app string) error {
	return c.do(ctx, http.MethodDelete, deployGatePath(app), nil, nil)
}
