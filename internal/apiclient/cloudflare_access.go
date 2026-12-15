package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareAccessInclude is who a policy lets in.
type CloudflareAccessInclude struct {
	Emails       []string `json:"emails"`
	EmailDomains []string `json:"email_domains"`
	IDPIDs       []string `json:"idp_ids"`
	Everyone     bool     `json:"everyone"`
}

// CloudflareAccessPolicy is one policy of an Access application.
type CloudflareAccessPolicy struct {
	ID       string                  `json:"id"`
	Name     string                  `json:"name"`
	Decision string                  `json:"decision"`
	Include  CloudflareAccessInclude `json:"include"`
}

// CloudflareAccessApp is one Access application with the Levelrail app that serves its domain, if any.
type CloudflareAccessApp struct {
	ID               string                   `json:"id"`
	Name             string                   `json:"name"`
	Domain           string                   `json:"domain"`
	Type             string                   `json:"type"`
	SessionDuration  string                   `json:"session_duration"`
	LevelrailManaged bool                     `json:"levelrail_managed"`
	Policies         []CloudflareAccessPolicy `json:"policies"`
	App              *struct {
		Name   string `json:"name"`
		Domain string `json:"domain"`
	} `json:"app"`
}

// CloudflareAccessList is GET /api/v1/cloudflare/access/apps.
type CloudflareAccessList struct {
	TeamDomain *string               `json:"team_domain"`
	Apps       []CloudflareAccessApp `json:"apps"`
	IDPs       []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"idps"`
	Sources map[string]string `json:"sources"`
}

// CloudflareAccessRule names who may sign in; everyone is refused by the server.
type CloudflareAccessRule struct {
	Emails       []string `json:"emails"`
	EmailDomains []string `json:"email_domains"`
	IDPIDs       []string `json:"idp_ids"`
}

// CloudflareAccessCreateRequest is the body of POST /api/v1/cloudflare/access/apps.
type CloudflareAccessCreateRequest struct {
	Domain          string               `json:"domain"`
	Name            string               `json:"name,omitempty"`
	SessionDuration string               `json:"session_duration,omitempty"`
	Rule            CloudflareAccessRule `json:"rule"`
	DryRun          bool                 `json:"dry_run,omitempty"`
}

// CloudflareAccessPatchRequest is the body of PATCH /api/v1/cloudflare/access/apps/{id}.
type CloudflareAccessPatchRequest struct {
	Name            *string               `json:"name,omitempty"`
	SessionDuration *string               `json:"session_duration,omitempty"`
	Rule            *CloudflareAccessRule `json:"rule,omitempty"`
	Force           bool                  `json:"force,omitempty"`
	DryRun          bool                  `json:"dry_run,omitempty"`
}

// ListCloudflareAccessApps calls GET /api/v1/cloudflare/access/apps.
func (c *Client) ListCloudflareAccessApps(ctx context.Context) (CloudflareAccessList, error) {
	// ref: 5168b2d5d531
	return getJSON[CloudflareAccessList](ctx, c, "/api/v1/cloudflare/access/apps")
}

// CreateCloudflareAccessApp calls POST /api/v1/cloudflare/access/apps.
func (c *Client) CreateCloudflareAccessApp(ctx context.Context, req CloudflareAccessCreateRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/access/apps", req, &out)
	return out, err
}

// UpdateCloudflareAccessApp calls PATCH /api/v1/cloudflare/access/apps/{id}.
func (c *Client) UpdateCloudflareAccessApp(ctx context.Context, id string, req CloudflareAccessPatchRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPatch, "/api/v1/cloudflare/access/apps/"+url.PathEscape(id), req, &out)
	return out, err
}

// DeleteCloudflareAccessApp calls DELETE /api/v1/cloudflare/access/apps/{id}.
func (c *Client) DeleteCloudflareAccessApp(ctx context.Context, id string, force, dryRun bool) (map[string]any, error) {
	v := url.Values{}
	if force {
		v.Set("force", "true")
	}
	if dryRun {
		v.Set("dry_run", "true")
	}
	p := "/api/v1/cloudflare/access/apps/" + url.PathEscape(id)
	if len(v) > 0 {
		p += "?" + v.Encode()
	}
	var out map[string]any
	err := c.do(ctx, http.MethodDelete, p, nil, &out)
	return out, err
}
