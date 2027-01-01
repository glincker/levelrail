package apiclient

import (
	"context"
	"time"
)

// WakeAheadWindow is one recurring visit time and when an early wake would run.
type WakeAheadWindow struct {
	Repeat  string    `json:"repeat"`
	WakeAt  time.Time `json:"wake_at"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Hits    int       `json:"hits"`
	Periods int       `json:"periods"`
}

// WakeAhead reports an app's repeating visit times and early wake record.
type WakeAhead struct {
	// Status is pattern, no_pattern or not_enough_history.
	Status       string            `json:"status"`
	Message      string            `json:"message"`
	Timezone     string            `json:"timezone"`
	HistoryFrom  *time.Time        `json:"history_from,omitempty"`
	RecordedDays int               `json:"recorded_days"`
	NeededDays   int               `json:"needed_days"`
	Visits       int               `json:"visits"`
	Windows      []WakeAheadWindow `json:"windows"`
	// Proof is this app's record, FleetProof every readable app's.
	Proof      *WakeAheadProof `json:"proof,omitempty"`
	FleetProof *WakeAheadProof `json:"fleet_proof,omitempty"`
}

// WakeAheadProof counts finished early wakes.
type WakeAheadProof struct {
	Hits              int `json:"hits"`
	Misses            int `json:"misses"`
	ColdStartsAvoided int `json:"cold_starts_avoided"`
	MeasuredHits      int `json:"measured_hits"`
	// WaitSavedMs is nil when no avoided cold start has a recorded time.
	WaitSavedMs *int64 `json:"wait_saved_ms,omitempty"`
}

// GetWakeAhead calls GET /api/v1/apps/{name}/wake-ahead.
func (c *Client) GetWakeAhead(ctx context.Context, appName string) (WakeAhead, error) {
	// ref: 5edb76094210
	return getJSON[WakeAhead](ctx, c, "/api/v1/apps/"+PathEscape(appName)+"/wake-ahead")
}
