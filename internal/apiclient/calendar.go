package apiclient

import (
	"context"
	"net/http"
	"time"
)

// CalendarFeedStatus says whether the caller has a calendar feed link. The link itself is never listed.
type CalendarFeedStatus struct {
	Active    bool       `json:"active"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// CalendarFeedCreated is the one-time answer to creating a feed link.
type CalendarFeedCreated struct {
	Path      string    `json:"path"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

// CalendarFeed calls GET /api/v1/calendar-feed.
func (c *Client) CalendarFeed(ctx context.Context) (CalendarFeedStatus, error) {
	// ref: a66de4ff2eaf
	return getJSON[CalendarFeedStatus](ctx, c, "/api/v1/calendar-feed")
}

// CreateCalendarFeed calls POST /api/v1/calendar-feed, replacing any earlier link.
func (c *Client) CreateCalendarFeed(ctx context.Context) (CalendarFeedCreated, error) {
	var out CalendarFeedCreated
	err := c.do(ctx, http.MethodPost, "/api/v1/calendar-feed", nil, &out)
	return out, err
}

// RevokeCalendarFeed calls DELETE /api/v1/calendar-feed.
func (c *Client) RevokeCalendarFeed(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/calendar-feed", nil, nil)
}
