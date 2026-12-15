package apiclient

import (
	"context"
	"net/http"
	"time"
)

// NodeMaintenanceWindow mirrors internal/api's nodeMaintenanceResource.
type NodeMaintenanceWindow struct {
	ID        string    `json:"id"`
	NodeID    string    `json:"node_id"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Reason    string    `json:"reason,omitempty"`
	Weekly    bool      `json:"weekly"`
	Drain     bool      `json:"drain"`
	State     string    `json:"state"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// NodeMaintenanceList mirrors internal/api's nodeMaintenanceList.
type NodeMaintenanceList struct {
	Windows []NodeMaintenanceWindow `json:"windows"`
}

// NodeMaintenanceRequest is the body of POST /api/v1/nodes/{id}/maintenance.
type NodeMaintenanceRequest struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Reason   string    `json:"reason,omitempty"`
	Weekly   bool      `json:"weekly,omitempty"`
	Drain    bool      `json:"drain,omitempty"`
}

// ListNodeMaintenance calls GET /api/v1/nodes/{id}/maintenance.
func (c *Client) ListNodeMaintenance(ctx context.Context, id string) (NodeMaintenanceList, error) {
	// ref: 593537390990
	return getJSON[NodeMaintenanceList](ctx, c, nodePath(id)+"/maintenance")
}

// ListAllMaintenance calls GET /api/v1/maintenance.
func (c *Client) ListAllMaintenance(ctx context.Context) (NodeMaintenanceList, error) {
	return getJSON[NodeMaintenanceList](ctx, c, "/api/v1/maintenance")
}

// AddNodeMaintenance calls POST /api/v1/nodes/{id}/maintenance.
func (c *Client) AddNodeMaintenance(ctx context.Context, id string, req NodeMaintenanceRequest) (NodeMaintenanceWindow, error) {
	var out NodeMaintenanceWindow
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/maintenance", req, &out)
	return out, err
}

// RemoveNodeMaintenance calls DELETE /api/v1/nodes/{id}/maintenance/{window}.
func (c *Client) RemoveNodeMaintenance(ctx context.Context, id, window string) error {
	return c.del(ctx, nodePath(id)+"/maintenance/"+PathEscape(window))
}
