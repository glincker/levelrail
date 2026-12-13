package apiclient

import (
	"context"
	"net/http"
)

// NodeCapacityReservation mirrors internal/store's NodeCapacityReservation.
type NodeCapacityReservation struct {
	NodeID      string `json:"node_id"`
	Purpose     string `json:"purpose"`
	CPUMilli    int64  `json:"cpu_milli"`
	MemoryBytes int64  `json:"memory_bytes"`
	UpdatedBy   string `json:"updated_by,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// NodeReservations mirrors internal/api's nodeReservationsResponse.
type NodeReservations struct {
	NodeID       string                    `json:"node_id"`
	Reservations []NodeCapacityReservation `json:"reservations"`
	CPUMilli     int64                     `json:"cpu_milli_reserved"`
	MemoryBytes  int64                     `json:"memory_bytes_reserved"`
	MaxPercent   int                       `json:"max_percent"`
}

// ListNodeReservations calls GET /api/v1/nodes/{id}/reservations.
func (c *Client) ListNodeReservations(ctx context.Context, id string) (NodeReservations, error) {
	// ref: b19329f7808f
	return getJSON[NodeReservations](ctx, c, nodePath(id)+"/reservations")
}

// SetNodeReservation calls PUT /api/v1/nodes/{id}/reservations/{purpose}.
func (c *Client) SetNodeReservation(ctx context.Context, id, purpose string, cpuMilli, memoryBytes int64) (NodeReservations, error) {
	var out NodeReservations
	body := struct {
		CPUMilli    int64 `json:"cpu_milli"`
		MemoryBytes int64 `json:"memory_bytes"`
	}{cpuMilli, memoryBytes}
	err := c.do(ctx, http.MethodPut, nodePath(id)+"/reservations/"+PathEscape(purpose), body, &out)
	return out, err
}

// ClearNodeReservation calls DELETE /api/v1/nodes/{id}/reservations/{purpose}.
func (c *Client) ClearNodeReservation(ctx context.Context, id, purpose string) error {
	return c.do(ctx, http.MethodDelete, nodePath(id)+"/reservations/"+PathEscape(purpose), nil, nil)
}
