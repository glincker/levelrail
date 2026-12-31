package hostdisk

import (
	"errors"
	"os"
	"strconv"
	"time"
)

// Settings for the folder scan.
const (
	EnvFoldersTimeout = "APP_DISK_FOLDERS_TIMEOUT"
	EnvFoldersDepth   = "APP_DISK_FOLDERS_MAX_DEPTH"
	EnvFoldersRows    = "APP_DISK_FOLDERS_ROWS"
)

const folderLevels = 2

// ErrNotFolder means the requested path is not a folder.
var ErrNotFolder = errors.New("hostdisk: not a folder")

// ErrNetworkFS means the requested path is on a network filesystem, which is not scanned.
var ErrNetworkFS = errors.New("hostdisk: network filesystem")

// FolderLimits bounds a scan; the context deadline carries Timeout.
type FolderLimits struct {
	Timeout        time.Duration
	MaxDepth, Rows int
}

// FolderLimitsFromEnv returns the limits, defaults where unset or invalid.
func FolderLimitsFromEnv() FolderLimits {
	// ref: 6bc0a15bc3ad
	lim := FolderLimits{Timeout: 20 * time.Second, MaxDepth: 32, Rows: 20}
	if d, err := time.ParseDuration(os.Getenv(EnvFoldersTimeout)); err == nil && d > 0 {
		lim.Timeout = d
	}
	if n, err := strconv.Atoi(os.Getenv(EnvFoldersDepth)); err == nil && n > 0 {
		lim.MaxDepth = n
	}
	if n, err := strconv.Atoi(os.Getenv(EnvFoldersRows)); err == nil && n > 0 {
		lim.Rows = n
	}
	return lim
}

// Folder is one folder and the disk space under it.
type Folder struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// FolderReport is one scan. A timed out or depth capped scan has lower bounds, not totals.
type FolderReport struct {
	Path             string   `json:"path"`
	Bytes            int64    `json:"bytes"`
	Folders          []Folder `json:"folders"`
	TimedOut         bool     `json:"timed_out"`
	DepthCapped      bool     `json:"depth_capped"`
	Unreadable       int      `json:"unreadable"`
	OtherFilesystems int      `json:"other_filesystems"`
}
