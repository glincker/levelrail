package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// ErrorFramePosition mirrors internal/api's errorFramePosition.
type ErrorFramePosition struct {
	Filename string `json:"filename,omitempty"`
	Function string `json:"function,omitempty"`
	Lineno   int    `json:"lineno,omitempty"`
	Colno    int    `json:"colno,omitempty"`
}

// ErrorFrame mirrors internal/api's errorFrameResource.
type ErrorFrame struct {
	Filename     string              `json:"filename,omitempty"`
	AbsPath      string              `json:"abs_path,omitempty"`
	Module       string              `json:"module,omitempty"`
	Function     string              `json:"function,omitempty"`
	Lineno       int                 `json:"lineno,omitempty"`
	Colno        int                 `json:"colno,omitempty"`
	InApp        *bool               `json:"in_app,omitempty"`
	SourceMapped bool                `json:"source_mapped,omitempty"`
	Generated    *ErrorFramePosition `json:"generated,omitempty"`
}

// ErrorException mirrors internal/api's errorExceptionResource. Frames are oldest first.
type ErrorException struct {
	Type   string       `json:"type,omitempty"`
	Value  string       `json:"value,omitempty"`
	Frames []ErrorFrame `json:"frames"`
}

// SourceMap mirrors internal/telemetry's SourceMap.
type SourceMap struct {
	Release    string `json:"release"`
	File       string `json:"file"`
	SizeBytes  int64  `json:"size_bytes"`
	UploadedNs int64  `json:"uploaded_ns"`
}

// SourceMapUpload mirrors internal/api's sourceMapUploadResource.
type SourceMapUpload struct {
	Release        string   `json:"release"`
	File           string   `json:"file"`
	SizeBytes      int      `json:"size_bytes"`
	PrunedReleases []string `json:"pruned_releases,omitempty"`
}

// SourceMapDelete mirrors internal/api's sourceMapDeleteResource.
type SourceMapDelete struct {
	Release string `json:"release"`
	Deleted int64  `json:"deleted"`
}

func sourceMapsPath(app string, q url.Values) string {
	// ref: d5af6b06edf5
	p := "/api/v1/apps/" + PathEscape(app) + "/sourcemaps"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return p
}

// ListSourceMaps calls GET /api/v1/apps/{name}/sourcemaps; release may be empty.
func (c *Client) ListSourceMaps(ctx context.Context, app, release string) ([]SourceMap, error) {
	q := url.Values{}
	if release != "" {
		q.Set("release", release)
	}
	out, err := getJSON[struct {
		SourceMaps []SourceMap `json:"sourcemaps"`
	}](ctx, c, sourceMapsPath(app, q))
	return out.SourceMaps, err
}

// UploadSourceMap calls PUT /api/v1/apps/{name}/sourcemaps with the map as the body.
func (c *Client) UploadSourceMap(ctx context.Context, app, release, file string, data []byte) (SourceMapUpload, error) {
	var out SourceMapUpload
	err := c.do(ctx, http.MethodPut, sourceMapsPath(app, url.Values{"release": {release}, "file": {file}}), json.RawMessage(data), &out)
	return out, err
}

// DeleteSourceMaps calls DELETE /api/v1/apps/{name}/sourcemaps for one release.
func (c *Client) DeleteSourceMaps(ctx context.Context, app, release string) (SourceMapDelete, error) {
	var out SourceMapDelete
	err := c.do(ctx, http.MethodDelete, sourceMapsPath(app, url.Values{"release": {release}}), nil, &out)
	return out, err
}
