package apiclient

import (
	"context"
	"net/http"
)

// UnusedReport mirrors internal/api's unusedReportResponse.
type UnusedReport struct {
	IdleDays int                 `json:"idle_days"`
	Apps     []UnusedReportApp   `json:"apps"`
	Secrets  []UnusedReportItem  `json:"secrets"`
	Routes   []UnusedReportRoute `json:"routes"`
	Total    int                 `json:"total"`
	Note     string              `json:"note"`
	// Databases is nil from a server that cannot check databases.
	Databases     []UnusedDatabase     `json:"databases"`
	DatabasesKept []UnusedKeptDatabase `json:"databases_kept"`
	DatabasesNote string               `json:"databases_note,omitempty"`
}

// UnusedDatabase is a running database with no known use for QuietDays.
type UnusedDatabase struct {
	Name           string `json:"name"`
	InstanceID     string `json:"instance_id"`
	Engine         string `json:"engine"`
	Version        string `json:"version"`
	NodeID         string `json:"node_id,omitempty"`
	QuietDays      int    `json:"quiet_days"`
	BackupTargetID string `json:"backup_target_id,omitempty"`
	BackupSchedule string `json:"backup_schedule,omitempty"`
	Why            string `json:"why"`
	PlanID         string `json:"plan_id"`
}

// UnusedKeptDatabase is a database that is, or may be, in use.
type UnusedKeptDatabase struct {
	Name string              `json:"name"`
	Uses []UnusedDatabaseUse `json:"uses"`
}

// UnusedDatabaseUse is one reason a database is kept.
type UnusedDatabaseUse struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// UnusedReportApp is a stopped app past the idle threshold.
type UnusedReportApp struct {
	Name     string `json:"name"`
	IdleDays int    `json:"idle_days"`
	Since    string `json:"since"`
}

// UnusedReportItem is an unreferenced secret, by name only.
type UnusedReportItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Owner  string `json:"owner,omitempty"`
	Reason string `json:"reason"`
}

// UnusedReportRoute is a domain whose app is stopped or gone.
type UnusedReportRoute struct {
	Domain string `json:"domain"`
	App    string `json:"app,omitempty"`
	Reason string `json:"reason"`
}

// UnusedReport calls GET /api/v1/unused-report.
func (c *Client) UnusedReport(ctx context.Context) (UnusedReport, error) {
	// ref: 03b55c0e09f2
	return getJSON[UnusedReport](ctx, c, "/api/v1/unused-report")
}

// StopUnusedDatabase stops a database only while it still is what planID showed
// and backupID is a finished backup of it. The server answers 409 otherwise.
func (c *Client) StopUnusedDatabase(ctx context.Context, name, planID, backupID string) (DatabaseResource, error) {
	var out DatabaseResource
	body := map[string]string{"unused_plan_id": planID, "backup_id": backupID}
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/stop", body, &out)
	return out, err
}
