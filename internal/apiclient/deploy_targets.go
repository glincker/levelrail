package apiclient

import (
	"context"
)

// DeployTargetNode is one node a workload can be placed on.
type DeployTargetNode struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Status  string            `json:"status"`
	Health  string            `json:"health"`
	Region  string            `json:"region,omitempty"`
	Tags    map[string]string `json:"tags,omitempty"`
	IsLocal bool              `json:"is_local,omitempty"`
}

// DeployTargetGroup is a cloud account, the local server or unmanaged nodes.
type DeployTargetGroup struct {
	Kind      string             `json:"kind"`
	AccountID string             `json:"account_id,omitempty"`
	Provider  string             `json:"provider,omitempty"`
	Label     string             `json:"label"`
	Nodes     []DeployTargetNode `json:"nodes"`
}

// ListDeployTargets calls GET /api/v1/deploy-targets.
func (c *Client) ListDeployTargets(ctx context.Context) ([]DeployTargetGroup, error) {
	return getJSON[[]DeployTargetGroup](ctx, c, "/api/v1/deploy-targets")
}

// LocalNodeID names the control plane server when it has no node record.
const LocalNodeID = "local"

// WithLocalNode prepends the control plane server, which /nodes does not list.
// A token that cannot read deploy targets keeps the plain list.
func (c *Client) WithLocalNode(ctx context.Context, nodes []NodeResource) []NodeResource {
	for _, have := range nodes {
		if have.IsLocal {
			return nodes
		}
	}
	groups, err := c.ListDeployTargets(ctx)
	if err != nil {
		return nodes
	}
	for _, g := range groups {
		for _, n := range g.Nodes {
			if !n.IsLocal && g.Kind != "local" {
				continue
			}
			for _, have := range nodes {
				if n.ID != "" && have.ID == n.ID {
					return nodes
				}
			}
			id := n.ID
			if id == "" {
				id = LocalNodeID
			}
			local := NodeResource{IsLocal: true, ID: id, Name: n.Name + " (local)", Address: "this server", Status: n.Status, Schedulable: n.Health != "cordoned", Region: n.Region}
			return append([]NodeResource{local}, nodes...)
		}
	}
	return nodes
}
