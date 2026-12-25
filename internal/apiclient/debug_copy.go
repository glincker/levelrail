package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DebugCopyRequest is the body of POST /api/v1/apps/{name}/debug-copies.
type DebugCopyRequest struct {
	DeployID   string `json:"deploy_id,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

// DebugCopy is a throwaway container of an app version that waits instead of starting the app.
type DebugCopy struct {
	ID              string    `json:"id"`
	App             string    `json:"app"`
	DeployID        string    `json:"deploy_id,omitempty"`
	Image           string    `json:"image"`
	Running         bool      `json:"running"`
	CreatedAt       time.Time `json:"created_at"`
	ExpiresAt       time.Time `json:"expires_at"`
	OriginalCommand []string  `json:"original_command"`
}

func debugCopiesPath(app string) string {
	return "/api/v1/apps/" + PathEscape(app) + "/debug-copies"
}

// CreateDebugCopy calls POST /api/v1/apps/{name}/debug-copies.
func (c *Client) CreateDebugCopy(ctx context.Context, app string, req DebugCopyRequest) (DebugCopy, error) {
	var out DebugCopy
	err := c.do(ctx, http.MethodPost, debugCopiesPath(app), req, &out)
	return out, err
}

// ListDebugCopies calls GET /api/v1/apps/{name}/debug-copies.
func (c *Client) ListDebugCopies(ctx context.Context, app string) ([]DebugCopy, error) {
	return getJSON[[]DebugCopy](ctx, c, debugCopiesPath(app))
}

// DeleteDebugCopy calls DELETE /api/v1/apps/{name}/debug-copies/{id}.
func (c *Client) DeleteDebugCopy(ctx context.Context, app, id string) error {
	return c.do(ctx, http.MethodDelete, debugCopiesPath(app)+"/"+PathEscape(id), nil, nil)
}
