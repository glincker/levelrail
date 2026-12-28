package apiclient

import (
	"context"
	"io"
	"net/http"
	"net/url"
)

// ImageUpload is the result of loading a docker save archive.
type ImageUpload struct {
	Refs     []string `json:"refs"`
	Node     string   `json:"node,omitempty"`
	Replaced []string `json:"replaced,omitempty"`
}

// UploadImage calls POST /api/v1/images/upload, streaming the archive.
func (c *Client) UploadImage(ctx context.Context, archive io.Reader, app string, overwrite bool) (ImageUpload, error) {
	// ref: 60a55ab68e21
	q := url.Values{}
	if app != "" {
		q.Set("app", app)
	}
	if overwrite {
		q.Set("overwrite", "true")
	}
	resp, err := c.streamRequest(ctx, http.MethodPost, "/api/v1/images/upload?"+q.Encode(), archive)
	if err != nil {
		return ImageUpload{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var out ImageUpload
	return out, decodeResponse(resp, &out)
}
