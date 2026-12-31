package apiclient

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// DomainKeyGateResource mirrors internal/api's domainKeyGateResource.
type DomainKeyGateResource struct {
	Domain     string `json:"domain"`
	Enabled    bool   `json:"enabled"`
	HeaderName string `json:"header_name"`
	ActiveKeys int    `json:"active_keys"`
	Pending    bool   `json:"pending,omitempty"`
}

// SetDomainKeyGateRequest turns the key requirement on or off.
type SetDomainKeyGateRequest struct {
	Enabled    bool   `json:"enabled"`
	HeaderName string `json:"header_name,omitempty"`
	Confirm    bool   `json:"confirm,omitempty"`
}

// DomainAPIKeyResource is one key, without any key material.
type DomainAPIKeyResource struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	Status     string     `json:"status"`
	RPM        int        `json:"rpm"`
	DailyQuota int        `json:"daily_quota"`
	ReplacedBy string     `json:"replaced_by,omitempty"`
	CreatedBy  string     `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// CreatedDomainAPIKeyResource is a key plus its one-time plaintext.
type CreatedDomainAPIKeyResource struct {
	DomainAPIKeyResource
	APIKey string `json:"api_key"`
}

// CreateDomainAPIKeyRequest is the body of a key create.
type CreateDomainAPIKeyRequest struct {
	Name       string     `json:"name"`
	RPM        int        `json:"rpm,omitempty"`
	DailyQuota int        `json:"daily_quota,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// DomainAPIKeyUsage is one key's counts for one UTC day.
type DomainAPIKeyUsage struct {
	Day     string `json:"day"`
	Allowed int64  `json:"allowed"`
	Limited int64  `json:"limited"`
}

func domainAPIPath(name, domain, rest string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/" + rest
}

// GetDomainKeyGate reads whether a domain requires an API key.
func (c *Client) GetDomainKeyGate(ctx context.Context, name, domain string) (DomainKeyGateResource, error) {
	return getJSON[DomainKeyGateResource](ctx, c, domainAPIPath(name, domain, "key-gate"))
}

// SetDomainKeyGate turns the key requirement on or off.
func (c *Client) SetDomainKeyGate(ctx context.Context, name, domain string, req SetDomainKeyGateRequest) (DomainKeyGateResource, error) {
	var out DomainKeyGateResource
	err := c.do(ctx, http.MethodPut, domainAPIPath(name, domain, "key-gate"), req, &out)
	return out, err
}

// ListDomainAPIKeys lists a domain's keys.
func (c *Client) ListDomainAPIKeys(ctx context.Context, name, domain string) ([]DomainAPIKeyResource, error) {
	return getJSON[[]DomainAPIKeyResource](ctx, c, domainAPIPath(name, domain, "api-keys"))
}

// CreateDomainAPIKey creates a key and returns it once.
func (c *Client) CreateDomainAPIKey(ctx context.Context, name, domain string, req CreateDomainAPIKeyRequest) (CreatedDomainAPIKeyResource, error) {
	var out CreatedDomainAPIKeyResource
	err := c.do(ctx, http.MethodPost, domainAPIPath(name, domain, "api-keys"), req, &out)
	return out, err
}

// RevokeDomainAPIKey stops a key at once.
func (c *Client) RevokeDomainAPIKey(ctx context.Context, name, domain, id string) error {
	return c.do(ctx, http.MethodDelete, domainAPIPath(name, domain, "api-keys/"+PathEscape(id)), nil, nil)
}

// RotateDomainAPIKey issues a replacement; a nil graceHours uses the server default.
func (c *Client) RotateDomainAPIKey(ctx context.Context, name, domain, id string, graceHours *int) (CreatedDomainAPIKeyResource, error) {
	var out CreatedDomainAPIKeyResource
	body := struct {
		GraceHours *int `json:"grace_hours,omitempty"`
	}{graceHours}
	err := c.do(ctx, http.MethodPost, domainAPIPath(name, domain, "api-keys/"+PathEscape(id)+"/rotate"), body, &out)
	return out, err
}

// GetDomainAPIKeyUsage returns a key's daily counts.
func (c *Client) GetDomainAPIKeyUsage(ctx context.Context, name, domain, id string, days int) ([]DomainAPIKeyUsage, error) {
	return getJSON[[]DomainAPIKeyUsage](ctx, c, domainAPIPath(name, domain, "api-keys/"+PathEscape(id)+"/usage?days="+strconv.Itoa(days)))
}
