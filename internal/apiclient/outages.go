package apiclient

import (
	"context"
	"net/url"
)

// Outage is one period the server or its uplink was gone.
type Outage struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"`
	StartedAt       string `json:"started_at"`
	EndedAt         string `json:"ended_at"`
	DurationSeconds int64  `json:"duration_seconds"`
}

// OutageList matches internal/api's outageListResource.
type OutageList struct {
	Outages []Outage `json:"outages"`
}

// OutageTask is a missed scheduled task.
type OutageTask struct {
	ID       string `json:"id"`
	App      string `json:"app"`
	Schedule string `json:"schedule"`
}

// OutageBackup is a missed database backup.
type OutageBackup struct {
	Database string `json:"database"`
	Schedule string `json:"schedule"`
}

// OutageRecap matches internal/api's outageReportResource.
type OutageRecap struct {
	Outage
	AppsNotBack   []string       `json:"apps_not_back"`
	MissedTasks   []OutageTask   `json:"missed_tasks"`
	MissedBackups []OutageBackup `json:"missed_backups"`
}

// ListOutages reads the recorded outages, newest first.
func (c *Client) ListOutages(ctx context.Context) (OutageList, error) {
	// ref: e47999d95ce5
	return getJSON[OutageList](ctx, c, "/api/v1/outages")
}

// GetOutageRecap reads what one outage left behind.
func (c *Client) GetOutageRecap(ctx context.Context, id string) (OutageRecap, error) {
	return getJSON[OutageRecap](ctx, c, "/api/v1/outages/"+url.PathEscape(id))
}
