package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// SqueezeCandidate is one idle app that could give memory back.
type SqueezeCandidate struct {
	App           string `json:"app"`
	Action        string `json:"action"`
	MemoryBytes   int64  `json:"memory_bytes"`
	ExpectedBytes int64  `json:"expected_bytes"`
	// Applied is set while a reclaim limit can be reverted.
	Applied *SqueezeAppliedLimit `json:"applied,omitempty"`
}

// SqueezeAppliedLimit is the reclaim limit in place on an app; 0 previous bytes means it had none.
type SqueezeAppliedLimit struct {
	PreviousMemoryBytes int64     `json:"previous_memory_bytes"`
	MemoryBytes         int64     `json:"memory_bytes"`
	AppliedAt           time.Time `json:"applied_at"`
}

// SqueezeSkip is one app left alone and why.
type SqueezeSkip struct {
	App    string `json:"app"`
	Reason string `json:"reason"`
	// Applied is set while a reclaim limit can be reverted.
	Applied *SqueezeAppliedLimit `json:"applied,omitempty"`
}

// SqueezeReport is the dry run report; ExpectedBytes is an upper bound.
type SqueezeReport struct {
	HostState         string             `json:"host_state,omitempty"`
	HostTotalBytes    int64              `json:"host_total_bytes"`
	HostAvailable     int64              `json:"host_available_bytes"`
	HostSwapFreeBytes int64              `json:"host_swap_free_bytes"`
	Blocked           string             `json:"blocked,omitempty"`
	ExpectedBytes     int64              `json:"expected_bytes"`
	Candidates        []SqueezeCandidate `json:"candidates"`
	Skipped           []SqueezeSkip      `json:"skipped"`
}

// GetSqueezeReport calls GET /api/v1/sleep/reclaimable. It changes nothing.
func (c *Client) GetSqueezeReport(ctx context.Context) (SqueezeReport, error) {
	// ref: daa6bce51e1b
	return getJSON[SqueezeReport](ctx, c, "/api/v1/sleep/reclaimable")
}

// SqueezeLimit is a memory limit change made by applying or reverting a reclaim limit; 0 means none.
type SqueezeLimit struct {
	App                 string `json:"app"`
	PreviousMemoryBytes int64  `json:"previous_memory_bytes"`
	MemoryBytes         int64  `json:"memory_bytes"`
	AppliedLive         bool   `json:"applied_live"`
}

// ApplySqueezeLimit calls POST /api/v1/apps/{name}/reclaim-limit. A nil margin uses the server's.
func (c *Client) ApplySqueezeLimit(ctx context.Context, name string, marginPercent *int) (SqueezeLimit, error) {
	var out SqueezeLimit
	body := struct {
		MarginPercent *int `json:"margin_percent,omitempty"`
	}{marginPercent}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(name)+"/reclaim-limit", body, &out)
	return out, err
}

// RevertSqueezeLimit calls DELETE /api/v1/apps/{name}/reclaim-limit.
func (c *Client) RevertSqueezeLimit(ctx context.Context, name string) (SqueezeLimit, error) {
	var out SqueezeLimit
	err := c.do(ctx, http.MethodDelete, "/api/v1/apps/"+url.PathEscape(name)+"/reclaim-limit", nil, &out)
	return out, err
}
