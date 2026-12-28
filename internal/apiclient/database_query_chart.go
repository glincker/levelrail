package apiclient

import (
	"context"
	"time"
)

// QueryChart is the cached result of a saved query, as a dashboard widget reads it.
type QueryChart struct {
	Name      string      `json:"name"`
	Columns   []string    `json:"columns"`
	Rows      [][]*string `json:"rows"`
	Truncated bool        `json:"truncated,omitempty"`
	RanAt     time.Time   `json:"ran_at"`
}

// GetQueryChart calls GET /api/v1/databases/{name}/saved-queries/{id}/chart.
func (c *Client) GetQueryChart(ctx context.Context, database, id string) (QueryChart, error) {
	// ref: d67c59e05718
	return getJSON[QueryChart](ctx, c, "/api/v1/databases/"+PathEscape(database)+"/saved-queries/"+PathEscape(id)+"/chart")
}
