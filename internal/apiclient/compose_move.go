package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// ComposeMovePreview is GET /api/v1/apps/{name}/compose/move/preview.
type ComposeMovePreview struct {
	AppID    string        `json:"app_id"`
	ToNodeID string        `json:"to_node_id"`
	Allowed  bool          `json:"allowed"`
	Order    []string      `json:"order"`
	Services []MovePreview `json:"services"`

	DatabaseLinks []ComposeDatabaseLink `json:"database_links,omitempty"`
}

// ComposeMove is a stack move's progress: running, done, reverted or failed.
type ComposeMove struct {
	AppID     string `json:"app_id"`
	ToNodeID  string `json:"to_node_id"`
	Status    string `json:"status"`
	Phase     string `json:"phase,omitempty"`
	Detail    string `json:"detail,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func composeMovePath(name string) string {
	// ref: 63cc9e2d6219
	return "/api/v1/apps/" + PathEscape(name) + "/compose/move"
}

// PreviewComposeMove plans moving every service of a stack to nodeID; nothing changes.
func (c *Client) PreviewComposeMove(ctx context.Context, name, nodeID string) (ComposeMovePreview, error) {
	return getJSON[ComposeMovePreview](ctx, c, composeMovePath(name)+"/preview?"+url.Values{"node_id": {nodeID}}.Encode())
}

// StartComposeMove starts the move; poll GetComposeMove for the outcome.
func (c *Client) StartComposeMove(ctx context.Context, name, nodeID string) (ComposeMove, error) {
	var out ComposeMove
	err := c.do(ctx, http.MethodPost, composeMovePath(name), map[string]string{"node_id": nodeID}, &out)
	return out, err
}

// CancelComposeMove stops a running move, which then reverts.
func (c *Client) CancelComposeMove(ctx context.Context, name string) (ComposeMove, error) {
	var out ComposeMove
	err := c.do(ctx, http.MethodDelete, composeMovePath(name), nil, &out)
	return out, err
}

// GetComposeMove returns the stack's latest move.
func (c *Client) GetComposeMove(ctx context.Context, name string) (ComposeMove, error) {
	return getJSON[ComposeMove](ctx, c, composeMovePath(name))
}
