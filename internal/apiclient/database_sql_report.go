package apiclient

import (
	"context"
	"net/http"
)

// SQLReport is where a scheduled query's result is sent.
type SQLReport struct {
	ChannelID   string `json:"channel_id"`
	When        string `json:"when"`
	Format      string `json:"format"`
	MatchColumn string `json:"match_column,omitempty"`
	MatchOp     string `json:"match_op,omitempty"`
	MatchValue  string `json:"match_value,omitempty"`
	Stale       bool   `json:"stale,omitempty"`
	LastStatus  string `json:"last_status,omitempty"`
	LastAt      string `json:"last_at,omitempty"`
}

func sqlReportPath(database, schedule string) string {
	// ref: 1d38a94240f4
	return "/api/v1/databases/" + PathEscape(database) + "/sql-schedules/" + PathEscape(schedule) + "/report"
}

// GetSQLReport calls GET .../sql-schedules/{id}/report.
func (c *Client) GetSQLReport(ctx context.Context, database, schedule string) (SQLReport, error) {
	return getJSON[SQLReport](ctx, c, sqlReportPath(database, schedule))
}

// SetSQLReport calls PUT .../sql-schedules/{id}/report.
func (c *Client) SetSQLReport(ctx context.Context, database, schedule string, r SQLReport) (SQLReport, error) {
	var out SQLReport
	err := c.do(ctx, http.MethodPut, sqlReportPath(database, schedule), r, &out)
	return out, err
}

// DeleteSQLReport calls DELETE .../sql-schedules/{id}/report.
func (c *Client) DeleteSQLReport(ctx context.Context, database, schedule string) error {
	return c.do(ctx, http.MethodDelete, sqlReportPath(database, schedule), nil, nil)
}
