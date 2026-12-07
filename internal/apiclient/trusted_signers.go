package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// TrustedSigner mirrors one row of GET /api/v1/deploy-policies/signers.
type TrustedSigner struct {
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Issuer      string `json:"issuer,omitempty"`
	Subject     string `json:"subject,omitempty"`
}

// TrustedSignerList is the signers list body.
type TrustedSignerList struct {
	Signers []TrustedSigner `json:"signers"`
}

// TrustedSignerAdd adds a key (PublicKeyPEM) or a keyless identity (Issuer and Subject).
type TrustedSignerAdd struct {
	PublicKeyPEM string `json:"public_key_pem,omitempty"`
	Issuer       string `json:"issuer,omitempty"`
	Subject      string `json:"subject,omitempty"`
}

// TrustedSignerTest is the verdict for one image.
type TrustedSignerTest struct {
	Image   string `json:"image"`
	Verdict string `json:"verdict"`
	Signer  string `json:"signer,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Digest  string `json:"digest,omitempty"`
}

// ListTrustedSigners calls GET /api/v1/deploy-policies/signers.
func (c *Client) ListTrustedSigners(ctx context.Context) (TrustedSignerList, error) {
	// ref: 893f304e8855
	return getJSON[TrustedSignerList](ctx, c, "/api/v1/deploy-policies/signers")
}

// AddTrustedSigner calls POST /api/v1/deploy-policies/signers.
func (c *Client) AddTrustedSigner(ctx context.Context, req TrustedSignerAdd) (TrustedSignerList, error) {
	var out TrustedSignerList
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-policies/signers", req, &out)
	return out, err
}

// RemoveTrustedSigner calls DELETE /api/v1/deploy-policies/signers?label=.
func (c *Client) RemoveTrustedSigner(ctx context.Context, label string) error {
	return c.del(ctx, "/api/v1/deploy-policies/signers?label="+url.QueryEscape(label))
}

// TestTrustedSigners calls POST /api/v1/deploy-policies/signers/test.
func (c *Client) TestTrustedSigners(ctx context.Context, image string) (TrustedSignerTest, error) {
	var out TrustedSignerTest
	body := struct {
		Image string `json:"image"`
	}{image}
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-policies/signers/test", body, &out)
	return out, err
}
