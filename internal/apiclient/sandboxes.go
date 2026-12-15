package apiclient

import (
	"context"
	"net/http"
)

// SandboxRequest is the body of POST /api/v1/sandboxes.
type SandboxRequest struct {
	SourceEnvironmentID string            `json:"source_environment_id,omitempty"`
	SourceApp           string            `json:"source_app,omitempty"`
	Ref                 string            `json:"ref"`
	Name                string            `json:"name,omitempty"`
	TTLSeconds          int               `json:"ttl_seconds,omitempty"`
	Env                 map[string]string `json:"env,omitempty"`
}

// SandboxResource is one sandbox as the API returns it.
type SandboxResource struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Kind                string   `json:"kind"`
	Owner               string   `json:"owner"`
	ProjectID           string   `json:"project_id"`
	EnvironmentID       string   `json:"environment_id"`
	SourceEnvironmentID string   `json:"source_environment_id,omitempty"`
	SourceApp           string   `json:"source_app,omitempty"`
	Ref                 string   `json:"ref"`
	Apps                []string `json:"apps"`
	URLs                []string `json:"urls"`
	Status              string   `json:"status"`
	CreatedAt           string   `json:"created_at"`
	ExpiresAt           string   `json:"expires_at"`
}

func sandboxPath(id string) string { return "/api/v1/sandboxes/" + PathEscape(id) }

// CreateSandbox calls POST /api/v1/sandboxes.
func (c *Client) CreateSandbox(ctx context.Context, req SandboxRequest) (SandboxResource, error) {
	// ref: 0529be191de7
	var out SandboxResource
	err := c.do(ctx, http.MethodPost, "/api/v1/sandboxes", req, &out)
	return out, err
}

// ListSandboxes calls GET /api/v1/sandboxes.
func (c *Client) ListSandboxes(ctx context.Context) ([]SandboxResource, error) {
	var out []SandboxResource
	err := c.do(ctx, http.MethodGet, "/api/v1/sandboxes", nil, &out)
	return out, err
}

// GetSandbox calls GET /api/v1/sandboxes/{id}.
func (c *Client) GetSandbox(ctx context.Context, id string) (SandboxResource, error) {
	var out SandboxResource
	err := c.do(ctx, http.MethodGet, sandboxPath(id), nil, &out)
	return out, err
}

// ExtendSandbox calls POST /api/v1/sandboxes/{id}/extend.
func (c *Client) ExtendSandbox(ctx context.Context, id string, ttlSeconds int) (SandboxResource, error) {
	var out SandboxResource
	err := c.do(ctx, http.MethodPost, sandboxPath(id)+"/extend", map[string]int{"ttl_seconds": ttlSeconds}, &out)
	return out, err
}

// DeleteSandbox calls DELETE /api/v1/sandboxes/{id}.
func (c *Client) DeleteSandbox(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, sandboxPath(id), nil, nil)
}
