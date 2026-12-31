package apiclient

import (
	"context"
	"net/http"
)

// ChangeDetail is one deploy or alert event on the change stream. Status is the HTTP status of the action.
type ChangeDetail struct {
	Type       string `json:"type"`
	ResourceID string `json:"resource_id"`
	Status     int    `json:"status"`
}

// ChangeMessage is one message of GET /api/v1/events/changes.
type ChangeMessage struct {
	Topics []string       `json:"topics"`
	Events []ChangeDetail `json:"events,omitempty"`
}

// StreamChanges calls GET /api/v1/events/changes and invokes onMsg for each
// message until onMsg errors, the server closes or ctx is canceled. The server
// only sends events for apps the token may read.
func (c *Client) StreamChanges(ctx context.Context, onMsg func(ChangeMessage) error) error {
	return streamSSE(ctx, c, http.MethodGet, "/api/v1/events/changes", nil, onMsg)
}
