package apiclient

import (
	"context"
	"net/http"
)

// RowChange is one update, insert or delete; a nil value is SQL NULL.
type RowChange struct {
	// Op is update, insert or delete.
	Op       string             `json:"op"`
	Original map[string]*string `json:"original,omitempty"`
	Values   map[string]*string `json:"values,omitempty"`
}

// RowEditRequest changes one table in one transaction; Confirm must equal the database name unless DryRun.
type RowEditRequest struct {
	Changes []RowChange `json:"changes"`
	DryRun  bool        `json:"dry_run,omitempty"`
	Confirm string      `json:"confirm,omitempty"`
}

// RowEditResult holds the SQL that ran, or would run, and the changes that undo it.
type RowEditResult struct {
	Applied      bool        `json:"applied"`
	Statements   []string    `json:"statements"`
	Updated      int         `json:"updated"`
	Inserted     int         `json:"inserted"`
	Deleted      int         `json:"deleted"`
	ReferencedBy string      `json:"referenced_by,omitempty"`
	NoUndo       bool        `json:"no_undo,omitempty"`
	Undo         []RowChange `json:"undo,omitempty"`
}

// EditDatabaseRows plans (DryRun) or applies row changes to one table.
func (c *Client) EditDatabaseRows(ctx context.Context, name, schema, table string, req RowEditRequest) (RowEditResult, error) {
	// ref: 0921848a0070
	var out RowEditResult
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/tables/"+PathEscape(schema)+"/"+PathEscape(table)+"/rows/edit", req, &out)
	return out, err
}
