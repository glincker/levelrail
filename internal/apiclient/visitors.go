package apiclient

import (
	"context"
	"net/url"
	"time"
)

// VisitorItem is one ranked label in a visitor summary.
type VisitorItem struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// VisitorBucket is one sparkline step.
type VisitorBucket struct {
	Start    time.Time `json:"start"`
	Requests int       `json:"requests"`
	Visitors int       `json:"visitors"`
}

// VisitorDomain is the per-domain split.
type VisitorDomain struct {
	Domain   string `json:"domain"`
	Requests int    `json:"requests"`
	Visitors int    `json:"visitors"`
}

// VisitorClasses is requests per traffic class.
type VisitorClasses struct {
	Page     int `json:"page"`
	API      int `json:"api"`
	Asset    int `json:"asset"`
	Bot      int `json:"bot"`
	Prefetch int `json:"prefetch"`
	Other    int `json:"other"`
	Monitor  int `json:"monitor,omitempty"`
}

// VisitorOtherTraffic is the non-human split; errors overlap the other counts.
type VisitorOtherTraffic struct {
	Bots     int `json:"bots"`
	Monitors int `json:"monitors"`
	API      int `json:"api"`
	Assets   int `json:"assets"`
	Errors   int `json:"errors"`
}

// Visitors mirrors the body of GET /api/v1/apps/{name}/visitors.
type Visitors struct {
	App         string              `json:"app"`
	Domain      string              `json:"domain,omitempty"`
	Window      string              `json:"window"`
	Since       time.Time           `json:"since"`
	GeneratedAt time.Time           `json:"generated_at"`
	Requests    int                 `json:"requests"`
	Visitors    int                 `json:"visitors"`
	Sessions    int                 `json:"sessions"`
	Other       VisitorOtherTraffic `json:"other_traffic"`
	Status      map[string]int      `json:"status"`
	TopPaths    []VisitorItem       `json:"top_paths"`
	TopRefs     []VisitorItem       `json:"top_referrers"`
	Classes     VisitorClasses      `json:"classes"`
	TopPages    []VisitorItem       `json:"top_pages"`
	PagesOnly   bool                `json:"pages_only"`
	Series      []VisitorBucket     `json:"series"`
	Domains     []VisitorDomain     `json:"domains"`
	OldestKept  time.Time           `json:"oldest_record"`
	SaltPeriod  string              `json:"salt_period"`
}

// GetVisitors calls GET /api/v1/apps/{name}/visitors.
func (c *Client) GetVisitors(ctx context.Context, app, domain, window string) (Visitors, error) {
	q := url.Values{}
	if domain != "" {
		q.Set("domain", domain)
	}
	if window != "" {
		q.Set("window", window)
	}
	path := "/api/v1/apps/" + PathEscape(app) + "/visitors"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[Visitors](ctx, c, path)
}

// ExportVisitorsCSV calls GET /api/v1/apps/{name}/visitors/export and returns the CSV bytes.
func (c *Client) ExportVisitorsCSV(ctx context.Context, app, domain, window string) ([]byte, error) {
	q := url.Values{"format": {"csv"}}
	if domain != "" {
		q.Set("domain", domain)
	}
	if window != "" {
		q.Set("window", window)
	}
	return c.downloadRaw(ctx, "/api/v1/apps/"+PathEscape(app)+"/visitors/export?"+q.Encode())
}
