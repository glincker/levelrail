package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// ReverseDNS is the reverse record state per public address.
type ReverseDNS struct {
	Name      string              `json:"name"`
	Addresses []ReverseDNSAddress `json:"addresses"`
}

// ReverseDNSAddress mirrors internal/cloudconn's ReverseDNS.
type ReverseDNSAddress struct {
	IP      string `json:"ip"`
	Current string `json:"current,omitempty"`
	// Provider and ServerID are set when Levelrail can change the record itself.
	Provider   string `json:"provider,omitempty"`
	ServerID   string `json:"server_id,omitempty"`
	ServerName string `json:"server_name,omitempty"`
	ForwardOK  bool   `json:"forward_ok"`
	Matches    bool   `json:"matches"`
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
