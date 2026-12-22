package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// ProjectNodeMoveItem is one database or app of a project and whether it can move.
type ProjectNodeMoveItem struct {
	Kind    string       `json:"kind"`
	Name    string       `json:"name"`
	Status  string       `json:"status"`
	Preview *MovePreview `json:"preview,omitempty"`
}

// ProjectNodeMovePlan mirrors internal/api's projectMovePlan.
type ProjectNodeMovePlan struct {
	ProjectID string                `json:"project_id"`
	NodeID    string                `json:"node_id"`
	Allowed   bool                  `json:"allowed"`
	Items     []ProjectNodeMoveItem `json:"items"`
}

// ProjectNodeMoveResult mirrors internal/api's projectMoveResult.
type ProjectNodeMoveResult struct {
	ProjectID string            `json:"project_id"`
	NodeID    string            `json:"node_id"`
	Move      *NodeMoveResource `json:"move,omitempty"`
	Remaining int               `json:"remaining"`
	Done      bool              `json:"done"`
}

// PreviewProjectNodeMove calls GET /api/v1/projects/{id}/move/preview, which changes nothing.
func (c *Client) PreviewProjectNodeMove(ctx context.Context, projectID, nodeID string) (ProjectNodeMovePlan, error) {
	// ref: cce6d41398d7
	return getJSON[ProjectNodeMovePlan](ctx, c, projectPath(projectID)+"/move/preview?"+url.Values{"node_id": {nodeID}}.Encode())
}

// StartProjectNodeMove calls POST /api/v1/projects/{id}/move, which starts the next move only.
// Call it again after that move succeeded, until Done.
func (c *Client) StartProjectNodeMove(ctx context.Context, projectID, nodeID string) (ProjectNodeMoveResult, error) {
	var out ProjectNodeMoveResult
	err := c.do(ctx, http.MethodPost, projectPath(projectID)+"/move", map[string]string{"node_id": nodeID}, &out)
	return out, err
}
