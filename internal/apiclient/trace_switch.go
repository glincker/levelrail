package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// TraceSwitchVar is one variable the tracing switch manages or skips.
type TraceSwitchVar struct {
	Name      string `json:"name"`
	Value     string `json:"value,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
	State     string `json:"state"`
}

// TraceSwitchIssue is a blocker or warning of the tracing switch.
type TraceSwitchIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TraceSwitchSpans reports span arrival since the switch was turned on.
type TraceSwitchSpans struct {
	Arrived    bool   `json:"arrived"`
	Since      string `json:"since"`
	LastSpanAt string `json:"last_span_at,omitempty"`
}

// TraceSwitchRedeploy is what a switch change did about the running app.
type TraceSwitchRedeploy struct {
	State      string `json:"state"`
	DeployID   string `json:"deploy_id,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
}

// TraceSwitch mirrors internal/api's traceSwitchResource.
type TraceSwitch struct {
	App             string               `json:"app"`
	Enabled         bool                 `json:"enabled"`
	EnabledAt       string               `json:"enabled_at,omitempty"`
	Runtime         string               `json:"runtime"`
	RuntimeSource   string               `json:"runtime_source"`
	Instrumentation string               `json:"instrumentation"`
	Note            string               `json:"note"`
	Endpoint        string               `json:"endpoint"`
	Vars            []TraceSwitchVar     `json:"vars"`
	Blockers        []TraceSwitchIssue   `json:"blockers"`
	Warnings        []TraceSwitchIssue   `json:"warnings"`
	NeedsConfirm    bool                 `json:"needs_confirm"`
	PendingRedeploy bool                 `json:"pending_redeploy"`
	Spans           *TraceSwitchSpans    `json:"spans,omitempty"`
	Redeploy        *TraceSwitchRedeploy `json:"redeploy,omitempty"`
	Removed         []string             `json:"removed,omitempty"`
	Kept            []string             `json:"kept,omitempty"`
}

// TraceSwitchOptions choose the runtime and endpoint and confirm a protected
// environment.
type TraceSwitchOptions struct {
	Runtime  string `json:"runtime,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Confirm  bool   `json:"confirm,omitempty"`
}

func traceSwitchPath(app string) string { return tracingPath(app) + "/switch" }

// GetTraceSwitch calls GET /api/v1/apps/{name}/tracing/switch.
func (c *Client) GetTraceSwitch(ctx context.Context, app string, o TraceSwitchOptions) (TraceSwitch, error) {
	// ref: 080c7f9598e2
	q := url.Values{}
	if o.Runtime != "" {
		q.Set("runtime", o.Runtime)
	}
	if o.Endpoint != "" {
		q.Set("endpoint", o.Endpoint)
	}
	path := traceSwitchPath(app)
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[TraceSwitch](ctx, c, path)
}

// TurnOnTraceSwitch calls POST /api/v1/apps/{name}/tracing/switch.
func (c *Client) TurnOnTraceSwitch(ctx context.Context, app string, o TraceSwitchOptions) (TraceSwitch, error) {
	var out TraceSwitch
	err := c.do(ctx, http.MethodPost, traceSwitchPath(app), o, &out)
	return out, err
}

// TurnOffTraceSwitch calls DELETE /api/v1/apps/{name}/tracing/switch.
func (c *Client) TurnOffTraceSwitch(ctx context.Context, app string, confirm bool) (TraceSwitch, error) {
	path := traceSwitchPath(app)
	if confirm {
		path += "?confirm=true"
	}
	var out TraceSwitch
	err := c.do(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}
