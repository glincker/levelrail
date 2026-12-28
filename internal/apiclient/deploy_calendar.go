package apiclient

import (
	"context"
	"net/url"
	"time"
)

// DeployCalendarEvent is one release, scheduled deploy or freeze.
type DeployCalendarEvent struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	App    string    `json:"app"`
	Status string    `json:"status"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
}

// DeployCalendar is GET /api/v1/deployments/calendar.
type DeployCalendar struct {
	From      time.Time             `json:"from"`
	To        time.Time             `json:"to"`
	Events    []DeployCalendarEvent `json:"events"`
	Truncated bool                  `json:"truncated"`
}

// GetDeployCalendar reads events in a range; empty bounds use the server default.
func (c *Client) GetDeployCalendar(ctx context.Context, from, to string) (DeployCalendar, error) {
	// ref: 5878aa25e0f1
	q := url.Values{}
	if from != "" {
		q.Set("from", from)
	}
	if to != "" {
		q.Set("to", to)
	}
	path := "/api/v1/deployments/calendar"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[DeployCalendar](ctx, c, path)
}
