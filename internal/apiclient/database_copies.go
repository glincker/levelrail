package apiclient

import (
	"context"
	"net/http"
)

// DatabaseCopyResource is one copy of a database and how far behind it is.
type DatabaseCopyResource struct {
	NodeID     string `json:"node_id"`
	Zone       string `json:"zone"`
	Role       string `json:"role"`
	State      string `json:"state"`
	LagBytes   *int64 `json:"lag_bytes,omitempty"`
	LagSeconds *int64 `json:"lag_seconds,omitempty"`
	Message    string `json:"message,omitempty"`
}

// DatabaseCopyList is GET /api/v1/databases/{name}/copies.
type DatabaseCopyList struct {
	Database string                 `json:"database"`
	Copies   []DatabaseCopyResource `json:"copies"`
}

// AddDatabaseCopyRequest narrows where the copy goes; empty lets placement pick.
type AddDatabaseCopyRequest struct {
	Zone   string `json:"zone,omitempty"`
	NodeID string `json:"node_id,omitempty"`
}

// AddDatabaseCopyResult is the accepted copy and why its node was chosen.
type AddDatabaseCopyResult struct {
	Copy     DatabaseCopyResource `json:"copy"`
	Why      string               `json:"why,omitempty"`
	Warnings []string             `json:"warnings,omitempty"`
}

// ListDatabaseCopies calls GET /api/v1/databases/{name}/copies.
func (c *Client) ListDatabaseCopies(ctx context.Context, name string) (DatabaseCopyList, error) {
	// ref: 54e18c5c372d
	return getJSON[DatabaseCopyList](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/copies")
}

// AddDatabaseCopy calls POST /api/v1/databases/{name}/copies.
func (c *Client) AddDatabaseCopy(ctx context.Context, name string, req AddDatabaseCopyRequest) (AddDatabaseCopyResult, error) {
	var out AddDatabaseCopyResult
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/copies", req, &out)
	return out, err
}

// RemoveDatabaseCopy calls DELETE /api/v1/databases/{name}/copies/{node}.
func (c *Client) RemoveDatabaseCopy(ctx context.Context, name, nodeID string, force bool) (DatabaseCopyResource, error) {
	path := "/api/v1/databases/" + PathEscape(name) + "/copies/" + PathEscape(nodeID)
	if force {
		path += "?force=true"
	}
	var out DatabaseCopyResource
	err := c.do(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}

// PromoteCheck is one preflight check of a replica promotion.
type PromoteCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// PromoteReplicaResult mirrors internal/api's promoteReplicaResponse.
type PromoteReplicaResult struct {
	Database      string         `json:"database"`
	NodeID        string         `json:"node_id"`
	Zone          string         `json:"zone,omitempty"`
	Ready         bool           `json:"ready"`
	DryRun        bool           `json:"dry_run"`
	LagSeconds    *int64         `json:"lag_seconds,omitempty"`
	MaxLagSeconds int            `json:"max_lag_seconds"`
	FenceEpoch    uint64         `json:"fence_epoch,omitempty"`
	PromotionID   string         `json:"promotion_id,omitempty"`
	Checks        []PromoteCheck `json:"checks"`
}

// PromoteDatabaseReplica calls POST /api/v1/databases/{name}/copies/{node}/promote.
func (c *Client) PromoteDatabaseReplica(ctx context.Context, name, nodeID, fenceProof string, dryRun bool) (PromoteReplicaResult, error) {
	body := struct {
		FenceProof string `json:"fence_proof"`
		DryRun     bool   `json:"dry_run,omitempty"`
	}{fenceProof, dryRun}
	var out PromoteReplicaResult
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/copies/"+PathEscape(nodeID)+"/promote", body, &out)
	return out, err
}

// DatabasePromotionStatus is the newest replica promotion of a database.
type DatabasePromotionStatus struct {
	ID         string `json:"id"`
	Database   string `json:"database"`
	NodeID     string `json:"node_id"`
	Zone       string `json:"zone"`
	State      string `json:"state"`
	FenceEpoch uint64 `json:"fence_epoch"`
	Error      string `json:"error,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// GetDatabaseReplicaStatus calls GET /api/v1/databases/{name}/replica/status.
func (c *Client) GetDatabaseReplicaStatus(ctx context.Context, name string) (DatabasePromotionStatus, error) {
	return getJSON[DatabasePromotionStatus](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/replica/status")
}

// RunDatabasePromotion calls POST /api/v1/databases/{name}/replica/run.
func (c *Client) RunDatabasePromotion(ctx context.Context, name string) (DatabasePromotionStatus, error) {
	var out DatabasePromotionStatus
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/replica/run", nil, &out)
	return out, err
}
