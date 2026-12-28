package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/redfish"
)

// NodeBMC is the management controller of a node.
type NodeBMC struct {
	Connected bool            `json:"connected"`
	URL       string          `json:"url,omitempty"`
	Status    *redfish.Status `json:"status,omitempty"`
}

func bmcPath(node string) string { return "/api/v1/nodes/" + url.PathEscape(node) + "/bmc" }

// GetNodeBMC reads power state, sensors and events.
func (c *Client) GetNodeBMC(ctx context.Context, node string) (NodeBMC, error) {
	// ref: 3b4bced6acaf
	return getJSON[NodeBMC](ctx, c, bmcPath(node))
}

// ConnectNodeBMC tests and stores a controller login.
func (c *Client) ConnectNodeBMC(ctx context.Context, node string, cfg redfish.Config) error {
	return c.do(ctx, http.MethodPut, bmcPath(node), cfg, nil)
}

// DisconnectNodeBMC forgets the controller.
func (c *Client) DisconnectNodeBMC(ctx context.Context, node string) error {
	return c.do(ctx, http.MethodDelete, bmcPath(node)+"/connection", nil, nil)
}

// PowerNodeBMC powers on or cycles; confirm must equal the node name.
func (c *Client) PowerNodeBMC(ctx context.Context, node, action, confirm string) error {
	return c.do(ctx, http.MethodPost, bmcPath(node)+"/power", map[string]string{"action": action, "confirm": confirm}, nil)
}
