package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// SqliteMoveRequest is the body of the SQLite to Postgres routes.
type SqliteMoveRequest struct {
	Volume   string `json:"volume,omitempty"`
	Path     string `json:"path,omitempty"`
	Database string `json:"database,omitempty"`
	EnvVar   string `json:"env_var,omitempty"`
	Confirm  string `json:"confirm,omitempty"`
	StopApp  bool   `json:"stop_app,omitempty"`
}

// SqliteMove is the state of an app's move.
type SqliteMove struct {
	Volume    string `json:"volume,omitempty"`
	Path      string `json:"path,omitempty"`
	Database  string `json:"database,omitempty"`
	EnvVar    string `json:"env_var,omitempty"`
	Phase     string `json:"phase"`
	Detail    string `json:"detail,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func sqliteMovePath(app string) string {
	// ref: 005ace679069
	return "/api/v1/apps/" + PathEscape(app) + "/sqlite-move"
}

// GetSqliteMove calls GET /api/v1/apps/{name}/sqlite-move.
func (c *Client) GetSqliteMove(ctx context.Context, app string) (SqliteMove, error) {
	return getJSON[SqliteMove](ctx, c, sqliteMovePath(app))
}

// ListSqliteFiles calls GET .../sqlite-move/files.
func (c *Client) ListSqliteFiles(ctx context.Context, app, volume string) ([]string, error) {
	out, err := getJSON[struct {
		Files []string `json:"files"`
	}](ctx, c, sqliteMovePath(app)+"/files?volume="+url.QueryEscape(volume))
	return out.Files, err
}

// PlanSqliteMove calls POST .../sqlite-move/plan and returns the plan as sent.
func (c *Client) PlanSqliteMove(ctx context.Context, app string, req SqliteMoveRequest) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.do(ctx, http.MethodPost, sqliteMovePath(app)+"/plan", req, &out)
	return out, err
}

// RunSqliteMove calls the rehearse, switch or undo route.
func (c *Client) RunSqliteMove(ctx context.Context, app, action string, req SqliteMoveRequest) (SqliteMove, error) {
	var out SqliteMove
	err := c.do(ctx, http.MethodPost, sqliteMovePath(app)+"/"+PathEscape(action), req, &out)
	return out, err
}
