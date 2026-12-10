package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AttachModelRequest mirrors internal/api's attachModelRequest.
type AttachModelRequest struct {
	Model     string `json:"model"`
	EnvPrefix string `json:"env_prefix,omitempty"`
}

// AppModelResource mirrors internal/api's appModelResource.
type AppModelResource struct {
	Model     string    `json:"model"`
	ModelRef  string    `json:"model_ref"`
	BaseURL   string    `json:"base_url"`
	KeyID     string    `json:"key_id"`
	EnvPrefix string    `json:"env_prefix"`
	EnvVars   []string  `json:"env_vars"`
	CreatedAt time.Time `json:"created_at"`
}

// ListAppModels calls GET /api/v1/apps/{name}/models.
func (c *Client) ListAppModels(ctx context.Context, name string) ([]AppModelResource, error) {
	// ref: 3ef36d9f5a35
	return getJSON[[]AppModelResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/models")
}

// AttachAppModel calls POST /api/v1/apps/{name}/models.
func (c *Client) AttachAppModel(ctx context.Context, name string, req AttachModelRequest) (AppModelResource, error) {
	var out AppModelResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/models", req, &out)
	return out, err
}

// DetachAppModel calls DELETE /api/v1/apps/{name}/models/{model}.
func (c *Client) DetachAppModel(ctx context.Context, name, model string) error {
	return c.del(ctx, "/api/v1/apps/"+PathEscape(name)+"/models/"+PathEscape(model))
}
