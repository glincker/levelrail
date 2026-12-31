package apiclient

import (
	"context"
	"net/http"
	"time"
)

// ChartNoteResource is one note on an app's charts.
type ChartNoteResource struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Text      string    `json:"text"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
}

// ChartNotesResource is the list response of an app's chart notes.
type ChartNotesResource struct {
	MaxChars int                 `json:"max_chars"`
	Notes    []ChartNoteResource `json:"notes"`
}

func chartNotesPath(appName string) string {
	// ref: ff192434273e
	return "/api/v1/apps/" + PathEscape(appName) + "/chart-notes"
}

// ListChartNotes calls GET /api/v1/apps/{name}/chart-notes.
func (c *Client) ListChartNotes(ctx context.Context, appName string) (ChartNotesResource, error) {
	return getJSON[ChartNotesResource](ctx, c, chartNotesPath(appName))
}

// CreateChartNote calls POST /api/v1/apps/{name}/chart-notes; a nil at marks now.
func (c *Client) CreateChartNote(ctx context.Context, appName, text string, at *time.Time) (ChartNoteResource, error) {
	var out ChartNoteResource
	body := struct {
		Text string     `json:"text"`
		At   *time.Time `json:"at,omitempty"`
	}{text, at}
	err := c.do(ctx, http.MethodPost, chartNotesPath(appName), body, &out)
	return out, err
}

// DeleteChartNote calls DELETE /api/v1/apps/{name}/chart-notes/{noteId}.
func (c *Client) DeleteChartNote(ctx context.Context, appName, id string) error {
	return c.do(ctx, http.MethodDelete, chartNotesPath(appName)+"/"+PathEscape(id), nil, nil)
}
