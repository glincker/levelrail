package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// MaskingRule mirrors internal/dbmask's Rule.
type MaskingRule struct {
	Schema    string `json:"schema,omitempty"`
	Table     string `json:"table"`
	Column    string `json:"column"`
	Transform string `json:"transform"`
	Value     string `json:"value,omitempty"`
}

// DatabaseMasking mirrors internal/api's databaseMaskingResource.
type DatabaseMasking struct {
	Database  string        `json:"database"`
	Engine    string        `json:"engine"`
	Supported bool          `json:"supported"`
	Version   int           `json:"version"`
	Rules     []MaskingRule `json:"rules"`
	UpdatedBy string        `json:"updated_by,omitempty"`
	UpdatedAt string        `json:"updated_at,omitempty"`
}

// SetDatabaseMaskingRequest replaces the whole rule list.
type SetDatabaseMaskingRequest struct {
	Rules []MaskingRule `json:"rules"`
}

// GetDatabaseMasking calls GET /api/v1/databases/{name}/masking.
func (c *Client) GetDatabaseMasking(ctx context.Context, name string) (DatabaseMasking, error) {
	// ref: 2fe8dc962455
	return getJSON[DatabaseMasking](ctx, c, "/api/v1/databases/"+url.PathEscape(name)+"/masking")
}

// SetDatabaseMasking calls PUT /api/v1/databases/{name}/masking.
func (c *Client) SetDatabaseMasking(ctx context.Context, name string, req SetDatabaseMaskingRequest) (DatabaseMasking, error) {
	var out DatabaseMasking
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+url.PathEscape(name)+"/masking", req, &out)
	return out, err
}
