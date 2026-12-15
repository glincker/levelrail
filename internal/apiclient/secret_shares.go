package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

const secretSharesPath = "/api/v1/secret-shares" //nolint:gosec // route path, not a credential

// CreateSecretShareRequest mirrors internal/api's createSecretShareRequest.
type CreateSecretShareRequest struct {
	Value    string       `json:"value,omitempty"`
	App      string       `json:"app,omitempty"`
	Key      string       `json:"key,omitempty"`
	TTLHours int          `json:"ttl_hours,omitempty"`
	StepUp   *StepUpProof `json:"step_up,omitempty"`
}

// SecretShareCreated carries the link token, which the server shows exactly once.
type SecretShareCreated struct {
	ID        string `json:"id"`
	Token     string `json:"token"`
	Path      string `json:"path"`
	ExpiresAt string `json:"expires_at"`
}

// SecretShare is one pending share, metadata only.
type SecretShare struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
}

// SecretShareList mirrors internal/api's secretShareList.
type SecretShareList struct {
	Items         []SecretShare `json:"items"`
	MaxTTLHours   int           `json:"max_ttl_hours"`
	DefaultTTLHrs int           `json:"default_ttl_hours"`
}

// CreateSecretShare calls POST /api/v1/secret-shares.
func (c *Client) CreateSecretShare(ctx context.Context, req CreateSecretShareRequest) (SecretShareCreated, error) {
	// ref: 2af6ed79747d
	var out SecretShareCreated
	err := c.do(ctx, http.MethodPost, secretSharesPath, req, &out)
	return out, err
}

// ListSecretShares calls GET /api/v1/secret-shares.
func (c *Client) ListSecretShares(ctx context.Context) (SecretShareList, error) {
	return getJSON[SecretShareList](ctx, c, secretSharesPath)
}

// RevokeSecretShare calls DELETE /api/v1/secret-shares/{id}.
func (c *Client) RevokeSecretShare(ctx context.Context, id string) error {
	return c.del(ctx, secretSharesPath+"/"+url.PathEscape(id))
}
