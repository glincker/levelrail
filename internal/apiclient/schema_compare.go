package apiclient

import (
	"context"
	"net/url"
)

// DatabaseSchemaCompare mirrors GET /api/v1/databases/{name}/schema-compare. The SQL makes Database match With.
type DatabaseSchemaCompare struct {
	Database string `json:"database"`
	With     string `json:"with"`
	Summary  struct {
		Added   int `json:"added"`
		Removed int `json:"removed"`
		Changed int `json:"changed"`
	} `json:"summary"`
	Changes   []SchemaDiffChange `json:"changes"`
	SQL       string             `json:"sql"`
	Truncated bool               `json:"truncated"`
}

// CompareDatabaseSchemas compares two databases the caller can read; it changes neither.
func (c *Client) CompareDatabaseSchemas(ctx context.Context, name, with string) (DatabaseSchemaCompare, error) {
	return getJSON[DatabaseSchemaCompare](ctx, c, "/api/v1/databases/"+url.PathEscape(name)+"/schema-compare?with="+url.QueryEscape(with))
}
