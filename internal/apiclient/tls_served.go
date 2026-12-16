package apiclient

import (
	"context"
	"net/http"
	"time"
)

// TLSServedHost mirrors internal/api's tlsServedHost.
type TLSServedHost struct {
	Host        string    `json:"host"`
	Expected    string    `json:"expected"`
	CertName    string    `json:"cert_name,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Issuer      string    `json:"issuer,omitempty"`
	NotAfter    time.Time `json:"not_after,omitzero"`
	SANs        []string  `json:"sans,omitempty"`
	Status      string    `json:"status"`
	Detail      string    `json:"detail,omitempty"`
}

// TLSServed is the last served certificate check.
type TLSServed struct {
	CheckedAt       *time.Time      `json:"checked_at,omitempty"`
	IntervalMinutes int             `json:"interval_minutes"`
	Skipped         int             `json:"skipped"`
	Hosts           []TLSServedHost `json:"hosts"`
}

// GetTLSServed fetches what every routed host served at the last check.
func (c *Client) GetTLSServed(ctx context.Context) (TLSServed, error) {
	// ref: 44789ecaf529
	return getJSON[TLSServed](ctx, c, "/api/v1/tls/served")
}

// CheckTLSServed runs the served certificate check now.
func (c *Client) CheckTLSServed(ctx context.Context) (TLSServed, error) {
	var out TLSServed
	err := c.do(ctx, http.MethodPost, "/api/v1/tls/served/check", nil, &out)
	return out, err
}
