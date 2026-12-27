package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// ExternalAppContainer is one container of an external app and its live state.
type ExternalAppContainer struct {
	Name    string `json:"name"`
	Service string `json:"service,omitempty"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Health  string `json:"health,omitempty"`
	Ports   []struct {
		ContainerPort int    `json:"container_port"`
		HostPort      int    `json:"host_port"`
		Protocol      string `json:"protocol"`
	} `json:"ports"`
	// Update is only sent by GetExternalApp.
	Update *ExternalImageUpdate `json:"update,omitempty"`
}

// ExternalImageUpdate says whether the registry tag moved past the running image.
type ExternalImageUpdate struct {
	// Available is nil when it could not be told.
	Available    *bool  `json:"available"`
	LatestDigest string `json:"latest_digest,omitempty"`
	CheckedAt    string `json:"checked_at"`
}

// ExternalApp is a stack another tool runs, shown and controlled here but never owned.
type ExternalApp struct {
	Name           string                 `json:"name"`
	ComposeProject string                 `json:"compose_project,omitempty"`
	ProjectID      string                 `json:"project_id,omitempty"`
	Status         string                 `json:"status"`
	Running        int                    `json:"running"`
	Containers     []ExternalAppContainer `json:"containers"`
	ClaimedAt      string                 `json:"claimed_at"`
}

// ExternalAppLogs is the recent output of one container.
type ExternalAppLogs struct {
	Container string `json:"container"`
	Logs      string `json:"logs"`
}

func externalAppPath(name string) string {
	return "/api/v1/external-apps/" + url.PathEscape(name)
}

// ClaimExternalApp calls POST /api/v1/migration/adopt/in-place for one stack, by candidate ID, stack or container name.
func (c *Client) ClaimExternalApp(ctx context.Context, name string) (AdoptInPlace, error) {
	var out AdoptInPlace
	err := c.do(ctx, http.MethodPost, "/api/v1/migration/adopt/in-place", map[string]any{"apply": true, "name": name}, &out)
	return out, err
}

// ListExternalApps calls GET /api/v1/external-apps.
func (c *Client) ListExternalApps(ctx context.Context) ([]ExternalApp, error) {
	return getJSON[[]ExternalApp](ctx, c, "/api/v1/external-apps")
}

// GetExternalApp calls GET /api/v1/external-apps/{name}.
func (c *Client) GetExternalApp(ctx context.Context, name string) (ExternalApp, error) {
	return getJSON[ExternalApp](ctx, c, externalAppPath(name))
}

// ExternalAppLogs calls GET /api/v1/external-apps/{name}/logs; an empty container means the first one.
func (c *Client) ExternalAppLogs(ctx context.Context, name, container string, lines int) (ExternalAppLogs, error) {
	q := url.Values{}
	if container != "" {
		q.Set("container", container)
	}
	if lines > 0 {
		q.Set("lines", strconv.Itoa(lines))
	}
	return getJSON[ExternalAppLogs](ctx, c, externalAppPath(name)+"/logs?"+q.Encode())
}

// StartExternalApp calls POST /api/v1/external-apps/{name}/start.
func (c *Client) StartExternalApp(ctx context.Context, name string) (ExternalApp, error) {
	var out ExternalApp
	err := c.do(ctx, http.MethodPost, externalAppPath(name)+"/start", nil, &out)
	return out, err
}

// RestartExternalApp calls POST /api/v1/external-apps/{name}/restart.
func (c *Client) RestartExternalApp(ctx context.Context, name string) (ExternalApp, error) {
	var out ExternalApp
	err := c.do(ctx, http.MethodPost, externalAppPath(name)+"/restart", map[string]bool{"confirm": true}, &out)
	return out, err
}

// ExternalAppVolume is a named volume of an external app with its recent backups,
// or, when Skipped, a host folder mount that no backup covers.
type ExternalAppVolume struct {
	Name      string                  `json:"name"`
	Container string                  `json:"container"`
	Path      string                  `json:"path"`
	Backups   []BackupHistoryResource `json:"backups"`
	Skipped   bool                    `json:"skipped,omitempty"`
	Source    string                  `json:"source,omitempty"`
}

// ExternalAppVolumes calls GET /api/v1/external-apps/{name}/volumes.
func (c *Client) ExternalAppVolumes(ctx context.Context, name string) ([]ExternalAppVolume, error) {
	return getJSON[[]ExternalAppVolume](ctx, c, externalAppPath(name)+"/volumes?include=skipped")
}

// BackupExternalAppVolume calls POST /api/v1/external-apps/{name}/volumes/{volume}/backups.
func (c *Client) BackupExternalAppVolume(ctx context.Context, name, volume, targetID string) (BackupHistoryResource, error) {
	var out BackupHistoryResource
	err := c.do(ctx, http.MethodPost, externalAppPath(name)+"/volumes/"+PathEscape(volume)+"/backups", map[string]string{"target_id": targetID}, &out)
	return out, err
}

// DownloadExternalAppBackup calls GET .../volumes/{volume}/backups/{historyId}/download.
func (c *Client) DownloadExternalAppBackup(ctx context.Context, name, volume, historyID string) ([]byte, error) {
	return c.downloadRaw(ctx, externalAppPath(name)+"/volumes/"+PathEscape(volume)+"/backups/"+PathEscape(historyID)+"/download")
}

// StopExternalApp calls POST /api/v1/external-apps/{name}/stop.
func (c *Client) StopExternalApp(ctx context.Context, name string) (ExternalApp, error) {
	var out ExternalApp
	err := c.do(ctx, http.MethodPost, externalAppPath(name)+"/stop", nil, &out)
	return out, err
}

// SetExternalAppProject calls PUT /api/v1/external-apps/{name}/project; an empty id takes it out.
func (c *Client) SetExternalAppProject(ctx context.Context, name, projectID string) (ExternalApp, error) {
	var out ExternalApp
	err := c.do(ctx, http.MethodPut, externalAppPath(name)+"/project", map[string]string{"project_id": projectID}, &out)
	return out, err
}

// ReleaseExternalApp calls DELETE /api/v1/external-apps/{name}. The containers stay.
func (c *Client) ReleaseExternalApp(ctx context.Context, name string) error {
	return c.del(ctx, externalAppPath(name))
}
