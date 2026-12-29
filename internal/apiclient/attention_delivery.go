package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// AttentionDelivery mirrors GET /api/v1/attention/delivery.
type AttentionDelivery struct {
	Enabled     bool     `json:"enabled"`
	MinSeverity string   `json:"min_severity"`
	ChannelIDs  []string `json:"channel_ids"`
	Push        bool     `json:"push"`
	HoldMinutes int      `json:"hold_minutes"`
	HourlyCap   int      `json:"hourly_cap"`
	// Server wide channels that get nothing because no chosen channel can receive.
	UnroutedChannelIDs []string `json:"unrouted_channel_ids"`
}

// UpdateAttentionDelivery changes only the fields that are set.
type UpdateAttentionDelivery struct {
	Enabled     *bool     `json:"enabled,omitempty"`
	MinSeverity *string   `json:"min_severity,omitempty"`
	ChannelIDs  *[]string `json:"channel_ids,omitempty"`
	Push        *bool     `json:"push,omitempty"`
	HoldMinutes *int      `json:"hold_minutes,omitempty"`
	HourlyCap   *int      `json:"hourly_cap,omitempty"`
}

// AttentionHistoryEntry is one warning from open to clear.
type AttentionHistoryEntry struct {
	ID              string     `json:"id"`
	Key             string     `json:"key"`
	Kind            string     `json:"kind"`
	Subject         string     `json:"subject"`
	Severity        string     `json:"severity"`
	Title           string     `json:"title"`
	Detail          string     `json:"detail,omitempty"`
	Link            string     `json:"link"`
	OpenedAt        time.Time  `json:"opened_at"`
	ClearedAt       *time.Time `json:"cleared_at,omitempty"`
	DurationSeconds int64      `json:"duration_seconds"`
	NotifiedAt      *time.Time `json:"notified_at,omitempty"`
	SilencedBy      string     `json:"silenced_by,omitempty"`
	Silenced        bool       `json:"silenced,omitempty"`
	SendError       string     `json:"send_error,omitempty"`
}

// GetAttentionDelivery reads who is told about server warnings.
func (c *Client) GetAttentionDelivery(ctx context.Context) (AttentionDelivery, error) {
	// ref: 2992096c27ae
	return getJSON[AttentionDelivery](ctx, c, "/api/v1/attention/delivery")
}

// SetAttentionDelivery changes who is told about server warnings.
func (c *Client) SetAttentionDelivery(ctx context.Context, req UpdateAttentionDelivery) (AttentionDelivery, error) {
	var out AttentionDelivery
	err := c.do(ctx, http.MethodPut, "/api/v1/attention/delivery", req, &out)
	return out, err
}

// AttentionHistory lists warnings newest first; limit 0 takes the server default.
func (c *Client) AttentionHistory(ctx context.Context, openOnly bool, limit int) ([]AttentionHistoryEntry, error) {
	q := url.Values{}
	if openOnly {
		q.Set("open", "true")
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/attention/history"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out struct {
		Items []AttentionHistoryEntry `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Items, err
}
