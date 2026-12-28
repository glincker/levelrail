package apiclient

import (
	"context"
	"net/http"
)

// SqliteFile is a SQLite database found in a volume.
type SqliteFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// VolumeSqlite is the result of a volume scan.
type VolumeSqlite struct {
	Files      []SqliteFile `json:"files"`
	Truncated  bool         `json:"truncated,omitempty"`
	SqlitePath string       `json:"sqlite_path,omitempty"`
	Scheduled  bool         `json:"scheduled"`
}

// VolumeSqliteApply is the schedule change for one database.
type VolumeSqliteApply struct {
	Path     string `json:"path"`
	Previous string `json:"previous,omitempty"`
	Schedule string `json:"schedule"`
	Applied  bool   `json:"applied"`
}

func volumeSqlitePath(app, volume string) string {
	// ref: 7d89e8a1963e
	return "/api/v1/apps/" + PathEscape(app) + "/volumes/" + PathEscape(volume) + "/sqlite"
}

// DetectVolumeSqlite calls GET /api/v1/apps/{name}/volumes/{volume}/sqlite.
func (c *Client) DetectVolumeSqlite(ctx context.Context, app, volume string) (VolumeSqlite, error) {
	return getJSON[VolumeSqlite](ctx, c, volumeSqlitePath(app, volume))
}

// ApplyVolumeSqlite makes the volume's schedule copy that database consistently.
func (c *Client) ApplyVolumeSqlite(ctx context.Context, app, volume, path string, preview bool) (VolumeSqliteApply, error) {
	var out VolumeSqliteApply
	err := c.do(ctx, http.MethodPost, volumeSqlitePath(app, volume), map[string]any{"path": path, "preview": preview}, &out)
	return out, err
}
