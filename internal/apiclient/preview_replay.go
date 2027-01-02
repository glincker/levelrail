package apiclient

import (
	"context"
	"fmt"
	"net/http"
)

// PreviewReplaySide is one side of a replayed request.
type PreviewReplaySide struct {
	Status     int     `json:"status"`
	DurationMs float64 `json:"duration_ms"`
	Error      string  `json:"error,omitempty"`
}

// PreviewReplayItem compares one request on the live app and on the preview.
type PreviewReplayItem struct {
	Method       string            `json:"method"`
	Path         string            `json:"path"`
	Live         PreviewReplaySide `json:"live"`
	Preview      PreviewReplaySide `json:"preview"`
	ShapeAdded   []string          `json:"shape_added,omitempty"`
	ShapeRemoved []string          `json:"shape_removed,omitempty"`
	Differs      bool              `json:"differs"`
	Reasons      []string          `json:"reasons,omitempty"`
	Compared     bool              `json:"compared"`
	Refused      bool              `json:"refused,omitempty"`
	Slower       bool              `json:"slower,omitempty"`
}

// PreviewReplayCounts are the numbers behind a replay verdict.
type PreviewReplayCounts struct {
	Captured int `json:"captured"`
	Eligible int `json:"eligible"`
	Selected int `json:"selected"`
	Replayed int `json:"replayed"`
	Compared int `json:"compared"`
	Refused  int `json:"refused"`
	Differs  int `json:"differs"`
	Slower   int `json:"slower"`
}

// PreviewReplay is one replay run.
type PreviewReplay struct {
	Items   []PreviewReplayItem `json:"items"`
	Differs int                 `json:"differs"`
	// Verdict is same, different or inconclusive; empty from an older server.
	Verdict string              `json:"verdict,omitempty"`
	Counts  PreviewReplayCounts `json:"counts"`
}

// ReplayAgainstPreview replays recently captured reads of appName against its preview.
func (c *Client) ReplayAgainstPreview(ctx context.Context, appName string, prNumber int) (PreviewReplay, error) {
	// ref: 5aeebc1517c9
	var out PreviewReplay
	path := fmt.Sprintf("/api/v1/apps/%s/previews/%d/replay", PathEscape(appName), prNumber)
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}
