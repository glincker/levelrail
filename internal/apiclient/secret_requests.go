package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CreateSecretRequestRequest mirrors internal/api's createSecretRequestRequest.
type CreateSecretRequestRequest struct {
	Fields   []string `json:"fields"`
	Note     string   `json:"note,omitempty"`
	TTLHours int      `json:"ttl_hours,omitempty"`
}

// SecretRequestCreated carries the link path, which the server shows exactly once.
type SecretRequestCreated struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	ExpiresAt string `json:"expires_at"`
}

// SecretRequest is one open request: names and dates, never a value or link.
type SecretRequest struct {
	ID          string   `json:"id"`
	Fields      []string `json:"fields"`
	Note        string   `json:"note,omitempty"`
	RequestedBy string   `json:"requested_by"`
	CreatedAt   string   `json:"created_at"`
	ExpiresAt   string   `json:"expires_at"`
}

// SecretRequestList mirrors internal/api's secretRequestList.
type SecretRequestList struct {
	Items       []SecretRequest `json:"items"`
	MaxTTLHours int             `json:"max_ttl_hours"`
}

func secretRequestsPath(app string) string {
	// ref: 6eb8dd3cd25e
	return "/api/v1/apps/" + url.PathEscape(app) + "/secret-requests"
}

// CreateSecretRequest asks for named secret values of an app.
func (c *Client) CreateSecretRequest(ctx context.Context, app string, req CreateSecretRequestRequest) (SecretRequestCreated, error) {
	var out SecretRequestCreated
	err := c.do(ctx, http.MethodPost, secretRequestsPath(app), req, &out)
	return out, err
}

// ListSecretRequests lists an app's open requests.
func (c *Client) ListSecretRequests(ctx context.Context, app string) (SecretRequestList, error) {
	return getJSON[SecretRequestList](ctx, c, secretRequestsPath(app))
}

// RevokeSecretRequest closes one request so its link stops working.
func (c *Client) RevokeSecretRequest(ctx context.Context, app, id string) error {
	return c.del(ctx, secretRequestsPath(app)+"/"+url.PathEscape(id))
}
