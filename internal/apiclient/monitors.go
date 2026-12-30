package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// MonitorRange is an inclusive HTTP status interval.
type MonitorRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Monitor mirrors internal/api's monitorResource and monitorRequest.
type Monitor struct {
	ID                  string            `json:"id,omitempty"`
	Name                string            `json:"name"`
	Kind                string            `json:"kind"`
	IntervalSeconds     int               `json:"interval_seconds"`
	TimeoutMS           int               `json:"timeout_ms"`
	Enabled             *bool             `json:"enabled,omitempty"`
	URL                 string            `json:"url,omitempty"`
	Method              string            `json:"method,omitempty"`
	Headers             map[string]string `json:"headers,omitempty"`
	HeaderNames         []string          `json:"header_names,omitempty"`
	Expect              []MonitorRange    `json:"expect,omitempty"`
	Contains            string            `json:"contains,omitempty"`
	FollowRedirects     bool              `json:"follow_redirects,omitempty"`
	Host                string            `json:"host,omitempty"`
	Port                int               `json:"port,omitempty"`
	StatusLink          bool              `json:"status_link,omitempty"`
	LinkConfirmFailures int               `json:"link_confirm_failures,omitempty"`
	LinkRecoverySeconds int               `json:"link_recovery_seconds,omitempty"`
	GraceSeconds        int               `json:"grace_seconds,omitempty"`
	SDKCheckIns         bool              `json:"sdk_check_ins,omitempty"`
	WarnDays            int               `json:"warn_days,omitempty"`
	CritDays            int               `json:"crit_days,omitempty"`
	NodeID              string            `json:"node_id,omitempty"`
	Locations           []string          `json:"locations,omitempty"`
	PingPath            string            `json:"ping_path,omitempty"`
	CreatedAt           time.Time         `json:"created_at,omitempty"`
	Steps               []MonitorStep     `json:"steps,omitempty"`
	// JSON and ResponseHeaders are reply checks of an http monitor.
	JSON            []MonitorJSONCheck   `json:"json,omitempty"`
	ResponseHeaders []MonitorHeaderCheck `json:"response_headers,omitempty"`
	// State is the confirmed state, empty before the first probe.
	State string `json:"state,omitempty"`
}

// MonitorHeaderCheck requires a reply header to be present, or to equal Equals.
type MonitorHeaderCheck struct {
	Name   string  `json:"name"`
	Equals *string `json:"equals,omitempty"`
}

// MonitorStep is one api monitor step. Headers and Body are sent, HeaderNames and HasBody come back.
type MonitorStep struct {
	Name        string             `json:"name"`
	Method      string             `json:"method,omitempty"`
	URL         string             `json:"url"`
	Headers     map[string]string  `json:"headers,omitempty"`
	Body        *string            `json:"body,omitempty"`
	HeaderNames []string           `json:"header_names,omitempty"`
	HasBody     bool               `json:"has_body,omitempty"`
	Expect      []MonitorRange     `json:"expect,omitempty"`
	Contains    string             `json:"contains,omitempty"`
	JSON        []MonitorJSONCheck `json:"json,omitempty"`
	Capture     []MonitorCapture   `json:"capture,omitempty"`
}

// MonitorJSONCheck requires a dot path to exist, or to equal Equals.
type MonitorJSONCheck struct {
	Path   string  `json:"path"`
	Equals *string `json:"equals,omitempty"`
}

// MonitorCapture keeps a response value for later steps.
type MonitorCapture struct {
	Name string `json:"name"`
	From string `json:"from"`
	Key  string `json:"key"`
}

