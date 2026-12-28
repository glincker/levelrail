package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// NodeBaselineSection mirrors internal/api's nodeBaselineSectionResource.
type NodeBaselineSection struct {
	Section       string               `json:"section"`
	Readable      bool                 `json:"readable"`
	KeepsPrevious bool                 `json:"keeps_previous,omitempty"`
	Added         []string             `json:"added,omitempty"`
	Removed       []string             `json:"removed,omitempty"`
	Changed       []string             `json:"changed,omitempty"`
	Details       []NodeBaselineDetail `json:"details,omitempty"`
}

// NodeBaselineDetail mirrors internal/hostbaseline's ItemDetail.
type NodeBaselineDetail struct {
	Item           string `json:"item"`
	Old            string `json:"old,omitempty"`
	New            string `json:"new,omitempty"`
	OptionsChanged bool   `json:"options_changed,omitempty"`
}

// NodeBaseline mirrors internal/api's nodeBaselineResource.
type NodeBaseline struct {
	NodeID     string                `json:"node_id"`
	SnapshotAt time.Time             `json:"snapshot_at"`
	AcceptedAt *time.Time            `json:"accepted_at,omitempty"`
	AcceptedBy string                `json:"accepted_by,omitempty"`
	Revision   string                `json:"revision"`
	Pending    bool                  `json:"pending"`
	Sections   []NodeBaselineSection `json:"sections"`
}

// GetNodeBaseline returns a server's latest snapshot compared with the accepted one.
func (c *Client) GetNodeBaseline(ctx context.Context, nodeID string) (NodeBaseline, error) {
	// ref: 5440a1f3d243
	var out NodeBaseline
	err := c.do(ctx, http.MethodGet, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/baseline", nil, &out)
	return out, err
}

// AcceptNodeBaseline accepts the snapshot shown under this revision as the baseline.
func (c *Client) AcceptNodeBaseline(ctx context.Context, nodeID, revision string) (NodeBaseline, error) {
	var out NodeBaseline
	err := c.do(ctx, http.MethodPost, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/baseline/accept", map[string]string{"revision": revision}, &out)
	return out, err
}
