package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// HostConfigSnapshot is one capture of server configuration files.
type HostConfigSnapshot struct {
	ID        string `json:"id"`
	Files     int    `json:"files"`
	CreatedAt string `json:"created_at"`
}

// HostConfigFile is one captured file.
type HostConfigFile struct {
	Path     string `json:"path"`
	Redacted bool   `json:"redacted"`
}

// HostConfigCapture is the result of a capture.
type HostConfigCapture struct {
	Snapshot HostConfigSnapshot `json:"snapshot"`
	Changed  bool               `json:"changed"`
}

// HostConfigPreview is what restoring one file would change.
type HostConfigPreview struct {
	Path     string             `json:"path"`
	Redacted bool               `json:"redacted"`
	Lines    []DeviceConfigLine `json:"lines"`
	// SafeLines is set for redacted files: snapshot lines that can be copied by hand.
	SafeLines []string `json:"safe_lines,omitempty"`
}

const hostConfigPath = "/api/v1/host-config/snapshots"

// ListHostConfigSnapshots lists captures, newest first.
func (c *Client) ListHostConfigSnapshots(ctx context.Context) ([]HostConfigSnapshot, error) {
	// ref: b3e7133bd02c
	return getJSON[[]HostConfigSnapshot](ctx, c, hostConfigPath)
}

// CaptureHostConfig captures now.
func (c *Client) CaptureHostConfig(ctx context.Context) (HostConfigCapture, error) {
	var out HostConfigCapture
	err := c.do(ctx, http.MethodPost, hostConfigPath, nil, &out)
	return out, err
}

// ListHostConfigFiles lists the files of a snapshot.
func (c *Client) ListHostConfigFiles(ctx context.Context, id string) ([]HostConfigFile, error) {
	return getJSON[[]HostConfigFile](ctx, c, hostConfigPath+"/"+url.PathEscape(id)+"/files")
}

// PreviewHostConfigRestore compares a captured file with the live one.
func (c *Client) PreviewHostConfigRestore(ctx context.Context, id, path string) (HostConfigPreview, error) {
	return getJSON[HostConfigPreview](ctx, c, hostConfigPath+"/"+url.PathEscape(id)+"/preview?"+url.Values{"path": {path}}.Encode())
}

// RestoreHostConfigFile writes a captured file back; confirm repeats the path.
func (c *Client) RestoreHostConfigFile(ctx context.Context, id, path, confirm string) error {
	return c.do(ctx, http.MethodPost, hostConfigPath+"/"+url.PathEscape(id)+"/restore", map[string]string{"path": path, "confirm": confirm}, nil)
}
