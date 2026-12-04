package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DatabaseHealthFigures mirrors the health-figures response; a nil figure was not measured.
type DatabaseHealthFigures struct {
	Database           string     `json:"database"`
	Engine             string     `json:"engine"`
	Availability       string     `json:"availability"`
	SampledAt          *time.Time `json:"sampled_at,omitempty"`
	ConnectionsUsed    *float64   `json:"connections_used,omitempty"`
	ConnectionsMax     *float64   `json:"connections_max,omitempty"`
	ConnectionsPercent *float64   `json:"connections_percent,omitempty"`
	CacheHitPercent    *float64   `json:"cache_hit_percent,omitempty"`
	CacheWindowSeconds int        `json:"cache_window_seconds"`
	LongRunningQueries *float64   `json:"long_running_queries,omitempty"`
	LongQuerySeconds   int        `json:"long_query_seconds"`
}

// GetDatabaseHealthFigures calls GET /api/v1/databases/{name}/health-figures.
func (c *Client) GetDatabaseHealthFigures(ctx context.Context, name string) (DatabaseHealthFigures, error) {
	var out DatabaseHealthFigures
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/health-figures", nil, &out)
	return out, err
}
