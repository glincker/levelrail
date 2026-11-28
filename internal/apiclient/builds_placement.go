package apiclient

import (
	"context"
	"net/http"
)

// BuildPlacementNode is one node in the build placement view.
type BuildPlacementNode struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	Arch       string `json:"arch"`
	SlotsUsed  int    `json:"slots_used"`
	SlotsTotal int    `json:"slots_total"`
	Position   int    `json:"position"`
	Listed     bool   `json:"listed"`
	Default    bool   `json:"default"`
}

// BuildPlacement is the GET and PUT /api/v1/builds/placement body.
type BuildPlacement struct {
	Order              []string             `json:"order"`
	DefaultNode        string               `json:"default_node"`
	ControlPlanePolicy string               `json:"control_plane_policy"`
	Nodes              []BuildPlacementNode `json:"nodes"`
}

// SetBuildPlacementRequest is the PUT /api/v1/builds/placement request.
type SetBuildPlacementRequest struct {
	Order              []string `json:"order"`
	DefaultNode        string   `json:"default_node"`
	ControlPlanePolicy string   `json:"control_plane_policy"`
}

// GetBuildPlacement calls GET /api/v1/builds/placement.
func (c *Client) GetBuildPlacement(ctx context.Context) (BuildPlacement, error) {
	return getJSON[BuildPlacement](ctx, c, "/api/v1/builds/placement")
}

// SetBuildPlacement calls PUT /api/v1/builds/placement.
func (c *Client) SetBuildPlacement(ctx context.Context, req SetBuildPlacementRequest) (BuildPlacement, error) {
	var out BuildPlacement
	err := c.do(ctx, http.MethodPut, "/api/v1/builds/placement", req, &out)
	return out, err
}
