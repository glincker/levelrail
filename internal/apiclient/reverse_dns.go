package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/cloudconn"
)

// ReverseDNS is the reverse record state per public address.
type ReverseDNS struct {
	Name      string                 `json:"name"`
	Addresses []cloudconn.ReverseDNS `json:"addresses"`
}

// GetReverseDNS compares reverse records with name.
func (c *Client) GetReverseDNS(ctx context.Context, name string) (ReverseDNS, error) {
	// ref: 2db30b7e5722
	return getJSON[ReverseDNS](ctx, c, "/api/v1/reverse-dns?name="+url.QueryEscape(name))
}

// SetReverseDNS sets the reverse record of ip to name.
func (c *Client) SetReverseDNS(ctx context.Context, ip, name string) (ReverseDNS, error) {
	var out ReverseDNS
	err := c.do(ctx, http.MethodPost, "/api/v1/reverse-dns", map[string]string{"ip": ip, "name": name, "confirm": ip}, &out)
	return out, err
}