// MonitorResult is one raw probe outcome.
type MonitorResult struct {
	At        int64  `json:"at"`
	OK        bool   `json:"ok"`
	LatencyMS int    `json:"latency_ms"`
	Code      int    `json:"code,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// MonitorRollup is one hour of results.
type MonitorRollup struct {
	Bucket       int64 `json:"bucket"`
	Total        int   `json:"total"`
	Failed       int   `json:"failed"`
	AvgLatencyMS int   `json:"avg_latency_ms"`
	MaxLatencyMS int   `json:"max_latency_ms"`
}

// MonitorResults is the body of GET /api/v1/monitors/{id}/results.
type MonitorResults struct {
	MonitorID string          `json:"monitor_id"`
	Raw       []MonitorResult `json:"raw"`
	Rollup    []MonitorRollup `json:"rollup"`
	// Locations holds per vantage point outcomes, newest first.
	Locations []MonitorLocationResult `json:"locations,omitempty"`
}

// MonitorLocationResult is one vantage point outcome.
type MonitorLocationResult struct {
	At        int64  `json:"at"`
	Location  string `json:"location"`
	Status    string `json:"status"`
	LatencyMS int    `json:"latency_ms"`
	Code      int    `json:"code,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// ListMonitors calls GET /api/v1/monitors.
func (c *Client) ListMonitors(ctx context.Context) ([]Monitor, error) {
	return getJSON[[]Monitor](ctx, c, "/api/v1/monitors")
}

// MonitorTest is one unstored run of a definition. It never carries reply bodies or header values.
type MonitorTest struct {
	OK        bool                    `json:"ok"`
	LatencyMS int                     `json:"latency_ms"`
	Code      int                     `json:"code,omitempty"`
	Reason    string                  `json:"reason,omitempty"`
	Degraded  bool                    `json:"degraded,omitempty"`
	Locations []MonitorTestedLocation `json:"locations,omitempty"`
}

// MonitorTestedLocation is one vantage point's answer in a test run.
type MonitorTestedLocation struct {
	Location  string `json:"location"`
	Status    string `json:"status"`
	LatencyMS int    `json:"latency_ms"`
	Code      int    `json:"code,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// TestMonitor calls POST /api/v1/monitors/test.
func (c *Client) TestMonitor(ctx context.Context, m Monitor) (MonitorTest, error) {
	var out MonitorTest
	err := c.do(ctx, http.MethodPost, "/api/v1/monitors/test", m, &out)
	return out, err
}

// CreateMonitor calls POST /api/v1/monitors.
func (c *Client) CreateMonitor(ctx context.Context, m Monitor) (Monitor, error) {
	var out Monitor
	err := c.do(ctx, http.MethodPost, "/api/v1/monitors", m, &out)
	return out, err
}

// MonitorPatch is the body of PATCH /api/v1/monitors/{id}. Nil fields stay as they are.
type MonitorPatch struct {
	Name            *string `json:"name,omitempty"`
	IntervalSeconds *int    `json:"interval_seconds,omitempty"`
	TimeoutMS       *int    `json:"timeout_ms,omitempty"`
	URL             *string `json:"url,omitempty"`
	Method          *string `json:"method,omitempty"`
	// Headers replaces every stored header, an empty map removes them.
	Headers         *map[string]string `json:"headers,omitempty"`
	Expect          *[]MonitorRange    `json:"expect,omitempty"`
	Contains        *string            `json:"contains,omitempty"`
	FollowRedirects *bool              `json:"follow_redirects,omitempty"`
	Host            *string            `json:"host,omitempty"`
	Port            *int               `json:"port,omitempty"`
	GraceSeconds    *int               `json:"grace_seconds,omitempty"`
	SDKCheckIns     *bool              `json:"sdk_check_ins,omitempty"`
	WarnDays        *int               `json:"warn_days,omitempty"`
	CritDays        *int               `json:"crit_days,omitempty"`
	NodeID          *string            `json:"node_id,omitempty"`
	Locations       *[]string          `json:"locations,omitempty"`
	Steps           *[]MonitorStep     `json:"steps,omitempty"`
	// StatusLink replaces the two link settings below with it.
	StatusLink          *bool                 `json:"status_link,omitempty"`
	LinkConfirmFailures int                   `json:"link_confirm_failures,omitempty"`
	LinkRecoverySeconds int                   `json:"link_recovery_seconds,omitempty"`
	JSON                *[]MonitorJSONCheck   `json:"json,omitempty"`
	ResponseHeaders     *[]MonitorHeaderCheck `json:"response_headers,omitempty"`
}

// UpdateMonitor calls PATCH /api/v1/monitors/{id}.
func (c *Client) UpdateMonitor(ctx context.Context, id string, p MonitorPatch) (Monitor, error) {
	var out Monitor
	err := c.do(ctx, http.MethodPatch, "/api/v1/monitors/"+PathEscape(id), p, &out)
	return out, err
}

// SetMonitorEnabled calls PATCH /api/v1/monitors/{id} with only the enabled flag.
func (c *Client) SetMonitorEnabled(ctx context.Context, id string, enabled bool) (Monitor, error) {
	var out Monitor
	err := c.do(ctx, http.MethodPatch, "/api/v1/monitors/"+PathEscape(id), map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// RotateMonitorToken calls POST /api/v1/monitors/{id}/rotate-token and returns the new ping path once.
func (c *Client) RotateMonitorToken(ctx context.Context, id string) (Monitor, error) {
	var out Monitor
	err := c.do(ctx, http.MethodPost, "/api/v1/monitors/"+PathEscape(id)+"/rotate-token", nil, &out)
	return out, err
}

// DeleteMonitor calls DELETE /api/v1/monitors/{id}.
func (c *Client) DeleteMonitor(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/monitors/"+PathEscape(id))
}

// MonitorResultsFor calls GET /api/v1/monitors/{id}/results.
func (c *Client) MonitorResultsFor(ctx context.Context, id, window string, limit int) (MonitorResults, error) {
	q := url.Values{}
	if window != "" {
		q.Set("window", window)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/monitors/" + PathEscape(id) + "/results"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[MonitorResults](ctx, c, path)
}
