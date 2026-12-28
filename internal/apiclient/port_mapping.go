package apiclient

import (
	"context"
	"net/http"
	"time"
)

const portMappingPath = "/api/v1/network/port-mapping"

// PortMapping is the router forwarding state.
type PortMapping struct {
	Enabled   bool      `json:"enabled"`
	Method    string    `json:"method,omitempty"`
	Ports     []int     `json:"ports,omitempty"`
	RenewedAt time.Time `json:"renewed_at,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	// Removing means the router has not confirmed a removal yet.
	Removing   bool   `json:"removing,omitempty"`
	InternalIP string `json:"internal_ip"`
	Gateway    string `json:"gateway"`
	Wanted     []int  `json:"wanted"`
	Found      string `json:"found,omitempty"`
	Applied    bool   `json:"applied"`
}

// GetPortMapping calls GET /api/v1/network/port-mapping.
func (c *Client) GetPortMapping(ctx context.Context) (PortMapping, error) {
	// ref: 2b777488e86a
	return getJSON[PortMapping](ctx, c, portMappingPath)
}

// SetPortMapping previews, or with confirm asks the router to forward the ports.
func (c *Client) SetPortMapping(ctx context.Context, confirm bool) (PortMapping, error) {
	var out PortMapping
	err := c.do(ctx, http.MethodPost, portMappingPath, map[string]bool{"confirm": confirm}, &out)
	return out, err
}

// DeletePortMapping removes the forwards.
func (c *Client) DeletePortMapping(ctx context.Context) (PortMapping, error) {
	var out PortMapping
	err := c.do(ctx, http.MethodDelete, portMappingPath, nil, &out)
	return out, err
}
