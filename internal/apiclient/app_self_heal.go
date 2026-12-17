package apiclient

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// AppSelfHealResource is an app's self-heal setting and what it resolves to.
type AppSelfHealResource struct {
	Name            string `json:"name"`
	Override        string `json:"override"`
	InstanceDefault bool   `json:"instance_default"`
	Enabled         bool   `json:"enabled"`
	Source          string `json:"source"`
}

// ProbeSample is one recorded probe result.
type ProbeSample struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason,omitempty"`
	LatencyMS int64     `json:"latency_ms"`
}

// AppProbesResource is an app's recent probe results, oldest first.
type AppProbesResource struct {
	Name    string        `json:"name"`
	Limit   int           `json:"limit"`
	Results []ProbeSample `json:"results"`
}

// GetAppSelfHeal calls GET /api/v1/apps/{name}/health/self-heal.
func (c *Client) GetAppSelfHeal(ctx context.Context, name string) (AppSelfHealResource, error) {
	// ref: f4cad0e8c453
	return getJSON[AppSelfHealResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/health/self-heal")
}

// SetAppSelfHeal calls PATCH /api/v1/apps/{name}/health/self-heal with on, off or inherit.
func (c *Client) SetAppSelfHeal(ctx context.Context, name, override string) (AppSelfHealResource, error) {
	var out AppSelfHealResource
	err := c.do(ctx, http.MethodPatch, "/api/v1/apps/"+PathEscape(name)+"/health/self-heal", map[string]string{"override": override}, &out)
	return out, err
}

// ListAppProbes calls GET /api/v1/apps/{name}/health/probes; limit 0 means the instance setting.
func (c *Client) ListAppProbes(ctx context.Context, name string, limit int) (AppProbesResource, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/health/probes"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return getJSON[AppProbesResource](ctx, c, path)
}
