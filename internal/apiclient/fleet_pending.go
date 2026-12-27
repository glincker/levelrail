package apiclient

import "context"

// FleetPendingApp is one app waiting for a restart. SkipReason says why apply-all leaves it alone.
type FleetPendingApp struct {
	Name       string          `json:"name"`
	Changes    []PendingChange `json:"changes"`
	SkipReason string          `json:"skip_reason,omitempty"`
}

// FleetPendingChanges mirrors internal/api's fleetPendingResponse.
type FleetPendingChanges struct {
	Apps []FleetPendingApp `json:"apps"`
}

// ListFleetPendingChanges calls GET /api/v1/pending-changes.
func (c *Client) ListFleetPendingChanges(ctx context.Context) (FleetPendingChanges, error) {
	// ref: f934fd76f1fa
	return getJSON[FleetPendingChanges](ctx, c, "/api/v1/pending-changes")
}
