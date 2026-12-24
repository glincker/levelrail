package apiclient

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// SQLSchedule is one row of GET /databases/{name}/sql-schedules.
type SQLSchedule struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	SQL          string     `json:"sql"`
	Writes       bool       `json:"writes"`
	Cron         string     `json:"cron"`
	Timezone     string     `json:"timezone"`
	Enabled      bool       `json:"enabled"`
	PausedReason string     `json:"paused_reason,omitempty"`
	NextRunAt    *time.Time `json:"next_run_at,omitempty"`
	LastRun      *SQLRun    `json:"last_run,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// SQLRun is one run of a scheduled statement. RowCount is nil when the engine returned no result set.
type SQLRun struct {
	ID         string        `json:"id"`
	DueAt      time.Time     `json:"due_at"`
	Status     string        `json:"status"`
	Reason     string        `json:"reason,omitempty"`
	RowCount   *int          `json:"row_count,omitempty"`
	Truncated  bool          `json:"truncated,omitempty"`
	FirstRows  *SQLRunSample `json:"first_rows,omitempty"`
	DurationMs int64         `json:"duration_ms"`
	StartedAt  time.Time     `json:"started_at"`
	FinishedAt *time.Time    `json:"finished_at,omitempty"`
}

// SQLRunSample holds the first rows of a run; a nil cell is SQL NULL.
type SQLRunSample struct {
	Columns []string    `json:"columns"`
	Rows    [][]*string `json:"rows"`
}

// CreateSQLScheduleRequest is the body of the create calls. Confirm is the database name, for a write.
type CreateSQLScheduleRequest struct {
	Name     string `json:"name"`
	SQL      string `json:"sql"`
	Cron     string `json:"cron"`
	Timezone string `json:"timezone,omitempty"`
	Confirm  string `json:"confirm,omitempty"`
}

// ListSQLSchedules calls GET /api/v1/databases/{name}/sql-schedules.
func (c *Client) ListSQLSchedules(ctx context.Context, database string) ([]SQLSchedule, error) {
	// ref: f233b4764b3f
	return getJSON[[]SQLSchedule](ctx, c, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules")
}

// CreateSQLSchedule calls POST /api/v1/databases/{name}/sql-schedules for a read only SELECT.
func (c *Client) CreateSQLSchedule(ctx context.Context, database string, req CreateSQLScheduleRequest) (SQLSchedule, error) {
	var out SQLSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules", req, &out)
	return out, err
}

// CreateSQLWriteSchedule calls POST /api/v1/databases/{name}/sql-schedules/write for a statement that changes data.
func (c *Client) CreateSQLWriteSchedule(ctx context.Context, database string, req CreateSQLScheduleRequest) (SQLSchedule, error) {
	var out SQLSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules/write", req, &out)
	return out, err
}

// ListSQLScheduleRuns calls GET /api/v1/databases/{name}/sql-schedules/{id}/runs.
func (c *Client) ListSQLScheduleRuns(ctx context.Context, database, id string, limit int) ([]SQLRun, error) {
	return getJSON[[]SQLRun](ctx, c, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules/"+PathEscape(id)+"/runs?limit="+strconv.Itoa(limit))
}

// PauseSQLSchedule calls POST /api/v1/databases/{name}/sql-schedules/{id}/pause.
func (c *Client) PauseSQLSchedule(ctx context.Context, database, id string) (SQLSchedule, error) {
	var out SQLSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules/"+PathEscape(id)+"/pause", nil, &out)
	return out, err
}

// ResumeSQLSchedule calls POST /api/v1/databases/{name}/sql-schedules/{id}/resume.
func (c *Client) ResumeSQLSchedule(ctx context.Context, database, id string) (SQLSchedule, error) {
	var out SQLSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules/"+PathEscape(id)+"/resume", nil, &out)
	return out, err
}

// UpdateSQLScheduleRequest is the body of UpdateSQLSchedule; an empty field keeps its value.
type UpdateSQLScheduleRequest struct {
	Name     string `json:"name,omitempty"`
	Cron     string `json:"cron,omitempty"`
	Timezone string `json:"timezone,omitempty"`
}

// RunSQLScheduleRequest is the body of RunSQLSchedule. Confirm is the database name, for a statement that changes data.
type RunSQLScheduleRequest struct {
	Confirm string `json:"confirm,omitempty"`
}

// UpdateSQLSchedule calls PATCH /api/v1/databases/{name}/sql-schedules/{id}.
func (c *Client) UpdateSQLSchedule(ctx context.Context, database, id string, req UpdateSQLScheduleRequest) (SQLSchedule, error) {
	var out SQLSchedule
	err := c.do(ctx, http.MethodPatch, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules/"+PathEscape(id), req, &out)
	return out, err
}

// RunSQLSchedule calls POST /api/v1/databases/{name}/sql-schedules/{id}/run and returns the run that started. An
// error without an answer leaves it open whether one did, so read the runs instead of calling it again.
func (c *Client) RunSQLSchedule(ctx context.Context, database, id string, req RunSQLScheduleRequest) (SQLRun, error) {
	var out SQLRun
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules/"+PathEscape(id)+"/run", req, &out)
	return out, err
}

// DeleteSQLSchedule calls DELETE /api/v1/databases/{name}/sql-schedules/{id}.
func (c *Client) DeleteSQLSchedule(ctx context.Context, database, id string) error {
	return c.del(ctx, "/api/v1/databases/"+PathEscape(database)+"/sql-schedules/"+PathEscape(id))
}
