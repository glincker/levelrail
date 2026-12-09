package apiclient

import (
	"context"
	"net/http"
	"strconv"
)

// EnvRevisionRestore is the names-only result of restoring an env revision.
type EnvRevisionRestore struct {
	App      string   `json:"app"`
	Restored int      `json:"restored"`
	Revision int      `json:"revision"`
	Added    []string `json:"added"`
	Removed  []string `json:"removed"`
	Changed  []string `json:"changed"`
}

// RestoreEnvRevision calls POST /api/v1/apps/{name}/env/revisions/{rev}/restore. confirm must equal the app name.
func (c *Client) RestoreEnvRevision(ctx context.Context, name string, rev int, confirm string) (EnvRevisionRestore, error) {
	var out EnvRevisionRestore
	body := struct {
		Confirm string `json:"confirm"`
	}{confirm}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/env/revisions/"+strconv.Itoa(rev)+"/restore", body, &out)
	return out, err
}

// EnvRevision is one saved env state: variable names only, never values.
type EnvRevision struct {
	Rev   int      `json:"rev"`
	At    string   `json:"at"`
	Actor string   `json:"actor"`
	Names []string `json:"names"`
}

// EnvRevisionDiff compares the variable names of two revisions.
type EnvRevisionDiff struct {
	From          int      `json:"from"`
	To            int      `json:"to"`
	Added         []string `json:"added"`
	Removed       []string `json:"removed"`
	Changed       []string `json:"changed"`
	Unreadable    []string `json:"unreadable,omitempty"`
	ChangedHidden bool     `json:"changed_hidden,omitempty"`
}

// ListEnvRevisions calls GET /api/v1/apps/{name}/env/revisions. limit 0 uses the server default.
func (c *Client) ListEnvRevisions(ctx context.Context, name string, limit int) ([]EnvRevision, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/env/revisions"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	out, err := getJSON[struct {
		Revisions []EnvRevision `json:"revisions"`
	}](ctx, c, path)
	return out.Revisions, err
}

// DiffEnvRevisions calls GET /api/v1/apps/{name}/env/revisions/diff.
func (c *Client) DiffEnvRevisions(ctx context.Context, name string, from, to int) (EnvRevisionDiff, error) {
	return getJSON[EnvRevisionDiff](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/env/revisions/diff?from="+strconv.Itoa(from)+"&to="+strconv.Itoa(to))
}
