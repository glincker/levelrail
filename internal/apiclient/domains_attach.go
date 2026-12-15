package apiclient

import (
	"context"
	"net/http"
)

// DomainAttachRequest is the body of POST /api/v1/domains/attach.
type DomainAttachRequest struct {
	AppID        string `json:"app_id"`
	Hostname     string `json:"hostname"`
	Target       string `json:"target,omitempty"`
	CustomTarget string `json:"custom_target,omitempty"`
	TunnelID     string `json:"tunnel_id,omitempty"`
	Proxied      *bool  `json:"proxied,omitempty"`
	DryRun       bool   `json:"dry_run,omitempty"`
}

// DomainDetachRequest is the body of POST /api/v1/domains/detach.
type DomainDetachRequest struct {
	AppID     string `json:"app_id"`
	Hostname  string `json:"hostname"`
	RemoveDNS bool   `json:"remove_dns,omitempty"`
	Force     bool   `json:"force,omitempty"`
	DryRun    bool   `json:"dry_run,omitempty"`
}

// DomainStepsResult is the common shape of an attach or detach answer.
type DomainStepsResult map[string]any

// AttachDomain calls POST /api/v1/domains/attach.
func (c *Client) AttachDomain(ctx context.Context, req DomainAttachRequest) (DomainStepsResult, error) {
	// ref: 39a71fb94cae
	var out DomainStepsResult
	err := c.do(ctx, http.MethodPost, "/api/v1/domains/attach", req, &out)
	return out, err
}

// DetachDomain calls POST /api/v1/domains/detach.
func (c *Client) DetachDomain(ctx context.Context, req DomainDetachRequest) (DomainStepsResult, error) {
	var out DomainStepsResult
	err := c.do(ctx, http.MethodPost, "/api/v1/domains/detach", req, &out)
	return out, err
}
