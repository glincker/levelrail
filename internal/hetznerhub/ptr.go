package hetznerhub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
)

// SetServerPTR sets the reverse DNS name of one server address.
func (c *Client) SetServerPTR(ctx context.Context, id, ip, name string) error {
	// ref: 0acfb1784ab9
	if !ValidID(id) {
		return ErrInvalidRequest
	}
	if _, err := netip.ParseAddr(ip); err != nil {
		return ErrInvalidRequest
	}
	raw, err := c.write(ctx, http.MethodPost, "/servers/"+id+"/actions/change_dns_ptr", map[string]any{"ip": ip, "dns_ptr": name})
	if err != nil {
		return err
	}
	var env struct {
		Action actionRow `json:"action"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
	}
	return nil
}

// SetServerPTR sets reverse DNS with the stored token.
func (s *Service) SetServerPTR(ctx context.Context, id, ip, name string) error {
	c, err := s.stored(ctx)
	if err != nil {
		return err
	}
	return c.SetServerPTR(ctx, id, ip, name)
}
