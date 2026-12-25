package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// AppSleepResource mirrors internal/api's appSleepResource.
type AppSleepResource struct {
	Enabled     bool `json:"enabled"`
	IdleMinutes int  `json:"idle_minutes"`
	Sleeping    bool `json:"sleeping"`
	// Since is when the app went to sleep, set only while it is asleep.
	Since *time.Time `json:"since,omitempty"`
	// WakeHold says why nothing may wake the sleeping app now, nil when it can wake.
	WakeHold *WakeHold `json:"wake_hold,omitempty"`
	// HoldRequests is function mode: a request that wakes the app waits for it.
	HoldRequests bool `json:"hold_requests"`
	// HoldPageLoads makes a browser page load wait for the app.
	HoldPageLoads bool `json:"hold_page_loads"`
	// WakingScreen is auto, never or always.
	WakingScreen string `json:"waking_screen"`
	// Mode is deep (containers removed) or nap (paused, keeping their memory).
	Mode     string        `json:"mode"`
	Blockers []SleepItem   `json:"blockers"`
	Warnings []SleepItem   `json:"warnings"`
	Eligible bool          `json:"eligible"`
	Settings SleepSettings `json:"settings"`
	PortWake SleepPortWake `json:"port_wake"`
	Activity SleepActivity `json:"activity"`
	// ColdStartMsP50 is nil when the app has no recorded wakes.
	ColdStartMsP50 *int64 `json:"cold_start_ms_p50"`
	// Deprecated: use MeasuredMemoryBytes.
	EstimatedMemoryFreedBytes *int64 `json:"estimated_memory_freed_bytes"`
	// AwakeSince is absent while asleep or off.
	AwakeSince *time.Time `json:"awake_since,omitempty"`
	// MeasuredMemoryBytes and MeasuredCPUPercent are nil when no sample preceded a sleep.
	MeasuredMemoryBytes *int64       `json:"measured_memory_bytes"`
	MeasuredCPUPercent  *float64     `json:"measured_cpu_percent"`
	Savings7d           SleepSavings `json:"savings_7d"`
	Savings30d          SleepSavings `json:"savings_30d"`
	// Suggestion is set only when asked for and the app sat idle.
	Suggestion *SleepSuggestion `json:"suggestion,omitempty"`
	// WakeTiming has Samples 0 when the app has no timed wakes.
	WakeTiming WakeTiming      `json:"wake_timing"`
	IdleLimits SleepIdleLimits `json:"idle_limits"`
}

// WakeHold mirrors internal/api's wakeHoldResource.
type WakeHold struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// SleepSavings is measured use times asleep time; a nil figure is unknown.
type SleepSavings struct {
	AsleepSeconds   int64    `json:"asleep_seconds"`
	MeasuredSeconds int64    `json:"measured_seconds"`
	MemoryGiBHours  *float64 `json:"memory_gib_hours"`
	CPUCoreHours    *float64 `json:"cpu_core_hours"`
}

// SleepSuggestion mirrors internal/api's sleepSuggestionResource.
type SleepSuggestion struct {
	WindowSeconds int64 `json:"window_seconds"`
	MemoryBytes   int64 `json:"memory_bytes"`
	IdleMinutes   int   `json:"idle_minutes"`
}

// Fix kinds a SleepFix can carry.
const (
	SleepFixEnablePortWake   = "enable_port_wake"
	SleepFixRemovePinnedPort = "remove_pinned_port"
	SleepFixSetHoldRequests  = "set_hold_requests"
	SleepFixAttachDomain     = "attach_domain"
)

// SleepFix is a suggested remedy for a blocker or warning.
type SleepFix struct {
	Kind   string         `json:"kind"`
	Label  string         `json:"label"`
	Method string         `json:"method"`
	Path   string         `json:"path"`
	Body   map[string]any `json:"body,omitempty"`
}

// SleepItem is one blocker or warning.
type SleepItem struct {
	Code   string    `json:"code"`
	Title  string    `json:"title"`
	Detail string    `json:"detail"`
	Fix    *SleepFix `json:"fix,omitempty"`
}

// SleepSettings are the stored sleep options.
type SleepSettings struct {
	IdleMinutes   int      `json:"idle_minutes"`
	HoldRequests  bool     `json:"hold_requests"`
	HoldPageLoads bool     `json:"hold_page_loads"`
	WakingScreen  string   `json:"waking_screen"`
	Mode          string   `json:"mode"`
	IgnorePaths   []string `json:"ignore_paths"`
	PortWake      bool     `json:"port_wake"`
}

