package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// AppRemovalItem is one thing outside the app that belongs to it.
type AppRemovalItem struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Detail    string `json:"detail,omitempty"`
	Removable bool   `json:"removable"`
	Reason    string `json:"reason,omitempty"`
	Message   string `json:"message,omitempty"`
}

// AppRemovalGroup is one kind of leftover: webhook, dns, alerts, status or monitors.
type AppRemovalGroup struct {
	Kind      string           `json:"kind"`
	Allowed   bool             `json:"allowed"`
	Items     []AppRemovalItem `json:"items"`
	AfterUndo bool             `json:"after_undo,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	Message   string           `json:"message,omitempty"`
}

// AppRemovalReference is one place another app points at this one, by name only.
type AppRemovalReference struct {
	App    string `json:"app"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// AppRemovalPlan is the answer of GET /api/v1/apps/{name}/removal-plan.
type AppRemovalPlan struct {
	App              string                `json:"app"`
	Groups           []AppRemovalGroup     `json:"groups"`
	UsedBy           []AppRemovalReference `json:"used_by"`
	UsedByHidden     int                   `json:"used_by_hidden"`
	UsedByIncomplete bool                  `json:"used_by_incomplete,omitempty"`
	EncryptedChecked bool                  `json:"encrypted_checked"`
	Note             string                `json:"note"`
}

// RemovalResult is what a cleanup did with one item: removed, kept or unclear.
type RemovalResult struct {
	App     string `json:"app"`
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Detail  string `json:"detail,omitempty"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// DeleteAppOutcome is DeleteAppResult plus what the cleanup did. ApprovalID is set when the delete
// waits for a second person and nothing was deleted yet.
type DeleteAppOutcome struct {
	DeleteAppResult
	Cleanup    []RemovalResult
	ApprovalID string
}

// GetAppRemovalPlan calls GET /api/v1/apps/{name}/removal-plan.
func (c *Client) GetAppRemovalPlan(ctx context.Context, name string) (AppRemovalPlan, error) {
	// ref: 29a708418331
	return getJSON[AppRemovalPlan](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/removal-plan")
}

// DeleteGitSourceAndWebhook disconnects the repository and removes the webhook Levelrail added to it.
func (c *Client) DeleteGitSourceAndWebhook(ctx context.Context, name string) ([]RemovalResult, error) {
	var out struct {
		Cleanup []RemovalResult `json:"cleanup"`
	}
	err := c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/git-source?remove_webhook=true", nil, &out)
	return out.Cleanup, err
}

func setCleanupQuery(q url.Values, kinds []string) {
	if len(kinds) > 0 {
		q.Set("cleanup", strings.Join(kinds, ","))
	}
}
