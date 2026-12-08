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
