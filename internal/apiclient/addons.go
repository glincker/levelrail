package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
)

// InstalledAddon is one installed add-on from GET /api/v1/addons.
type InstalledAddon struct {
	Kind           string   `json:"kind"`
	ID             string   `json:"id"`
	Version        string   `json:"version"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	Previous       []string `json:"previous"`
}

// AvailableAddon is one signed index entry with its install state.
type AvailableAddon struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	Version          string `json:"version"`
	Publisher        string `json:"publisher"`
	Summary          string `json:"summary"`
	MinLevelrail     string `json:"min_levelrail"`
	PackSize         int64  `json:"pack_size"`
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installed_version,omitempty"`
	Revoked          bool   `json:"revoked"`
}

// AddonIndex is the cached, re-verified add-on index.
type AddonIndex struct {
	Loaded      bool             `json:"loaded"`
	Sequence    int64            `json:"sequence"`
	GeneratedAt string           `json:"generated_at"`
	Error       string           `json:"error,omitempty"`
	Addons      []AvailableAddon `json:"addons"`
}

// AddonRefreshResult is the reply of POST /api/v1/addons/refresh.
type AddonRefreshResult struct {
	Sequence    int64  `json:"sequence"`
	GeneratedAt string `json:"generated_at"`
	Addons      int    `json:"addons"`
	Swept       int    `json:"swept"`
}

// ListAddons calls GET /api/v1/addons.
func (c *Client) ListAddons(ctx context.Context) ([]InstalledAddon, error) {
	return getJSON[[]InstalledAddon](ctx, c, "/api/v1/addons")
}

// AddonsIndex calls GET /api/v1/addons/index.
func (c *Client) AddonsIndex(ctx context.Context) (AddonIndex, error) {
	return getJSON[AddonIndex](ctx, c, "/api/v1/addons/index")
}

// RefreshAddons calls POST /api/v1/addons/refresh.
func (c *Client) RefreshAddons(ctx context.Context) (AddonRefreshResult, error) {
	var out AddonRefreshResult
	err := c.do(ctx, http.MethodPost, "/api/v1/addons/refresh", nil, &out)
	return out, err
}

// InstallAddon calls POST /api/v1/addons/install.
func (c *Client) InstallAddon(ctx context.Context, id, version string) (InstalledAddon, error) {
	var out InstalledAddon
	err := c.do(ctx, http.MethodPost, "/api/v1/addons/install", map[string]string{"id": id, "version": version}, &out)
	return out, err
}

// InstallAddonFile calls POST /api/v1/addons/install-file with a signed pack container (JSON bytes).
func (c *Client) InstallAddonFile(ctx context.Context, pack []byte, allowDowngrade bool) (InstalledAddon, error) {
	var out InstalledAddon
	path := "/api/v1/addons/install-file"
	if allowDowngrade {
		path += "?allow_downgrade=true"
	}
	err := c.do(ctx, http.MethodPost, path, json.RawMessage(pack), &out)
	return out, err
}

// RemoveAddon calls DELETE /api/v1/addons/{id}.
func (c *Client) RemoveAddon(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/addons/"+PathEscape(id))
}

// RollbackAddon calls POST /api/v1/addons/{id}/rollback.
func (c *Client) RollbackAddon(ctx context.Context, id string) (InstalledAddon, error) {
	var out InstalledAddon
	err := c.do(ctx, http.MethodPost, "/api/v1/addons/"+PathEscape(id)+"/rollback", nil, &out)
	return out, err
}
