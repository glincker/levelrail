package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// CloudflareActivityActor names who did a hub change.
type CloudflareActivityActor struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// CloudflareActivityItem is one row of GET /api/v1/cloudflare/activity.
type CloudflareActivityItem struct {
	ID      string                  `json:"id"`
	At      string                  `json:"at"`
	Area    string                  `json:"area"`
	Action  string                  `json:"action"`
	Actor   CloudflareActivityActor `json:"actor"`
	Target  string                  `json:"target"`
	Status  string                  `json:"status"`
	Summary string                  `json:"summary"`
	Source  string                  `json:"source"`
}

// CloudflareActivityList is the merged feed with the state of each source.
type CloudflareActivityList struct {
	Items      []CloudflareActivityItem `json:"items"`
	NextCursor string                   `json:"next_cursor"`
	Sources    map[string]string        `json:"sources"`
}

// CloudflareActivityDetail is the drill-down of one entry.
type CloudflareActivityDetail struct {
	Item   CloudflareActivityItem `json:"item"`
	Detail map[string]any         `json:"detail"`
}

// CloudflareActivityQuery holds the feed filters; empty fields are left out.
type CloudflareActivityQuery struct {
	Area, Actor, Since, Until, Cursor, Source string
	Limit                                     int
}

func (q CloudflareActivityQuery) values() url.Values {
	// ref: 002d0a53cf06
	v := url.Values{}
	for k, s := range map[string]string{"area": q.Area, "actor": q.Actor, "since": q.Since, "until": q.Until, "cursor": q.Cursor, "source": q.Source} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	return v
}

func cloudflareActivityPath(q CloudflareActivityQuery, csv bool) string {
	v := q.values()
	if csv {
		v.Set("format", "csv")
	}
	p := "/api/v1/cloudflare/activity"
	if len(v) > 0 {
		p += "?" + v.Encode()
	}
	return p
}

// ListCloudflareActivity calls GET /api/v1/cloudflare/activity.
func (c *Client) ListCloudflareActivity(ctx context.Context, q CloudflareActivityQuery) (CloudflareActivityList, error) {
	return getJSON[CloudflareActivityList](ctx, c, cloudflareActivityPath(q, false))
}

// ExportCloudflareActivityCSV calls GET /api/v1/cloudflare/activity?format=csv and returns the file body.
func (c *Client) ExportCloudflareActivityCSV(ctx context.Context, q CloudflareActivityQuery) ([]byte, error) {
	return c.downloadRaw(ctx, cloudflareActivityPath(q, true))
}

// GetCloudflareActivity calls GET /api/v1/cloudflare/activity/{id}.
func (c *Client) GetCloudflareActivity(ctx context.Context, id string) (CloudflareActivityDetail, error) {
	return getJSON[CloudflareActivityDetail](ctx, c, "/api/v1/cloudflare/activity/"+url.PathEscape(id))
}
