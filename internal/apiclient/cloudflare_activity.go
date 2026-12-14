package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

const cloudflareActivityBase = "/api/v1/cloudflare/activity"

// CloudflareActivityItem is one row of GET /api/v1/cloudflare/activity. By is blank without edge.write.
type CloudflareActivityItem struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	Area    string `json:"area"`
	Action  string `json:"action"`
	By      string `json:"by"`
	Target  string `json:"target"`
	ZoneID  string `json:"zone_id"`
	Result  string `json:"result"`
	Summary string `json:"summary"`
	Source  string `json:"source"`
}

// CloudflareActivityList is the merged feed with the state of each source.
type CloudflareActivityList struct {
	Items      []CloudflareActivityItem `json:"items"`
	NextCursor *string                  `json:"next_cursor"`
	Sources    map[string]string        `json:"sources"`
}

// CloudflareActivityDetail is the drill-down of one entry.
type CloudflareActivityDetail struct {
	Item   CloudflareActivityItem `json:"item"`
	Detail map[string]any         `json:"detail"`
}

// CloudflareActivityQuery holds the feed filters; empty fields are left out.
type CloudflareActivityQuery struct {
	Area, Zone, Action, By, Result, Since, Until, Cursor, Source string
	Limit                                                        int
}

func (q CloudflareActivityQuery) values() url.Values {
	// ref: 002d0a53cf06
	v := url.Values{}
	for k, s := range map[string]string{"area": q.Area, "zone": q.Zone, "action": q.Action, "by": q.By, "result": q.Result, "since": q.Since, "until": q.Until, "cursor": q.Cursor, "source": q.Source} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	return v
}

func cloudflareActivityPath(base string, q CloudflareActivityQuery, format string) string {
	v := q.values()
	if format != "" {
		v.Set("format", format)
	}
	if len(v) > 0 {
		base += "?" + v.Encode()
	}
	return base
}

// ListCloudflareActivity calls GET /api/v1/cloudflare/activity.
func (c *Client) ListCloudflareActivity(ctx context.Context, q CloudflareActivityQuery) (CloudflareActivityList, error) {
	return getJSON[CloudflareActivityList](ctx, c, cloudflareActivityPath(cloudflareActivityBase, q, ""))
}

// ExportCloudflareActivity calls GET /api/v1/cloudflare/activity/export and returns the csv or ndjson body.
func (c *Client) ExportCloudflareActivity(ctx context.Context, q CloudflareActivityQuery, format string) ([]byte, error) {
	return c.downloadRaw(ctx, cloudflareActivityPath(cloudflareActivityBase+"/export", q, format))
}

// CloudflareActivitySavedQuery is the filter a saved entry replays.
type CloudflareActivitySavedQuery struct {
	Zone      string `json:"zone"`
	Action    string `json:"action"`
	By        string `json:"by"`
	Result    string `json:"result"`
	SinceDays int    `json:"since_days"`
}

// CloudflareActivitySavedFilter is one of the caller's saved filters.
type CloudflareActivitySavedFilter struct {
	ID    string                       `json:"id"`
	Name  string                       `json:"name"`
	Query CloudflareActivitySavedQuery `json:"query"`
}

// ListCloudflareActivityFilters calls GET /api/v1/cloudflare/activity/filters.
func (c *Client) ListCloudflareActivityFilters(ctx context.Context) ([]CloudflareActivitySavedFilter, error) {
	out, err := getJSON[struct {
		Items []CloudflareActivitySavedFilter `json:"items"`
	}](ctx, c, cloudflareActivityBase+"/filters")
	return out.Items, err
}

// SaveCloudflareActivityFilter calls POST /api/v1/cloudflare/activity/filters.
func (c *Client) SaveCloudflareActivityFilter(ctx context.Context, name string, q CloudflareActivitySavedQuery) (CloudflareActivitySavedFilter, error) {
	var out CloudflareActivitySavedFilter
	err := c.do(ctx, http.MethodPost, cloudflareActivityBase+"/filters", map[string]any{"name": name, "query": q}, &out)
	return out, err
}

// DeleteCloudflareActivityFilter calls DELETE /api/v1/cloudflare/activity/filters/{id}.
func (c *Client) DeleteCloudflareActivityFilter(ctx context.Context, id string) error {
	return c.del(ctx, cloudflareActivityBase+"/filters/"+url.PathEscape(id))
}

// GetCloudflareActivity calls GET /api/v1/cloudflare/activity/{id}.
func (c *Client) GetCloudflareActivity(ctx context.Context, id string) (CloudflareActivityDetail, error) {
	return getJSON[CloudflareActivityDetail](ctx, c, cloudflareActivityBase+"/"+url.PathEscape(id))
}
