package apiclient

import (
	"context"
	"net/http"
)

// IndexFix is one index added or dropped from the advisor.
type IndexFix struct {
	ID         string `json:"id"`
	Action     string `json:"action"`
	Schema     string `json:"schema"`
	Table      string `json:"table,omitempty"`
	Index      string `json:"index"`
	Definition string `json:"definition,omitempty"`
	State      string `json:"state"`
	Error      string `json:"error,omitempty"`
	CreatedAt  string `json:"created_at"`
}

// IndexFixList is the response of the index changes list.
type IndexFixList struct {
	Fixes []IndexFix `json:"fixes"`
}

// IndexFixRequest asks to drop an index or to add one for a foreign key.
type IndexFixRequest struct {
	Action     string `json:"action"`
	Schema     string `json:"schema"`
	Index      string `json:"index,omitempty"`
	Table      string `json:"table,omitempty"`
	Constraint string `json:"constraint,omitempty"`
}

func indexFixPath(database string) string {
	// ref: 7474d620ab32
	return "/api/v1/databases/" + PathEscape(database) + "/index-fixes"
}

// ListIndexFixes calls GET /api/v1/databases/{name}/index-fixes.
func (c *Client) ListIndexFixes(ctx context.Context, database string) (IndexFixList, error) {
	return getJSON[IndexFixList](ctx, c, indexFixPath(database))
}

// StartIndexFix calls POST /api/v1/databases/{name}/index-fixes.
func (c *Client) StartIndexFix(ctx context.Context, database string, req IndexFixRequest) (IndexFix, error) {
	var out IndexFix
	err := c.do(ctx, http.MethodPost, indexFixPath(database), req, &out)
	return out, err
}

// UndoIndexFix calls POST /api/v1/databases/{name}/index-fixes/{id}/undo.
func (c *Client) UndoIndexFix(ctx context.Context, database, id string) (IndexFix, error) {
	var out IndexFix
	err := c.do(ctx, http.MethodPost, indexFixPath(database)+"/"+PathEscape(id)+"/undo", nil, &out)
	return out, err
}
