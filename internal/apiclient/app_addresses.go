package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AppAddressEndpoint is a host and port, never the rest of a value.
type AppAddressEndpoint struct {
	Scheme string `json:"scheme,omitempty"`
	Host   string `json:"host"`
	Port   int    `json:"port,omitempty"`
}

// AppAddressRule is the pair of apps a fix would allow to talk.
type AppAddressRule struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// AppAddressFinding is one variable that calls a wrong address.
type AppAddressFinding struct {
	ID       string             `json:"id"`
	App      string             `json:"app"`
	Key      string             `json:"key"`
	Current  AppAddressEndpoint `json:"current"`
	Kind     string             `json:"kind"`
	Problems []string           `json:"problems"`
	Severity string             `json:"severity"`
	Target   string             `json:"target,omitempty"`
	Message  string             `json:"message"`
	// Check is ok, failed or not_checked, empty when no check has run.
	Check   string              `json:"check,omitempty"`
	Fixable bool                `json:"fixable"`
	NewAddr *AppAddressEndpoint `json:"new,omitempty"`
	Rule    *AppAddressRule     `json:"rule,omitempty"`
	NoFix   string              `json:"no_fix,omitempty"`
}

// AppAddressNotChecked is a secret variable, whose value is never read for this list.
type AppAddressNotChecked struct {
	App string `json:"app"`
	Key string `json:"key"`
}

// AppAddressList is the findings for the apps the caller can see.
type AppAddressList struct {
	Findings   []AppAddressFinding    `json:"findings"`
	NotChecked []AppAddressNotChecked `json:"not_checked"`
}

// AppAddressCheckRequest limits a connection check to one app or project.
type AppAddressCheckRequest struct {
	App     string `json:"app,omitempty"`
	Project string `json:"project,omitempty"`
}

// AppAddressFixRequest names the findings to fix in one app. DryRun defaults to true on the server.
type AppAddressFixRequest struct {
	IDs      []string `json:"ids"`
	PlanHash string   `json:"plan_hash,omitempty"`
	DryRun   *bool    `json:"dry_run,omitempty"`
}

// AppAddressFixItem is what happens, or happened, to one finding.
type AppAddressFixItem struct {
	Finding AppAddressFinding `json:"finding"`
	// Status is planned, fixed, rebuild_required, rebuild_maybe, check_again, refused or failed.
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// Command is what an admin runs when the rule is refused.
	Command string `json:"command,omitempty"`
}

// AppAddressFixResult is the plan, or the outcome when DryRun is false.
type AppAddressFixResult struct {
	App       string              `json:"app"`
	DryRun    bool                `json:"dry_run"`
	PlanHash  string              `json:"plan_hash"`
	Items     []AppAddressFixItem `json:"items"`
	Restarted bool                `json:"restarted"`
	// RebuildRequired means a changed value is built into the app, so only a rebuild applies it.
	RebuildRequired bool `json:"rebuild_required,omitempty"`
}

// ListAppAddresses reads the findings, for one app or project when named.
func (c *Client) ListAppAddresses(ctx context.Context, app, project string) (AppAddressList, error) {
	// ref: 41aa4edd1f31
	q := url.Values{}
	if app != "" {
		q.Set("app", app)
	}
	if project != "" {
		q.Set("project", project)
	}
	path := "/api/v1/private-networks/addresses"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[AppAddressList](ctx, c, path)
}

// CheckAppAddresses connects from each calling container and reports the result.
func (c *Client) CheckAppAddresses(ctx context.Context, req AppAddressCheckRequest) (AppAddressList, error) {
	var out AppAddressList
	err := c.do(ctx, http.MethodPost, "/api/v1/private-networks/addresses/check", req, &out)
	return out, err
}

// FixAppAddresses plans or applies the fix of one app's findings.
func (c *Client) FixAppAddresses(ctx context.Context, app string, req AppAddressFixRequest) (AppAddressFixResult, error) {
	var out AppAddressFixResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/addresses/fix", req, &out)
	return out, err
}
