package apiclient

import "context"

// InternalCA mirrors internal/api's internalCAResponse.
type InternalCA struct {
	PEM         string   `json:"pem"`
	Fingerprint string   `json:"fingerprint_sha256"`
	Subject     string   `json:"subject"`
	NotAfter    string   `json:"not_after"`
	Hosts       []string `json:"hosts"`
}

// GetInternalCA fetches the root certificate of the built-in authority for internal names.
func (c *Client) GetInternalCA(ctx context.Context) (InternalCA, error) {
	// ref: 246bf8682d71
	return getJSON[InternalCA](ctx, c, "/api/v1/tls/internal-ca")
}
