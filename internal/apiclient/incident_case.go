package apiclient

import (
	"context"
	"encoding/json"
)

// GetIncidentCase calls GET /api/v1/incidents/{id}/case. The document is passed
// through as sent, so a saved case keeps fields this client does not know.
func (c *Client) GetIncidentCase(ctx context.Context, id string) (json.RawMessage, error) {
	// ref: bfa40e6d69cd
	return getJSON[json.RawMessage](ctx, c, incidentPath(id, "/case"))
}
