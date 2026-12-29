package apiclient

import (
	"context"
	"io"
	"net/http"
	"net/url"
)

// DeviceConfigSource is a router or switch whose configuration is backed up.
type DeviceConfigSource struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Address       string `json:"address"`
	Username      string `json:"username"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	IntervalHours int    `json:"interval_hours"`
	Retain        int    `json:"retain"`
	LastRunAt     string `json:"last_run_at,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	LastChangeAt  string `json:"last_change_at,omitempty"`
	ChangeUnread  bool   `json:"change_unread"`
}

// DeviceConfigRequest creates or updates a source; Credential is write only.
type DeviceConfigRequest struct {
	Name          string `json:"name"`
	Kind          string `json:"kind,omitempty"`
	Address       string `json:"address"`
	Username      string `json:"username"`
	Credential    string `json:"credential,omitempty"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	IntervalHours *int   `json:"interval_hours,omitempty"`
	Retain        *int   `json:"retain,omitempty"`
}

// DeviceConfigVersion is one distinct export.
type DeviceConfigVersion struct {
	ID        string `json:"id"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
}

// DeviceConfigLine is one changed line.
type DeviceConfigLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

const deviceConfigsPath = "/api/v1/device-configs"

func deviceConfigPath(id string) string { return deviceConfigsPath + "/" + url.PathEscape(id) }

// ListDeviceConfigs lists the sources.
func (c *Client) ListDeviceConfigs(ctx context.Context) ([]DeviceConfigSource, error) {
	// ref: 4d6f77c19d7a
	return getJSON[[]DeviceConfigSource](ctx, c, deviceConfigsPath)
}

// CreateDeviceConfig adds a source.
func (c *Client) CreateDeviceConfig(ctx context.Context, req DeviceConfigRequest) (DeviceConfigSource, error) {
	var out DeviceConfigSource
	err := c.do(ctx, http.MethodPost, deviceConfigsPath, req, &out)
	return out, err
}

// DeleteDeviceConfig removes a source and its versions; confirm is its name.
func (c *Client) DeleteDeviceConfig(ctx context.Context, id, confirm string) error {
	return c.do(ctx, http.MethodDelete, deviceConfigPath(id), map[string]string{"confirm": confirm}, nil)
}

// RunDeviceConfig exports now and reports whether the configuration changed.
func (c *Client) RunDeviceConfig(ctx context.Context, id string) (bool, error) {
	var out struct {
		Changed bool `json:"changed"`
	}
	err := c.do(ctx, http.MethodPost, deviceConfigPath(id)+"/run", nil, &out)
	return out.Changed, err
}

// ListDeviceConfigVersions lists versions, newest first.
func (c *Client) ListDeviceConfigVersions(ctx context.Context, id string) ([]DeviceConfigVersion, error) {
	return getJSON[[]DeviceConfigVersion](ctx, c, deviceConfigPath(id)+"/versions")
}

// DownloadDeviceConfigVersionTo streams one export, which holds device passwords, into w.
func (c *Client) DownloadDeviceConfigVersionTo(ctx context.Context, id, version string, w io.Writer) (int64, error) {
	return c.downloadTo(ctx, deviceConfigPath(id)+"/versions/"+url.PathEscape(version), w)
}

// DiffDeviceConfig compares a version with the one before it.
func (c *Client) DiffDeviceConfig(ctx context.Context, id, version string) ([]DeviceConfigLine, error) {
	return getJSON[[]DeviceConfigLine](ctx, c, deviceConfigPath(id)+"/versions/"+url.PathEscape(version)+"/diff")
}
