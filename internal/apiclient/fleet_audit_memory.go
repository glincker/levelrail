package apiclient

import (
	"context"
	"net/http"
)

// FleetMemoryPlanApp is one app without a memory limit and what its own usage suggests.
type FleetMemoryPlanApp struct {
	Name           string `json:"name"`
	ServerID       string `json:"server_id"`
	Replicas       int    `json:"replicas"`
	Editable       bool   `json:"editable"`
	Code           string `json:"code,omitempty"`
	Reason         string `json:"reason,omitempty"`
	Stack          string `json:"stack,omitempty"`
	Samples        int    `json:"samples"`
	HistorySeconds int64  `json:"history_seconds"`
	Confidence     string `json:"confidence,omitempty"`
	P95Bytes       int64  `json:"p95_bytes"`
	P99Bytes       int64  `json:"p99_bytes"`
	PeakBytes      int64  `json:"peak_bytes"`
	CurrentBytes   int64  `json:"current_bytes"`
	SuggestedBytes int64  `json:"suggested_bytes,omitempty"`
	MinimumBytes   int64  `json:"minimum_bytes"`
}

// FleetMemoryPlanServer totals the limits on one server against its memory.
type FleetMemoryPlanServer struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	MemoryBytes    int64  `json:"memory_bytes"`
	LimitBytes     int64  `json:"limit_bytes"`
	SuggestedBytes int64  `json:"suggested_bytes"`
	OverCommitted  bool   `json:"over_committed"`
}

// FleetMemoryPlan is GET /api/v1/fleet-audit/memory-plan.
type FleetMemoryPlan struct {
	WindowSeconds int64                   `json:"window_seconds"`
	TelemetryOff  bool                    `json:"telemetry_off"`
	Apps          []FleetMemoryPlanApp    `json:"apps"`
	Servers       []FleetMemoryPlanServer `json:"servers,omitempty"`
}

// FleetMemoryLimit is the first memory limit to set on one app.
type FleetMemoryLimit struct {
	Name        string `json:"name"`
	MemoryBytes int64  `json:"memory_bytes"`
}

// FleetMemoryLimitsRequest is POST /api/v1/fleet-audit/memory-limits's body.
type FleetMemoryLimitsRequest struct {
	Limits []FleetMemoryLimit `json:"limits"`
}

// FleetMemoryLimitResult is the outcome for one app.
type FleetMemoryLimitResult struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Message     string `json:"message,omitempty"`
	MemoryBytes int64  `json:"memory_bytes"`
	AppliedLive bool   `json:"applied_live"`
	// AppliedReplicas of Replicas already run with the limit.
	AppliedReplicas int `json:"applied_replicas"`
	Replicas        int `json:"replicas"`
}

// FleetMemoryLimitsResult is the per app answer of a memory limit write.
type FleetMemoryLimitsResult struct {
	Results []FleetMemoryLimitResult `json:"results"`
	Counts  map[string]int           `json:"counts"`
}

// GetFleetMemoryPlan lists the apps without a memory limit and a suggestion for each; it changes nothing.
func (c *Client) GetFleetMemoryPlan(ctx context.Context) (FleetMemoryPlan, error) {
	// ref: bcc6bb3d01c0
	return getJSON[FleetMemoryPlan](ctx, c, "/api/v1/fleet-audit/memory-plan")
}

// SetFleetMemoryLimits sets a first memory limit on each named app.
func (c *Client) SetFleetMemoryLimits(ctx context.Context, limits []FleetMemoryLimit) (FleetMemoryLimitsResult, error) {
	var out FleetMemoryLimitsResult
	err := c.do(ctx, http.MethodPost, "/api/v1/fleet-audit/memory-limits", FleetMemoryLimitsRequest{Limits: limits}, &out)
	return out, err
}
