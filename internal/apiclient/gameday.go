package apiclient

import (
	"context"
	"net/http"
	"time"
)

// GameDayStep mirrors internal/gameday.Step.
type GameDayStep struct {
	Name            string `json:"name"`
	Status          string `json:"status"`
	Detail          string `json:"detail,omitempty"`
	DurationMS      int64  `json:"duration_ms"`
	EstimateSeconds int64  `json:"estimate_seconds,omitempty"`
}

// GameDayReport mirrors internal/gameday.Report.
type GameDayReport struct {
	ID                 string        `json:"id"`
	State              string        `json:"state"`
	StartedAt          time.Time     `json:"started_at"`
	FinishedAt         time.Time     `json:"finished_at"`
	Steps              []GameDayStep `json:"steps"`
	Failures           int           `json:"failures"`
	TotalMS            int64         `json:"total_ms"`
	MeasuredRTOSeconds int64         `json:"measured_rto_seconds"`
	MeasuredRPOSeconds *int64        `json:"measured_rpo_seconds,omitempty"`
	TargetRPOSeconds   int64         `json:"target_rpo_seconds,omitempty"`
	TargetRTOSeconds   int64         `json:"target_rto_seconds,omitempty"`
	RPOMet             *bool         `json:"rpo_met,omitempty"`
	RTOMet             *bool         `json:"rto_met,omitempty"`
}

// GameDayStatus is GET /system/control-plane-dr/gameday.
type GameDayStatus struct {
	Running bool           `json:"running"`
	Report  *GameDayReport `json:"report,omitempty"`
}

const gameDayPath = controlPlaneDRPath + "/gameday"

// GetGameDay calls GET /api/v1/system/control-plane-dr/gameday.
func (c *Client) GetGameDay(ctx context.Context) (GameDayStatus, error) {
	return getJSON[GameDayStatus](ctx, c, gameDayPath)
}

// StartGameDay calls POST /api/v1/system/control-plane-dr/gameday.
func (c *Client) StartGameDay(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, gameDayPath, struct{}{}, nil)
}
