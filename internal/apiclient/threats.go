package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// Threat is one suspicious process.
type Threat struct {
	PID         int      `json:"pid"`
	Name        string   `json:"name"`
	Path        string   `json:"path,omitempty"`
	CPUPercent  float64  `json:"cpu_percent"`
	Reasons     []string `json:"reasons"`
	ContainerID string   `json:"container_id,omitempty"`
	Container   string   `json:"container,omitempty"`
}

// Threats matches internal/api's threatsResource.
type Threats struct {
	Supported bool     `json:"supported"`
	Threats   []Threat `json:"threats"`
}

func threatsPath(nodeID string) string {
	// ref: 046134ce4d38
	return "/api/v1/nodes/" + url.PathEscape(nodeID) + "/threats"
}

// ListNodeThreats reads the processes that look hijacked.
func (c *Client) ListNodeThreats(ctx context.Context, nodeID string) (Threats, error) {
	return getJSON[Threats](ctx, c, threatsPath(nodeID))
}

// ActOnNodeThreat stops or isolates a flagged container.
func (c *Client) ActOnNodeThreat(ctx context.Context, nodeID, containerID, action string) error {
	return c.do(ctx, http.MethodPost, threatsPath(nodeID)+"/actions", map[string]string{"container_id": containerID, "action": action}, nil)
}
