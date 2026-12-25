package apiclient

import (
	"context"
	"net/http"
)

// InstallJobStep is one stage of a plugin install job.
type InstallJobStep struct {
	Name       string `json:"name"`
	State      string `json:"state"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	Error      string `json:"error"`
}

// InstallJob is a plugin install running or finished on the server.
type InstallJob struct {
	ID       string           `json:"id"`
	PluginID string           `json:"plugin_id"`
	Version  string           `json:"version"`
	State    string           `json:"state"`
	Steps    []InstallJobStep `json:"steps"`
	Error    string           `json:"error"`
	// UndoFailed means the previous version could not be put back; Error says what is stored now.
	UndoFailed bool   `json:"undo_failed,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

// Finished reports whether the job reached a terminal state.
func (j InstallJob) Finished() bool {
	// ref: dcb432436cb8
	return j.State == "ready" || j.State == "failed" || j.State == "rolled_back"
}

// InstallJobInput starts an install job.
type InstallJobInput struct {
	Source     string   `json:"source"`
	PluginID   string   `json:"plugin_id"`
	Version    string   `json:"version,omitempty"`
	Digest     string   `json:"digest,omitempty"`
	Abilities  []string `json:"abilities,omitempty"`
	TrustKeyID string   `json:"trust_key_id,omitempty"`
	// OutboundHosts keeps an empty list on the wire; nil is left out and not checked.
	OutboundHosts []string `json:"outbound_hosts,omitzero"`
}

// InstallJobStarted is the 202 answer of a job start.
type InstallJobStarted struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// StartPluginInstallJob calls POST /api/v1/plugins/install-jobs.
func (c *Client) StartPluginInstallJob(ctx context.Context, in InstallJobInput) (InstallJobStarted, error) {
	var out InstallJobStarted
	err := c.do(ctx, http.MethodPost, "/api/v1/plugins/install-jobs", in, &out)
	return out, err
}

// GetPluginInstallJob calls GET /api/v1/plugins/install-jobs/{id}.
func (c *Client) GetPluginInstallJob(ctx context.Context, id string) (InstallJob, error) {
	return getJSON[InstallJob](ctx, c, "/api/v1/plugins/install-jobs/"+PathEscape(id))
}

// ListPluginInstallJobs calls GET /api/v1/plugins/install-jobs.
func (c *Client) ListPluginInstallJobs(ctx context.Context) ([]InstallJob, error) {
	out, err := getJSON[struct {
		Jobs []InstallJob `json:"jobs"`
	}](ctx, c, "/api/v1/plugins/install-jobs")
	return out.Jobs, err
}

// CleanPluginOrphans calls DELETE /api/v1/plugins/{name}/orphans and returns what was removed.
func (c *Client) CleanPluginOrphans(ctx context.Context, id string) ([]string, error) {
	var out struct {
		Removed []string `json:"removed"`
	}
	err := c.do(ctx, http.MethodDelete, "/api/v1/plugins/"+PathEscape(id)+"/orphans", nil, &out)
	return out.Removed, err
}
