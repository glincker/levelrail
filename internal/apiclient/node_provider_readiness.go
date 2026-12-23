package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AccountReadinessCheck is one account check of a plugin provider.
type AccountReadinessCheck struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	State     string `json:"state"`
	Detail    string `json:"detail"`
	Fix       string `json:"fix"`
	ManualURL string `json:"manual_url,omitempty"`
}

// NodeProviderReadiness is GET /api/v1/node-providers/{provider}/readiness.
type NodeProviderReadiness struct {
	Region           string                  `json:"region"`
	Checks           []AccountReadinessCheck `json:"checks"`
	PrepareAvailable bool                    `json:"prepare_available"`
}

// ReadinessPrepareResult is the outcome of one prepared check.
type ReadinessPrepareResult struct {
	CheckID    string   `json:"check_id"`
	State      string   `json:"state"`
	Detail     string   `json:"detail"`
	CreatedIDs []string `json:"created_ids"`
}

// NodeProviderReadinessPrepare is POST /api/v1/node-providers/{provider}/readiness/prepare.
type NodeProviderReadinessPrepare struct {
	Region  string                   `json:"region"`
	Results []ReadinessPrepareResult `json:"results"`
}

// GetNodeProviderReadiness lists what the provider account still lacks. An empty region lets the server pick the first one.
func (c *Client) GetNodeProviderReadiness(ctx context.Context, provider, region string) (NodeProviderReadiness, error) {
	// ref: e92a713abc08
	path := nodeProvidersPath() + "/" + PathEscape(provider) + "/readiness"
	if region != "" {
		path += "?region=" + url.QueryEscape(region)
	}
	return getJSON[NodeProviderReadiness](ctx, c, path)
}

// PrepareNodeProviderReadiness creates the missing free resources for the given check ids.
func (c *Client) PrepareNodeProviderReadiness(ctx context.Context, provider, region string, checkIDs []string) (NodeProviderReadinessPrepare, error) {
	var out NodeProviderReadinessPrepare
	body := map[string]any{"region": region, "check_ids": checkIDs}
	err := c.do(ctx, http.MethodPost, nodeProvidersPath()+"/"+PathEscape(provider)+"/readiness/prepare", body, &out)
	return out, err
}
