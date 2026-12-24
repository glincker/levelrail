package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// DomainReach is how visitors reach one domain and why.
type DomainReach struct {
	Domain     string     `json:"domain"`
	Mode       string     `json:"mode"`
	Source     string     `json:"source"`
	Reason     string     `json:"reason"`
	Suggestion string     `json:"suggestion,omitempty"`
	DetectedAt *time.Time `json:"detected_at,omitempty"`
}

// DomainReachRequest sets the mode: auto, direct, tunnel, tailnet or dns01.
type DomainReachRequest struct {
	Mode    string `json:"mode"`
	DryRun  bool   `json:"dry_run,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
}

// DomainReachChange is the plan, and whether it was applied.
type DomainReachChange struct {
	Applied         bool        `json:"applied"`
	Plan            string      `json:"plan"`
	ConfirmRequired bool        `json:"confirm_required,omitempty"`
	Reach           DomainReach `json:"reach"`
}

func domainReachPath(domain string) string {
	// ref: 8730f7fb48bc
	return "/api/v1/domains/reach?domain=" + url.QueryEscape(domain)
}

// GetDomainReach calls GET /api/v1/domains/reach.
func (c *Client) GetDomainReach(ctx context.Context, domain string) (DomainReach, error) {
	return getJSON[DomainReach](ctx, c, domainReachPath(domain))
}

// SetDomainReach calls PUT /api/v1/domains/reach.
func (c *Client) SetDomainReach(ctx context.Context, domain string, req DomainReachRequest) (DomainReachChange, error) {
	var out DomainReachChange
	err := c.do(ctx, http.MethodPut, domainReachPath(domain), req, &out)
	return out, err
}

// ReachPortResult is the outside-check verdict for one public port.
type ReachPortResult struct {
	Port   int    `json:"port"`
	Result string `json:"result"`
}

// ReachCheck is the dial-back answer for the public web ports.
type ReachCheck struct {
	Configured bool              `json:"configured"`
	Ports      []ReachPortResult `json:"ports"`
	Error      string            `json:"error,omitempty"`
	CheckedAt  time.Time         `json:"checked_at"`
}

// ForwardingRow is one port forwarding rule to type into a router.
type ForwardingRow struct {
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	ExternalPort    int    `json:"external_port"`
	InternalAddress string `json:"internal_address,omitempty"`
	InternalPort    int    `json:"internal_port"`
}

// IngressForwarding is the set of router forwarding values.
type IngressForwarding struct {
	Rows          []ForwardingRow `json:"rows"`
	AddressSource string          `json:"address_source,omitempty"`
	DSM           bool            `json:"dsm,omitempty"`
}

// CheckIngressReach calls POST /api/v1/ingress/reach-check.
func (c *Client) CheckIngressReach(ctx context.Context) (ReachCheck, error) {
	var out ReachCheck
	err := c.do(ctx, http.MethodPost, "/api/v1/ingress/reach-check", nil, &out)
	return out, err
}

// GetIngressForwarding calls GET /api/v1/ingress/forwarding.
func (c *Client) GetIngressForwarding(ctx context.Context) (IngressForwarding, error) {
	return getJSON[IngressForwarding](ctx, c, "/api/v1/ingress/forwarding")
}
