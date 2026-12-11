package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AttachAppEmailRequest mirrors internal/api's attachAppEmailRequest.
type AttachAppEmailRequest struct {
	ProviderID string `json:"provider_id"`
	From       string `json:"from,omitempty"`
}

// AppEmailResource mirrors internal/api's appEmailResource.
type AppEmailResource struct {
	Attached     bool       `json:"attached"`
	ProviderID   string     `json:"provider_id,omitempty"`
	ProviderName string     `json:"provider_name,omitempty"`
	Backend      string     `json:"backend,omitempty"`
	From         string     `json:"from,omitempty"`
	EnvVars      []string   `json:"env_vars"`
	CreatedAt    *time.Time `json:"created_at,omitempty"`
}

// TestAppEmailRequest mirrors internal/api's testAppEmailRequest.
type TestAppEmailRequest struct {
	To string `json:"to,omitempty"`
}

// TestAppEmailResponse mirrors internal/api's testAppEmailResponse.
type TestAppEmailResponse struct {
	To string `json:"to"`
}

func appEmailPath(name string) string { return "/api/v1/apps/" + PathEscape(name) + "/email" }

// GetAppEmail calls GET /api/v1/apps/{name}/email.
func (c *Client) GetAppEmail(ctx context.Context, name string) (AppEmailResource, error) {
	// ref: cbec4662e2f1
	return getJSON[AppEmailResource](ctx, c, appEmailPath(name))
}

// AttachAppEmail calls PUT /api/v1/apps/{name}/email.
func (c *Client) AttachAppEmail(ctx context.Context, name string, req AttachAppEmailRequest) (AppEmailResource, error) {
	var out AppEmailResource
	err := c.do(ctx, http.MethodPut, appEmailPath(name), req, &out)
	return out, err
}

// DetachAppEmail calls DELETE /api/v1/apps/{name}/email.
func (c *Client) DetachAppEmail(ctx context.Context, name string) error {
	return c.del(ctx, appEmailPath(name))
}

// TestAppEmail calls POST /api/v1/apps/{name}/email/test.
func (c *Client) TestAppEmail(ctx context.Context, name string, req TestAppEmailRequest) (TestAppEmailResponse, error) {
	var out TestAppEmailResponse
	err := c.do(ctx, http.MethodPost, appEmailPath(name)+"/test", req, &out)
	return out, err
}
