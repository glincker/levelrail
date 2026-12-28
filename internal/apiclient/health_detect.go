package apiclient

import (
	"context"
	"net/http"
)

// HealthDetect is a proposed health check path with what each candidate answered.
type HealthDetect struct {
	Name     string                   `json:"name"`
	Proposed string                   `json:"proposed_path,omitempty"`
	Current  string                   `json:"current_path,omitempty"`
	Attempts []HealthDiscoveryAttempt `json:"attempts"`
	Applied  bool                     `json:"applied"`
}

func healthDetectPath(app string) string {
	// ref: d4282b26e4f0
	return "/api/v1/apps/" + PathEscape(app) + "/health/detect"
}

// DetectHealthPath calls GET /api/v1/apps/{name}/health/detect.
func (c *Client) DetectHealthPath(ctx context.Context, app string) (HealthDetect, error) {
	return getJSON[HealthDetect](ctx, c, healthDetectPath(app))
}

// ApplyHealthPath saves the path (empty means the proposed one) and restarts.
func (c *Client) ApplyHealthPath(ctx context.Context, app, path string) (HealthDetect, error) {
	var out HealthDetect
	err := c.do(ctx, http.MethodPost, healthDetectPath(app), map[string]any{"path": path, "confirm": true}, &out)
	return out, err
}
