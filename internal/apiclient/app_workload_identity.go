package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// WorkloadIdentityTrust is one provider's trust setup snippet.
type WorkloadIdentityTrust struct {
	Provider string `json:"provider"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// AppWorkloadIdentity matches internal/api's workloadIdentityResource.
type AppWorkloadIdentity struct {
	App        string                  `json:"app"`
	Enabled    bool                    `json:"enabled"`
	Audiences  []string                `json:"audiences"`
	TTLSeconds int                     `json:"ttl_seconds"`
	Configured bool                    `json:"configured"`
	IssuerURL  string                  `json:"issuer_url,omitempty"`
	JWKSURL    string                  `json:"jwks_url,omitempty"`
	Subject    string                  `json:"subject"`
	MountPath  string                  `json:"mount_path,omitempty"`
	Trust      []WorkloadIdentityTrust `json:"trust"`
}

// AppWorkloadIdentityUpdate holds the fields to change; nil ones stay as they are.
type AppWorkloadIdentityUpdate struct {
	Enabled    *bool     `json:"enabled,omitempty"`
	Audiences  *[]string `json:"audiences,omitempty"`
	TTLSeconds *int      `json:"ttl_seconds,omitempty"`
}

func workloadIdentityPath(name string) string {
	// ref: b0438b1ae32b
	// ref: d2c85e17ab40
	return "/api/v1/apps/" + url.PathEscape(name) + "/identity"
}

// GetAppWorkloadIdentity reads the app's identity setting and trust snippets.
func (c *Client) GetAppWorkloadIdentity(ctx context.Context, name string) (AppWorkloadIdentity, error) {
	return getJSON[AppWorkloadIdentity](ctx, c, workloadIdentityPath(name))
}

// SetAppWorkloadIdentity changes the identity setting.
func (c *Client) SetAppWorkloadIdentity(ctx context.Context, name string, u AppWorkloadIdentityUpdate) (AppWorkloadIdentity, error) {
	var out AppWorkloadIdentity
	err := c.do(ctx, http.MethodPut, workloadIdentityPath(name), u, &out)
	return out, err
}
