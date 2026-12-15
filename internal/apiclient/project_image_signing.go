package apiclient

import (
	"context"
	"net/http"
)

// ImageSigningKey is one trusted public key of a project.
type ImageSigningKey struct {
	Fingerprint string `json:"fingerprint"`
	PEM         string `json:"pem"`
}

// ImageSigning is a project's image signature policy.
type ImageSigning struct {
	ProjectID     string            `json:"project_id"`
	Mode          string            `json:"mode"`
	EffectiveMode string            `json:"effective_mode"`
	Keys          []ImageSigningKey `json:"keys"`
}

// PutImageSigningRequest replaces a project's policy.
type PutImageSigningRequest struct {
	Mode string   `json:"mode"`
	Keys []string `json:"keys"`
}

// ImageSigningVerify is the result of a dry signature check.
type ImageSigningVerify struct {
	Image          string `json:"image"`
	Digest         string `json:"digest"`
	Verified       bool   `json:"verified"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
	Reason         string `json:"reason,omitempty"`
	Detail         string `json:"detail,omitempty"`
}

// GetImageSigning calls GET /api/v1/projects/{id}/image-signing.
func (c *Client) GetImageSigning(ctx context.Context, id string) (ImageSigning, error) {
	// ref: 5df14a066736
	return getJSON[ImageSigning](ctx, c, projectPath(id)+"/image-signing")
}

// PutImageSigning calls PUT /api/v1/projects/{id}/image-signing.
func (c *Client) PutImageSigning(ctx context.Context, id string, req PutImageSigningRequest) (ImageSigning, error) {
	var out ImageSigning
	err := c.do(ctx, http.MethodPut, projectPath(id)+"/image-signing", req, &out)
	return out, err
}

// VerifyImageSigning calls POST /api/v1/projects/{id}/image-signing/verify.
func (c *Client) VerifyImageSigning(ctx context.Context, id, image string) (ImageSigningVerify, error) {
	var out ImageSigningVerify
	err := c.do(ctx, http.MethodPost, projectPath(id)+"/image-signing/verify", map[string]string{"image": image}, &out)
	return out, err
}
