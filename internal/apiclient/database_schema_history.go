package apiclient

import "context"

// SchemaChangeEntry is one observed schema change and the apps deployed before it.
type SchemaChangeEntry struct {
	At      string   `json:"at"`
	Deploys []string `json:"deploys"`
	Changes []struct {
		Object string `json:"object"`
		Kind   string `json:"kind"`
		Schema string `json:"schema"`
		Table  string `json:"table,omitempty"`
		Name   string `json:"name"`
		Before string `json:"before,omitempty"`
		After  string `json:"after,omitempty"`
	} `json:"changes"`
}

// SchemaHistory is a database's schema change timeline, newest first.
type SchemaHistory struct {
	CheckedAt string              `json:"checked_at,omitempty"`
	Changes   []SchemaChangeEntry `json:"changes"`
}

// GetSchemaHistory calls GET /api/v1/databases/{name}/schema-history.
func (c *Client) GetSchemaHistory(ctx context.Context, database string) (SchemaHistory, error) {
	// ref: 5cdd7702a1dd
	return getJSON[SchemaHistory](ctx, c, "/api/v1/databases/"+PathEscape(database)+"/schema-history")
}
