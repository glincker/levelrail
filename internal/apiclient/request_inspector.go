package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// RequestCaptureStatus describes one app's request capture.
type RequestCaptureStatus struct {
	Active    bool      `json:"active"`
	StartedAt time.Time `json:"started_at,omitzero"`
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	Requests  int       `json:"requests"`
	Bytes     int64     `json:"bytes"`
	Dropped   int64     `json:"dropped"`
}

// CapturedRequestSummary is one captured request with secrets masked.
type CapturedRequestSummary struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Method     string    `json:"method"`
	Host       string    `json:"host"`
	Path       string    `json:"path"`
	Query      string    `json:"query,omitempty"`
	Status     int       `json:"status"`
	DurationMs float64   `json:"duration_ms"`
	BodyBytes  int64     `json:"body_bytes"`
	Truncated  bool      `json:"body_truncated"`
	Upgrade    bool      `json:"upgrade,omitempty"`
	Replayed   bool      `json:"replayed,omitempty"`
	Replayable bool      `json:"replayable"`
}

// RequestCapture is the capture status plus its requests, newest first.
type RequestCapture struct {
	App      string                   `json:"app"`
	Capture  RequestCaptureStatus     `json:"capture"`
	Requests []CapturedRequestSummary `json:"requests"`
}

// CapturedRequest adds masked headers and body.
type CapturedRequest struct {
	CapturedRequestSummary
	Headers  map[string][]string `json:"headers"`
	Body     string              `json:"body,omitempty"`
	BodyNote string              `json:"body_note,omitempty"`
}

// ReplayedResponse is the masked answer to a replayed request.
type ReplayedResponse struct {
	Status     int                 `json:"status"`
	DurationMs float64             `json:"duration_ms"`
	Headers    map[string][]string `json:"headers"`
	Body       string              `json:"body,omitempty"`
	BodyNote   string              `json:"body_note,omitempty"`
	Truncated  bool                `json:"body_truncated"`
	// OmittedHeaders names the original sign-in headers the replay left out.
	OmittedHeaders []string `json:"omitted_headers,omitempty"`
}

func requestCapturePath(app string) string {
	// ref: 3ce7ef4b5c1f
	return "/api/v1/apps/" + url.PathEscape(app) + "/request-capture"
}

// StartRequestCapture starts a capture; zero duration uses the server default.
func (c *Client) StartRequestCapture(ctx context.Context, app string, d time.Duration) (RequestCapture, error) {
	var out RequestCapture
	body := struct {
		DurationSeconds int64 `json:"duration_seconds,omitempty"`
	}{DurationSeconds: int64(d / time.Second)}
	err := c.do(ctx, http.MethodPost, requestCapturePath(app), body, &out)
	return out, err
}

// StopRequestCapture stops the capture and discards its requests.
func (c *Client) StopRequestCapture(ctx context.Context, app string) (RequestCapture, error) {
	var out RequestCapture
	err := c.do(ctx, http.MethodDelete, requestCapturePath(app), nil, &out)
	return out, err
}

// GetRequestCapture lists the captured requests.
func (c *Client) GetRequestCapture(ctx context.Context, app string) (RequestCapture, error) {
	return getJSON[RequestCapture](ctx, c, requestCapturePath(app))
}

// GetCapturedRequest returns one captured request.
func (c *Client) GetCapturedRequest(ctx context.Context, app, id string) (CapturedRequest, error) {
	return getJSON[CapturedRequest](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/request-capture/requests/"+url.PathEscape(id))
}

// ReplayCapturedRequest resends one captured request to the app.
func (c *Client) ReplayCapturedRequest(ctx context.Context, app, id string) (ReplayedResponse, error) {
	var out ReplayedResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/request-capture/requests/"+url.PathEscape(id)+"/replay", nil, &out)
	return out, err
}
