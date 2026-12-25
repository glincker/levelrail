package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// RetireCloudServer is the one cloud server the control plane created for a node.
type RetireCloudServer struct {
	ProvisionID string `json:"provision_id"`
	Provider    string `json:"provider"`
	Region      string `json:"region"`
	Name        string `json:"name"`
	ServerID    string `json:"server_id"`
	IPAddress   string `json:"ip_address"`
	Gone        bool   `json:"gone,omitempty"`
}

// RetireVolume is a volume that is on the server now.
type RetireVolume struct {
	Name      string `json:"name"`
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	MovedFrom string `json:"moved_from,omitempty"`
}

// NodeRetireCheck mirrors internal/api's nodeRetireCheck. With Unverified set, empty lists prove nothing.
type NodeRetireCheck struct {
	CloudServer  *RetireCloudServer `json:"cloud_server,omitempty"`
	CloudProblem string             `json:"cloud_problem,omitempty"`
	Replicas     []string           `json:"replicas"`
	Containers   []string           `json:"containers"`
	Volumes      []RetireVolume     `json:"volumes"`
	Moving       string             `json:"moving,omitempty"`
	Unverified   string             `json:"unverified,omitempty"`
}

// GetNodeRetirePlan is GetNodeDrainPlan plus what is on the server and which cloud server it is.
func (c *Client) GetNodeRetirePlan(ctx context.Context, id, targetNodeID string) (NodeDrainPlan, error) {
	// ref: 5318bf3328fd
	q := url.Values{"retire": {"true"}}
	if targetNodeID != "" {
		q.Set("target_node_id", targetNodeID)
	}
	return getJSON[NodeDrainPlan](ctx, c, nodePath(id)+"/drain-plan?"+q.Encode())
}

// RetireNodeProvision destroys a node's cloud server only if the control plane finds the node cordoned and
// empty, and the server is still serverID. Call it only when GetNodeRetirePlan returned Retire: an older
// server ignores these conditions.
func (c *Client) RetireNodeProvision(ctx context.Context, provisionID, nodeID, serverID string) (NodeProvisionResource, error) {
	q := url.Values{"retire_node": {nodeID}, "server_id": {serverID}}
	var out NodeProvisionResource
	err := c.do(ctx, http.MethodDelete, nodeProvisionsPath()+"/"+PathEscape(provisionID)+"?"+q.Encode(), nil, &out)
	return out, err
}
