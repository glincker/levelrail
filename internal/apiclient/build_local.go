package apiclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// BuildPlan is GET /api/v1/apps/{name}/build-plan.
type BuildPlan struct {
	App       string `json:"app"`
	Platform  string `json:"platform"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
	MaxBytes  int    `json:"max_bytes"`
}

// GetBuildPlan says what an image built elsewhere for this app must target.
func (c *Client) GetBuildPlan(ctx context.Context, name string) (BuildPlan, error) {
	// ref: 158e84b07753
	return getJSON[BuildPlan](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/build-plan")
}

// LoadLocalImage streams a docker save tar and returns the name the server gave
// the image. It has no overall timeout: ctx bounds a slow upload.
func (c *Client) LoadLocalImage(ctx context.Context, name string, archive io.Reader) (string, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/local-image"
	req, err := c.newRequest(ctx, http.MethodPost, path, archive)
	if err != nil {
		return "", err
	}
	req.Header.Set(headerContentType, "application/gzip")
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := (&http.Client{Transport: c.hc.Transport}).Do(req) //nolint:gosec // the configured server
	if err != nil {
		return "", fmt.Errorf("request POST %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Image string `json:"image"`
	}
	if err := decodeResponse(resp, &out); err != nil {
		return "", err
	}
	return out.Image, nil
}
