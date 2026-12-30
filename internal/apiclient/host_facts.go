package apiclient

import (
	"context"
	"net/url"
)

// HostFacts is GET /api/v1/system/host-facts.
type HostFacts struct {
	FailedServices struct {
		Supported bool   `json:"supported"`
		Note      string `json:"note"`
		Failed    []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Command     string `json:"command"`
		} `json:"failed"`
	} `json:"failed_services"`
	Conntrack struct {
		Supported   bool   `json:"supported"`
		Used        int64  `json:"used"`
		Limit       int64  `json:"limit"`
		Percent     int64  `json:"percent"`
		WarnPercent int64  `json:"warn_percent"`
		Warn        bool   `json:"warn"`
		Fix         string `json:"fix"`
	} `json:"conntrack"`
	Zombies struct {
		Supported bool `json:"supported"`
		Total     int  `json:"total"`
		Parents   []struct {
			PID       int    `json:"pid"`
			Name      string `json:"name"`
			Count     int    `json:"count"`
			Container string `json:"container"`
			App       string `json:"app"`
			Advice    string `json:"advice"`
		} `json:"parents"`
	} `json:"zombies"`
}

// DiskFolders is GET /api/v1/system/disk/folders.
type DiskFolders struct {
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Folders []struct {
		Path  string `json:"path"`
		Bytes int64  `json:"bytes"`
	} `json:"folders"`
	TimedOut         bool `json:"timed_out"`
	DepthCapped      bool `json:"depth_capped"`
	Unreadable       int  `json:"unreadable"`
	OtherFilesystems int  `json:"other_filesystems"`
}

// GetHostFacts calls GET /api/v1/system/host-facts.
func (c *Client) GetHostFacts(ctx context.Context) (HostFacts, error) {
	// ref: 400b4715334d
	return getJSON[HostFacts](ctx, c, "/api/v1/system/host-facts")
}

// GetDiskFolders calls GET /api/v1/system/disk/folders; an empty path means the root.
func (c *Client) GetDiskFolders(ctx context.Context, path string) (DiskFolders, error) {
	p := "/api/v1/system/disk/folders"
	if path != "" {
		p += "?path=" + url.QueryEscape(path)
	}
	return getJSON[DiskFolders](ctx, c, p)
}
