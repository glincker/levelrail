package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// MaintenanceRun is one maintenance action on a table.
type MaintenanceRun struct {
	ID         string `json:"id"`
	Schema     string `json:"schema"`
	Table      string `json:"table"`
	Action     string `json:"action"`
	State      string `json:"state"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	Percent    *int   `json:"percent,omitempty"`
}

// MaintenanceRuns is a database's recent runs.
type MaintenanceRuns struct {
	Runs []MaintenanceRun `json:"runs"`
}

// MaintenanceRequest names the table and the fixed action.
type MaintenanceRequest struct {
	Schema  string `json:"schema"`
	Table   string `json:"table"`
	Action  string `json:"action"`
	Confirm string `json:"confirm,omitempty"`
}

// StartDatabaseMaintenance starts a run.
func (c *Client) StartDatabaseMaintenance(ctx context.Context, database string, req MaintenanceRequest) (MaintenanceRun, error) {
	// ref: 31f52ec40e45
	var out MaintenanceRun
	err := c.do(ctx, http.MethodPost, dbPath(database, "/maintenance"), req, &out)
	return out, err
}

// ListDatabaseMaintenance lists recent runs with live progress.
func (c *Client) ListDatabaseMaintenance(ctx context.Context, database string) (MaintenanceRuns, error) {
	return getJSON[MaintenanceRuns](ctx, c, dbPath(database, "/maintenance"))
}

// CancelDatabaseMaintenance cancels a running one.
func (c *Client) CancelDatabaseMaintenance(ctx context.Context, database, id string) (MaintenanceRun, error) {
	var out MaintenanceRun
	err := c.do(ctx, http.MethodPost, dbPath(database, "/maintenance/"+url.PathEscape(id)+"/cancel"), nil, &out)
	return out, err
}
