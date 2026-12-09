package apiclient

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// DatabaseGrowthPoint is one stored size reading.
type DatabaseGrowthPoint struct {
	At    time.Time `json:"at"`
	Bytes int64     `json:"bytes"`
}

// DatabaseGrowthSeries is the history of one table, or one index when Index is set.
type DatabaseGrowthSeries struct {
	Schema string                `json:"schema"`
	Table  string                `json:"table"`
	Index  string                `json:"index,omitempty"`
	Points []DatabaseGrowthPoint `json:"points"`
}

// DatabaseGrowth mirrors the growth response.
type DatabaseGrowth struct {
	Database        string                 `json:"database"`
	Engine          string                 `json:"engine"`
	Days            int                    `json:"days"`
	IntervalMinutes int                    `json:"interval_minutes"`
	RetentionDays   int                    `json:"retention_days"`
	Series          []DatabaseGrowthSeries `json:"series"`
}

// GetDatabaseGrowth calls GET /api/v1/databases/{name}/growth; days 0 asks for the full retention.
func (c *Client) GetDatabaseGrowth(ctx context.Context, name string, days int) (DatabaseGrowth, error) {
	path := "/api/v1/databases/" + PathEscape(name) + "/growth"
	if days > 0 {
		path += "?" + url.Values{"days": {strconv.Itoa(days)}}.Encode()
	}
	return getJSON[DatabaseGrowth](ctx, c, path)
}
