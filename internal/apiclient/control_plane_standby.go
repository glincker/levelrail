package apiclient

import (
	"context"
	"net/http"
)

const controlPlaneStandbyPath = "/api/v1/system/control-plane-standby"

// ControlPlaneStandby mirrors internal/cpbackup.StandbyStatus.
type ControlPlaneStandby struct {
	State             string `json:"state"`
	TargetID          string `json:"target_id"`
	IntervalSeconds   int    `json:"interval_seconds"`
	StaleAfterSeconds int    `json:"stale_after_seconds"`
	LastSyncAt        string `json:"last_sync_at,omitempty"`
	LastShipAt        string `json:"last_ship_at,omitempty"`
	SizeBytes         int64  `json:"size_bytes,omitempty"`
	ObjectKey         string `json:"object_key,omitempty"`
	Error             string `json:"error,omitempty"`
}

// ControlPlaneStandbyRequest changes only the fields that are set. An empty TargetID turns the copy off.
type ControlPlaneStandbyRequest struct {
	TargetID   *string `json:"target_id,omitempty"`
	Interval   *string `json:"interval,omitempty"`
	StaleAfter *string `json:"stale_after,omitempty"`
}

// GetControlPlaneStandby calls GET /api/v1/system/control-plane-standby.
func (c *Client) GetControlPlaneStandby(ctx context.Context) (ControlPlaneStandby, error) {
	// ref: fab75abe5d64
	return getJSON[ControlPlaneStandby](ctx, c, controlPlaneStandbyPath)
}

// SetControlPlaneStandby calls PUT /api/v1/system/control-plane-standby.
func (c *Client) SetControlPlaneStandby(ctx context.Context, req ControlPlaneStandbyRequest) (ControlPlaneStandby, error) {
	var out ControlPlaneStandby
	err := c.do(ctx, http.MethodPut, controlPlaneStandbyPath, req, &out)
	return out, err
}