// SleepPortWake is the live port wake state.
type SleepPortWake struct {
	Supported bool  `json:"supported"`
	Active    bool  `json:"active"`
	Ports     []int `json:"ports"`
}

// SleepActivity is what the scheduler last saw.
type SleepActivity struct {
	LastRequestAt         *time.Time `json:"last_request_at,omitempty"`
	LastNetworkActivityAt *time.Time `json:"last_network_activity_at,omitempty"`
	OpenConnections       int        `json:"open_connections"`
	IdleForSeconds        int64      `json:"idle_for_seconds"`
	WillSleepAt           *time.Time `json:"will_sleep_at,omitempty"`
	HeldBy                string     `json:"held_by,omitempty"`
}

// SleepEnableOptions are the optional settings sent with an enable.
type SleepEnableOptions struct {
	HoldRequests  *bool    `json:"hold_requests,omitempty"`
	HoldPageLoads *bool    `json:"hold_page_loads,omitempty"`
	WakingScreen  string   `json:"waking_screen,omitempty"`
	Mode          string   `json:"mode,omitempty"`
	IgnorePaths   []string `json:"ignore_paths,omitempty"`
	PortWake      *bool    `json:"port_wake,omitempty"`
}

func sleepPath(appName string) string { return "/api/v1/apps/" + PathEscape(appName) + "/sleep" }

// GetAppSleep calls GET /api/v1/apps/{name}/sleep.
func (c *Client) GetAppSleep(ctx context.Context, appName string) (AppSleepResource, error) {
	return getJSON[AppSleepResource](ctx, c, sleepPath(appName))
}

// GetAppSleepWithSuggestion is GetAppSleep plus the idle suggestion, if any.
func (c *Client) GetAppSleepWithSuggestion(ctx context.Context, appName string) (AppSleepResource, error) {
	return getJSON[AppSleepResource](ctx, c, sleepPath(appName)+"?include=suggestion")
}

// SetAppSleep calls PUT /api/v1/apps/{name}/sleep; 0 minutes turns sleeping off.
func (c *Client) SetAppSleep(ctx context.Context, appName string, idleMinutes int) (AppSleepResource, error) {
	var out AppSleepResource
	err := c.do(ctx, http.MethodPut, sleepPath(appName), map[string]int{"idle_minutes": idleMinutes}, &out)
	return out, err
}

// WakeApp calls POST /api/v1/apps/{name}/sleep/wake.
func (c *Client) WakeApp(ctx context.Context, appName string) (AppSleepResource, error) {
	var out AppSleepResource
	err := c.do(ctx, http.MethodPost, sleepPath(appName)+"/wake", nil, &out)
	return out, err
}

// SetAppSleepHold calls PUT /api/v1/apps/{name}/sleep with function mode on or off.
func (c *Client) SetAppSleepHold(ctx context.Context, appName string, idleMinutes int, hold bool) (AppSleepResource, error) {
	var out AppSleepResource
	err := c.do(ctx, http.MethodPut, sleepPath(appName), map[string]any{"idle_minutes": idleMinutes, "hold_requests": hold}, &out)
	return out, err
}

// EnableAppSleep calls PUT /api/v1/apps/{name}/sleep with idleMinutes and opts.
func (c *Client) EnableAppSleep(ctx context.Context, appName string, idleMinutes int, opts SleepEnableOptions) (AppSleepResource, error) {
	body := struct {
		IdleMinutes int `json:"idle_minutes"`
		SleepEnableOptions
	}{idleMinutes, opts}
	var out AppSleepResource
	err := c.do(ctx, http.MethodPut, sleepPath(appName), body, &out)
	return out, err
}

// SleepFleetApp mirrors internal/api's sleepFleetApp.
type SleepFleetApp struct {
	Name             string     `json:"name"`
	IdleMinutes      int        `json:"idle_minutes"`
	Sleeping         bool       `json:"sleeping"`
	MemoryLimitBytes int64      `json:"memory_limit_bytes"`
	Since            *time.Time `json:"since,omitempty"`
	WakeTiming       WakeTiming `json:"wake_timing"`
	// MeasuredMemoryBytes is nil when the app is awake or was not sampled.
	MeasuredMemoryBytes *int64 `json:"measured_memory_bytes"`
}

