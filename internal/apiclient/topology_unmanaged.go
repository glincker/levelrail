package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// UnmanagedResources is the apps and databases that no stack owns.
type UnmanagedResources struct {
	Apps []struct {
		Name      string `json:"name"`
		App       string `json:"app,omitempty"`
		ProjectID string `json:"project_id,omitempty"`
	} `json:"apps"`
	Databases []struct {
		Name      string `json:"name"`
		Engine    string `json:"engine"`
		ProjectID string `json:"project_id,omitempty"`
	} `json:"databases"`
}

// ListUnmanaged calls GET /api/v1/iac/unmanaged.
func (c *Client) ListUnmanaged(ctx context.Context) (UnmanagedResources, error) {
	// ref: e541120f4bb8
	return getJSON[UnmanagedResources](ctx, c, "/api/v1/iac/unmanaged")
}

func topologyPath(projectID string) string {
	if projectID == "" {
		return "/api/v1/topology"
	}
	return "/api/v1/projects/" + PathEscape(projectID) + "/topology"
}

// GetTopology returns the install wide topology graph.
func (c *Client) GetTopology(ctx context.Context) (ProjectTopologyResource, error) {
	return getJSON[ProjectTopologyResource](ctx, c, topologyPath(""))
}

// RenderTopology returns the graph as mermaid or dot text; an empty
// projectID means the whole install.
func (c *Client) RenderTopology(ctx context.Context, projectID, format string) ([]byte, error) {
	return c.rawRequest(ctx, http.MethodGet, topologyPath(projectID)+"?format="+url.QueryEscape(format), nil)
}
