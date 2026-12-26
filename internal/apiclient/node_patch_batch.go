package apiclient

import (
	"context"
	"net/http"
	"time"
)

const nodePatchBatchPath = "/api/v1/nodes/patch-batch"

// NodePatchBatchServer is one server inside a multi server update.
type NodePatchBatchServer struct {
	NodeID         string   `json:"node_id"`
	Name           string   `json:"name"`
	Status         string   `json:"status"`
	Packages       int      `json:"packages"`
	RunID          string   `json:"run_id,omitempty"`
	Error          string   `json:"error,omitempty"`
	RebootRequired bool     `json:"reboot_required"`
	AlreadyDown    []string `json:"already_down,omitempty"`
	Phase          string   `json:"phase,omitempty"`
}

// NodePatchBatch is the running or last multi server update.
type NodePatchBatch struct {
	ID            string                 `json:"id"`
	Actor         string                 `json:"actor"`
	Status        string                 `json:"status"`
	Error         string                 `json:"error,omitempty"`
	StopRequested bool                   `json:"stop_requested,omitempty"`
	Servers       []NodePatchBatchServer `json:"servers"`
	StartedAt     time.Time              `json:"started_at"`
	FinishedAt    *time.Time             `json:"finished_at,omitempty"`
}

// NodePatchBatchTarget is a server and the preview it was shown.
type NodePatchBatchTarget struct {
	NodeID    string `json:"node_id"`
	PreviewID string `json:"preview_id"`
}

type nodePatchBatchResponse struct {
	Batch *NodePatchBatch `json:"batch"`
}

// GetNodePatchBatch calls GET /api/v1/nodes/patch-batch; nil means none has run.
func (c *Client) GetNodePatchBatch(ctx context.Context) (*NodePatchBatch, error) {
	// ref: 58b2db5abad6
	out, err := getJSON[nodePatchBatchResponse](ctx, c, nodePatchBatchPath)
	return out.Batch, err
}

// StartNodePatchBatch calls POST /api/v1/nodes/patch-batch.
func (c *Client) StartNodePatchBatch(ctx context.Context, servers []NodePatchBatchTarget) (*NodePatchBatch, error) {
	var out nodePatchBatchResponse
	body := map[string]any{"servers": servers, "confirm": true}
	err := c.do(ctx, http.MethodPost, nodePatchBatchPath, body, &out)
	return out.Batch, err
}

// StopNodePatchBatch calls POST /api/v1/nodes/patch-batch/stop.
func (c *Client) StopNodePatchBatch(ctx context.Context) (*NodePatchBatch, error) {
	var out nodePatchBatchResponse
	err := c.do(ctx, http.MethodPost, nodePatchBatchPath+"/stop", nil, &out)
	return out.Batch, err
}
