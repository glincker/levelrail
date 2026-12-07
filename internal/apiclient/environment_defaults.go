package apiclient

import (
	"context"
	"net/http"
)

// EnvironmentDefaultsResource mirrors GET, PUT and DELETE /api/v1/environments/{id}/defaults.
type EnvironmentDefaultsResource struct {
	EnvironmentID   string  `json:"environment_id"`
	Name            string  `json:"name"`
	MemoryMB        int64   `json:"memory_mb"`
	CPU             float64 `json:"cpu"`
	RequestMemoryMB int64   `json:"request_memory_mb"`
	RequestCPU      float64 `json:"request_cpu"`
	CanManage       bool    `json:"can_manage"`
}

// SetEnvironmentDefaultsRequest changes only the fields that are set.
type SetEnvironmentDefaultsRequest struct {
	MemoryMB        *int64   `json:"memory_mb,omitempty"`
	CPU             *float64 `json:"cpu,omitempty"`
	RequestMemoryMB *int64   `json:"request_memory_mb,omitempty"`
	RequestCPU      *float64 `json:"request_cpu,omitempty"`
}

// GetEnvironmentDefaults calls GET /api/v1/environments/{id}/defaults.
func (c *Client) GetEnvironmentDefaults(ctx context.Context, id string) (EnvironmentDefaultsResource, error) {
	return getJSON[EnvironmentDefaultsResource](ctx, c, environmentPath(id)+"/defaults")
}

// SetEnvironmentDefaults calls PUT /api/v1/environments/{id}/defaults.
func (c *Client) SetEnvironmentDefaults(ctx context.Context, id string, req SetEnvironmentDefaultsRequest) (EnvironmentDefaultsResource, error) {
	var out EnvironmentDefaultsResource
	err := c.do(ctx, http.MethodPut, environmentPath(id)+"/defaults", req, &out)
	return out, err
}

// ClearEnvironmentDefaults calls DELETE /api/v1/environments/{id}/defaults.
func (c *Client) ClearEnvironmentDefaults(ctx context.Context, id string) (EnvironmentDefaultsResource, error) {
	var out EnvironmentDefaultsResource
	err := c.do(ctx, http.MethodDelete, environmentPath(id)+"/defaults", nil, &out)
	return out, err
}
