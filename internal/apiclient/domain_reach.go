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