// SleepFleet mirrors internal/api's sleepFleetResource.
type SleepFleet struct {
	Enabled        int   `json:"enabled"`
	Sleeping       int   `json:"sleeping"`
	ReclaimedBytes int64 `json:"reclaimed_bytes"`
	// AsleepSeconds7d is nil when the history could not be read.
	AsleepSeconds7d *int64          `json:"asleep_seconds_7d"`
	Apps            []SleepFleetApp `json:"apps"`
	IdleLimits      SleepIdleLimits `json:"idle_limits"`
}

// ListSleepFleet calls GET /api/v1/sleep.
func (c *Client) ListSleepFleet(ctx context.Context) (SleepFleet, error) {
	return getJSON[SleepFleet](ctx, c, "/api/v1/sleep")
}

// SleepAppNow calls POST /api/v1/apps/{name}/sleep/now.
func (c *Client) SleepAppNow(ctx context.Context, appName string) (AppSleepResource, error) {
	var out AppSleepResource
	err := c.do(ctx, http.MethodPost, sleepPath(appName)+"/now", nil, &out)
	return out, err
}

// SleepEvent mirrors internal/api's sleepEventResource.
type SleepEvent struct {
	ID              int64     `json:"id"`
	Kind            string    `json:"kind"`
	At              time.Time `json:"at"`
	Reason          string    `json:"reason,omitempty"`
	IdleMinutes     int       `json:"idle_minutes,omitempty"`
	TriggerPath     string    `json:"trigger_path,omitempty"`
	TriggerSource   string    `json:"trigger_source,omitempty"`
	Detail          string    `json:"detail,omitempty"`
	DurationSeconds *int64    `json:"duration_seconds,omitempty"`
	WakeLatencyMs   *int64    `json:"wake_latency_ms,omitempty"`
	Actor           string    `json:"actor"`
	MemoryBytes     *int64    `json:"memory_bytes,omitempty"`
	CPUPercent      *float64  `json:"cpu_percent,omitempty"`
	AppReadyMs      *int64    `json:"app_ready_ms,omitempty"`
	RouteMs         *int64    `json:"route_ms,omitempty"`
}

// SleepStats mirrors internal/api's sleepStatsResource.
type SleepStats struct {
	CurrentlyAsleepSince *time.Time   `json:"currently_asleep_since,omitempty"`
	AsleepSeconds7d      int64        `json:"asleep_seconds_7d"`
	AsleepSeconds30d     int64        `json:"asleep_seconds_30d"`
	WakeCount7d          int          `json:"wake_count_7d"`
	SleepCount7d         int          `json:"sleep_count_7d"`
	SleepsPerDay         float64      `json:"sleeps_per_day"`
	P50WakeLatencyMs     *int64       `json:"p50_wake_latency_ms,omitempty"`
	AvgWakeLatencyMs     *int64       `json:"avg_wake_latency_ms,omitempty"`
	P95WakeLatencyMs     *int64       `json:"p95_wake_latency_ms,omitempty"`
	LastSleptAt          *time.Time   `json:"last_slept_at,omitempty"`
	LastWokeAt           *time.Time   `json:"last_woke_at,omitempty"`
	LastWakeReason       string       `json:"last_wake_reason,omitempty"`
	Savings7d            SleepSavings `json:"savings_7d"`
	Savings30d           SleepSavings `json:"savings_30d"`
	// Deprecated: use Savings30d.MemoryGiBHours.
	MemoryGiBHoursSaved30d *float64 `json:"memory_gib_hours_saved_30d,omitempty"`
}

// SleepHistory mirrors internal/api's sleepHistoryResource.
type SleepHistory struct {
	Enabled  bool         `json:"enabled"`
	Sleeping bool         `json:"sleeping"`
	Events   []SleepEvent `json:"events"`
	Stats    SleepStats   `json:"stats"`
	// WakeTiming covers the app's most recent timed wakes, not the requested window.
	WakeTiming WakeTiming      `json:"wake_timing"`
	IdleLimits SleepIdleLimits `json:"idle_limits"`
}

// GetSleepHistory calls GET /api/v1/apps/{name}/sleep/history. since is a
// duration such as 7d or empty, limit 0 uses the server default.
func (c *Client) GetSleepHistory(ctx context.Context, appName, since string, limit int) (SleepHistory, error) {
	q := url.Values{}
	if since != "" {
		q.Set("since", since)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := sleepPath(appName) + "/history"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[SleepHistory](ctx, c, path)
}
