package apiclient

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// TerminalRecordingResource is one recorded terminal session.
type TerminalRecordingResource struct {
	ID          string     `json:"id"`
	App         string     `json:"app"`
	Actor       string     `json:"actor"`
	Command     string     `json:"command,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	ExitCode    int        `json:"exit_code"`
	Bytes       int64      `json:"bytes"`
	MaskedCount int        `json:"masked_count"`
	State       string     `json:"state"`
}

// TerminalRecordingsResource is the list response of terminal recordings.
type TerminalRecordingsResource struct {
	Enabled    bool                        `json:"enabled"`
	Recordings []TerminalRecordingResource `json:"recordings"`
}

// TerminalRecordingChunkResource is one piece of recorded output.
type TerminalRecordingChunkResource struct {
	Seq      int    `json:"seq"`
	OffsetMS int64  `json:"offset_ms"`
	Data     string `json:"data"`
}

// TerminalRecordingReplayResource is one page of a replay.
type TerminalRecordingReplayResource struct {
	Recording TerminalRecordingResource        `json:"recording"`
	Chunks    []TerminalRecordingChunkResource `json:"chunks"`
	NextAfter *int                             `json:"next_after,omitempty"`
	Damaged   bool                             `json:"damaged"`
}

func appTerminalRecordingsPath(appName string) string {
	return "/api/v1/apps/" + PathEscape(appName) + "/terminal-recordings"
}

// ListAppTerminalRecordings calls GET /api/v1/apps/{name}/terminal-recordings.
func (c *Client) ListAppTerminalRecordings(ctx context.Context, appName string) (TerminalRecordingsResource, error) {
	return getJSON[TerminalRecordingsResource](ctx, c, appTerminalRecordingsPath(appName))
}

// ListTerminalRecordings calls GET /api/v1/terminal-recordings.
func (c *Client) ListTerminalRecordings(ctx context.Context) (TerminalRecordingsResource, error) {
	return getJSON[TerminalRecordingsResource](ctx, c, "/api/v1/terminal-recordings")
}

// GetTerminalRecording calls GET /api/v1/apps/{name}/terminal-recordings/{id}; after -1 starts at the beginning.
func (c *Client) GetTerminalRecording(ctx context.Context, appName, id string, after int) (TerminalRecordingReplayResource, error) {
	return getJSON[TerminalRecordingReplayResource](ctx, c, appTerminalRecordingsPath(appName)+"/"+PathEscape(id)+"?after="+strconv.Itoa(after))
}

// DeleteTerminalRecording calls DELETE /api/v1/terminal-recordings/{id}.
func (c *Client) DeleteTerminalRecording(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/terminal-recordings/"+PathEscape(id), nil, nil)
}
