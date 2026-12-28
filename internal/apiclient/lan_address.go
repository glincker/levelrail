package apiclient

import (
	"context"
	"net/http"
)

// LANAddress is the server's private address at one point in time.
type LANAddress struct {
	IP     string `json:"ip"`
	Subnet string `json:"subnet"`
}

// LANAddressStep is one thing a move broke.
type LANAddressStep struct {
	ID    string `json:"id"`
	Fixed bool   `json:"fixed"`
	Count int    `json:"count,omitempty"`
}

// LANAddressReport says whether the address moved and what that broke.
type LANAddressReport struct {
	Current       LANAddress       `json:"current"`
	Seen          LANAddress       `json:"seen"`
	Moved         bool             `json:"moved"`
	SubnetChanged bool             `json:"subnet_changed"`
	Steps         []LANAddressStep `json:"steps"`
	Applied       bool             `json:"applied,omitempty"`
}

// GetLANAddress calls GET /api/v1/network/lan-address.
func (c *Client) GetLANAddress(ctx context.Context) (LANAddressReport, error) {
	// ref: 412001fffaea
	return getJSON[LANAddressReport](ctx, c, "/api/v1/network/lan-address")
}

// ApplyLANAddress calls POST /api/v1/network/lan-address/apply.
func (c *Client) ApplyLANAddress(ctx context.Context, to string) (LANAddressReport, error) {
	var out LANAddressReport
	err := c.do(ctx, http.MethodPost, "/api/v1/network/lan-address/apply", map[string]any{"confirm": true, "to": to}, &out)
	return out, err
}
