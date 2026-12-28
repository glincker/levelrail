package apiclient

import (
	"context"
	"net/http"
)

// DomainFirewallFix is the preview, or result, of opening 80 and 443 on the cloud firewall.
type DomainFirewallFix struct {
	Domain       string   `json:"domain"`
	Applied      bool     `json:"applied"`
	Status       string   `json:"status"`
	Provider     string   `json:"provider,omitempty"`
	ServerID     string   `json:"server_id,omitempty"`
	ServerName   string   `json:"server_name,omitempty"`
	FirewallID   string   `json:"firewall_id,omitempty"`
	FirewallName string   `json:"firewall_name,omitempty"`
	SharedWith   int      `json:"shared_with,omitempty"`
	Missing      []int    `json:"missing_ports"`
	Unread       []string `json:"unread,omitempty"`
}

func domainFirewallFixPath(domain string) string {
	// ref: 25027a000e10
	return "/api/v1/domains/" + PathEscape(domain) + "/firewall-fix"
}

// DomainFirewallPlan previews the missing 80 and 443 rules.
func (c *Client) DomainFirewallPlan(ctx context.Context, domain string) (DomainFirewallFix, error) {
	return getJSON[DomainFirewallFix](ctx, c, domainFirewallFixPath(domain))
}

// ApplyDomainFirewallFix adds the missing rules of the preview the user saw.
func (c *Client) ApplyDomainFirewallFix(ctx context.Context, domain string, seen DomainFirewallFix) (DomainFirewallFix, error) {
	var out DomainFirewallFix
	err := c.do(ctx, http.MethodPost, domainFirewallFixPath(domain), map[string]any{
		"confirm": domain, "firewall_id": seen.FirewallID, "missing_ports": seen.Missing, "shared_with": seen.SharedWith,
	}, &out)
	return out, err
}
