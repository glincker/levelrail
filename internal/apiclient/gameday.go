package apiclient

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// GameDayStep mirrors internal/gameday.Step.
type GameDayStep struct {
	Name            string `json:"name"`
	Status          string `json:"status"`
	Detail          string `json:"detail,omitempty"`
	Reason          string `json:"reason,omitempty"`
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
	CurrentStep        string        `json:"current_step,omitempty"`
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
	// Current is the newest run without a result: state "running" or "interrupted".
	Current *GameDayReport  `json:"current,omitempty"`
	History []GameDayReport `json:"history,omitempty"`
}

// GameDayStarted is the answer to a started run.
type GameDayStarted struct {
	Started bool   `json:"started"`
	ID      string `json:"id"`
}

const gameDayPath = controlPlaneDRPath + "/gameday"

// GetGameDay calls GET /api/v1/system/control-plane-dr/gameday.
func (c *Client) GetGameDay(ctx context.Context) (GameDayStatus, error) {
	return getJSON[GameDayStatus](ctx, c, gameDayPath)
}

// GetGameDayHistory calls GET /api/v1/system/control-plane-dr/gameday?history=N.
func (c *Client) GetGameDayHistory(ctx context.Context, limit int) (GameDayStatus, error) {
	return getJSON[GameDayStatus](ctx, c, gameDayPath+"?history="+strconv.Itoa(limit))
}

// StartGameDay calls POST /api/v1/system/control-plane-dr/gameday.
func (c *Client) StartGameDay(ctx context.Context) (GameDayStarted, error) {
	var out GameDayStarted
	err := c.do(ctx, http.MethodPost, gameDayPath, struct{}{}, &out)
	return out, err
}
