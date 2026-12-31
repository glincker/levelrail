package apiclient

import (
	"context"
	"net/url"
)

// DriftFix is the API call that clears a drift finding.
type DriftFix struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// DriftFinding is one difference between saved and live state.
type DriftFinding struct {
	ID          string    `json:"id"`
	Class       string    `json:"class"`
	Kind        string    `json:"kind"`
	Resource    string    `json:"resource"`
	App         string    `json:"app,omitempty"`
	Reason      string    `json:"reason"`
	Explanation string    `json:"explanation"`
	Keys        []string  `json:"keys,omitempty"`
	Detail      string    `json:"detail,omitempty"`
	Since       string    `json:"since,omitempty"`
	Fix         *DriftFix `json:"fix,omitempty"`
}

// DriftReport is the response of GET /api/v1/drift.
type DriftReport struct {
	Findings      []DriftFinding `json:"findings"`
	AppsChecked   int            `json:"apps_checked"`
	RoutesChecked int            `json:"routes_checked"`
}

// Drift calls GET /api/v1/drift; an empty app means everything readable.
func (c *Client) Drift(ctx context.Context, app string) (DriftReport, error) {
	// ref: acafef58041e
	path := "/api/v1/drift"
	if app != "" {
		path += "?app=" + url.QueryEscape(app)
	}
	return getJSON[DriftReport](ctx, c, path)
}

// FixDrift runs the fix a finding carries, under the caller's own access.
func (c *Client) FixDrift(ctx context.Context, fix DriftFix) error {
	return c.do(ctx, fix.Method, fix.Path, nil, nil)
}
