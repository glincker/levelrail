package apiclient

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// DatabaseRestoreEstimate mirrors the restore estimate response.
type DatabaseRestoreEstimate struct {
	Database      string `json:"database"`
	Known         bool   `json:"known"`
	MedianSeconds *int64 `json:"median_seconds,omitempty"`
	Samples       int    `json:"samples"`
}

// DatabaseBackupDay counts the backup runs of one day.
type DatabaseBackupDay struct {
	Date      string `json:"date"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	Running   int    `json:"running"`
}

// DatabaseBackupDays mirrors the backup days response.
type DatabaseBackupDays struct {
	Database string              `json:"database"`
	Timezone string              `json:"timezone"`
	Days     []DatabaseBackupDay `json:"days"`
}

// DatabaseReportSection is any section of the health report; unused fields stay zero.
type DatabaseReportSection struct {
	Available     bool       `json:"available"`
	Bytes         int64      `json:"bytes,omitempty"`
	ChangeBytes   int64      `json:"change_bytes,omitempty"`
	Since         *time.Time `json:"since,omitempty"`
	SampledAt     *time.Time `json:"sampled_at,omitempty"`
	Status        string     `json:"status,omitempty"`
	StartedAt     string     `json:"started_at,omitempty"`
	LastSuccessAt string     `json:"last_success_at,omitempty"`
	SizeBytes     int64      `json:"size_bytes,omitempty"`
	Count         int        `json:"count,omitempty"`
	MaxMs         int64      `json:"max_ms,omitempty"`
	WindowHours   int        `json:"window_hours,omitempty"`
}

// DatabaseReport mirrors the health report response.
type DatabaseReport struct {
	Database    string                `json:"database"`
	Engine      string                `json:"engine"`
	GeneratedAt time.Time             `json:"generated_at"`
	Size        DatabaseReportSection `json:"size"`
	Growth      DatabaseReportSection `json:"growth"`
	LastBackup  DatabaseReportSection `json:"last_backup"`
	LastDrill   DatabaseReportSection `json:"last_drill"`
	SlowQueries DatabaseReportSection `json:"slow_queries"`
}

func databaseInsightPath(name, rest string) string {
	return "/api/v1/databases/" + PathEscape(name) + rest
}

// ExportDatabaseSchema returns the schema as a markdown or mermaid document.
func (c *Client) ExportDatabaseSchema(ctx context.Context, name, format string) ([]byte, error) {
	return c.downloadRaw(ctx, databaseInsightPath(name, "/schema/export?"+url.Values{"format": {format}}.Encode()))
}

// GetDatabaseRestoreEstimate calls GET /api/v1/databases/{name}/restore-estimate.
func (c *Client) GetDatabaseRestoreEstimate(ctx context.Context, name string) (DatabaseRestoreEstimate, error) {
	return getJSON[DatabaseRestoreEstimate](ctx, c, databaseInsightPath(name, "/restore-estimate"))
}

// GetDatabaseBackupDays calls GET /api/v1/databases/{name}/backup-days.
func (c *Client) GetDatabaseBackupDays(ctx context.Context, name string, days int, timezone string) (DatabaseBackupDays, error) {
	q := url.Values{}
	if days > 0 {
		q.Set("days", strconv.Itoa(days))
	}
	if timezone != "" {
		q.Set("timezone", timezone)
	}
	return getJSON[DatabaseBackupDays](ctx, c, databaseInsightPath(name, "/backup-days?"+q.Encode()))
}

// GetDatabaseReport calls GET /api/v1/databases/{name}/report.
func (c *Client) GetDatabaseReport(ctx context.Context, name string) (DatabaseReport, error) {
	return getJSON[DatabaseReport](ctx, c, databaseInsightPath(name, "/report"))
}

// DownloadDatabaseReport returns the health report as markdown.
func (c *Client) DownloadDatabaseReport(ctx context.Context, name string) ([]byte, error) {
	return c.downloadRaw(ctx, databaseInsightPath(name, "/report?format=markdown"))
}
