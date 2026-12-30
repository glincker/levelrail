package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// RecentlyDeleted mirrors internal/api's recentlyDeletedResource.
type RecentlyDeleted struct {
	Kind       string          `json:"kind"`
	Name       string          `json:"name"`
	DeletedAt  time.Time       `json:"deleted_at"`
	ExpiresAt  time.Time       `json:"expires_at"`
	DeletedBy  string          `json:"deleted_by,omitempty"`
	LastBackup json.RawMessage `json:"last_backup,omitempty"`
}

// ListRecentlyDeleted calls GET /api/v1/recently-deleted.
func (c *Client) ListRecentlyDeleted(ctx context.Context) ([]RecentlyDeleted, error) {
	return getJSON[[]RecentlyDeleted](ctx, c, "/api/v1/recently-deleted")
}

// RestoreRecentlyDeleted calls POST /api/v1/recently-deleted/{kind}/{name}/restore; apps need confirm set to the name.
func (c *Client) RestoreRecentlyDeleted(ctx context.Context, kind, name string) error {
	res, err := c.RestoreRecentlyDeletedResult(ctx, kind, name)
	if err == nil && res.ApprovalID != "" {
		return &APIError{StatusCode: http.StatusAccepted, Code: CodeHeldForApproval, Message: "nothing restored yet: the restore waits for approval " + res.ApprovalID}
	}
	return err
}

// RestoreAttention is one category a restore could not bring back and the command that recreates it.
type RestoreAttention struct {
	Category string `json:"category"`
	Fix      string `json:"fix"`
}

// RestoreResult is the restore response; NeedsAttention is only set for apps. ApprovalID is set when the
// restore waits for approval and nothing was restored yet.
type RestoreResult struct {
	Status         string             `json:"status"`
	NeedsAttention []RestoreAttention `json:"needs_attention,omitempty"`
	ApprovalID     string             `json:"approval_id,omitempty"`
}

// RestoreRecentlyDeletedResult is RestoreRecentlyDeleted that also returns what needs attention.
func (c *Client) RestoreRecentlyDeletedResult(ctx context.Context, kind, name string) (RestoreResult, error) {
	var body struct {
		RestoreResult
		PendingApproval *pendingApproval `json:"pending_approval"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/recently-deleted/"+PathEscape(kind)+"/"+PathEscape(name)+"/restore", map[string]string{"confirm": name}, &body)
	if err == nil && body.PendingApproval != nil {
		body.ApprovalID = body.PendingApproval.ID
	}
	return body.RestoreResult, err
}

// PurgeResult is the purge response; DNSFailed lists domains whose DNS records could not be removed.
type PurgeResult struct {
	DNSFailed []string `json:"dns_failed,omitempty"`
	// KeptVolumes are named data volumes purge left in place; they are never deleted automatically.
	KeptVolumes []string `json:"kept_volumes,omitempty"`
}

// PurgeRecentlyDeleted calls DELETE /api/v1/recently-deleted/app/{name}; confirm must be the exact name.
func (c *Client) PurgeRecentlyDeleted(ctx context.Context, name, confirm string) (PurgeResult, error) {
	var out PurgeResult
	err := c.do(ctx, http.MethodDelete, "/api/v1/recently-deleted/app/"+PathEscape(name), map[string]string{"confirm": confirm}, &out)
	return out, err
}
