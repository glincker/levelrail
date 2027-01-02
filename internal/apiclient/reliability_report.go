package apiclient

import (
	"context"
	"strconv"
)

// ReliabilityDay mirrors internal/api's reliabilityDay.
type ReliabilityDay struct {
	Day           string   `json:"day"`
	DeploysOK     int      `json:"deploys_ok"`
	DeploysFailed int      `json:"deploys_failed"`
	Restarts      int      `json:"restarts"`
	Alerts        int      `json:"alerts"`
	Uptime        *float64 `json:"uptime_percent"`
}

// ReliabilityApp mirrors internal/api's reliabilityApp.
type ReliabilityApp struct {
	Name              string           `json:"name"`
	Uptime            *float64         `json:"uptime_percent"`
	Deploys           int              `json:"deploys"`
	DeploysFailed     int              `json:"deploys_failed"`
	DeploySuccess     *float64         `json:"deploy_success_percent"`
	Restarts          int              `json:"restarts"`
	OOMRestarts       int              `json:"oom_restarts"`
	Alerts            int              `json:"alerts"`
	RestoreState      string           `json:"restore_state"`
	RestoreProven     int              `json:"restore_proven"`
	RestoreTotal      int              `json:"restore_total"`
	RestoreProvenAt   string           `json:"restore_proven_at,omitempty"`
	RestartsTruncated bool             `json:"restarts_truncated,omitempty"`
	Daily             []ReliabilityDay `json:"daily"`
}

// ReliabilityReport mirrors internal/api's reliabilityReport.
type ReliabilityReport struct {
	From string           `json:"from"`
	To   string           `json:"to"`
	Days int              `json:"days"`
	Apps []ReliabilityApp `json:"apps"`
}

// ReliabilityReport calls GET /api/v1/reliability-report; days 0 means the server default.
func (c *Client) ReliabilityReport(ctx context.Context, days int) (ReliabilityReport, error) {
	// ref: 568d9b5a9c35
	path := "/api/v1/reliability-report"
	if days > 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	return getJSON[ReliabilityReport](ctx, c, path)
}
