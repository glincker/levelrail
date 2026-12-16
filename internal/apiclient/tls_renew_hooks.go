package apiclient

import (
	"context"
	"net/http"
	"time"
)

// TLSRenewWebhook is a webhook that receives cert.renewed.
type TLSRenewWebhook struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// TLSRenewPipeline is a pipeline with an on.cert_renewed trigger.
type TLSRenewPipeline struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Owner   string   `json:"owner"`
	Enabled bool     `json:"enabled"`
	Hosts   []string `json:"hosts"`
}

// TLSRenewHooks is everything that runs when a certificate renews.
type TLSRenewHooks struct {
	Webhooks  []TLSRenewWebhook  `json:"webhooks"`
	Pipelines []TLSRenewPipeline `json:"pipelines"`
}

// TLSRenewTest is the certificate a test event was sent for.
type TLSRenewTest struct {
	Host        string    `json:"host"`
	Source      string    `json:"source"`
	Fingerprint string    `json:"fingerprint"`
	NotAfter    time.Time `json:"not_after"`
}

// GetTLSRenewHooks lists the webhooks and pipelines listening for renewals.
func (c *Client) GetTLSRenewHooks(ctx context.Context) (TLSRenewHooks, error) {
	// ref: 0377c27ada32
	return getJSON[TLSRenewHooks](ctx, c, "/api/v1/tls/renewal-hooks")
}

// TestTLSRenewHook sends a test cert.renewed event for host.
func (c *Client) TestTLSRenewHook(ctx context.Context, host string) (TLSRenewTest, error) {
	var out TLSRenewTest
	err := c.do(ctx, http.MethodPost, "/api/v1/tls/renewal-hooks/test", map[string]string{"host": host}, &out)
	return out, err
}
