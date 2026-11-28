package build

import (
	"context"
	"strings"
)

// DriverBuildKit names driver zero, the BuildKit client.
const DriverBuildKit = "buildkit"

// DriverCapabilities states what a driver can do, so callers degrade instead of guessing.
type DriverCapabilities struct {
	StageEvents   bool     `json:"stage_events"`
	PerStageCache bool     `json:"per_stage_cache"`
	Cancel        bool     `json:"cancel"`
	Rootless      bool     `json:"rootless"`
	NeedsDaemon   bool     `json:"needs_daemon"`
	Platforms     []string `json:"platforms"`
}

// DriverInfo identifies a driver and its capabilities.
type DriverInfo struct {
	Name         string
	Capabilities DriverCapabilities
}

// Driver is the build engine behind the Router: the Builder surface plus the
// two reads the Router needs about where cache lives and where the image lands.
type Driver interface {
	Builder
	Describe() DriverInfo
	CacheConfig() CacheConfig
	ImageSize(ctx context.Context, tag string) int64
}

var _ Driver = (*Client)(nil)

// Describe reports driver zero. Cancel is the context passed to Build.
func (c *Client) Describe() DriverInfo { return buildKitInfo() }

func buildKitInfo() DriverInfo {
	return DriverInfo{
		Name: DriverBuildKit,
		Capabilities: DriverCapabilities{
			StageEvents:   true,
			PerStageCache: true,
			Cancel:        true,
			Rootless:      true,
			NeedsDaemon:   true,
			Platforms:     []string{"linux/amd64", "linux/arm64"},
		},
	}
}

// InfoForDriver looks up a driver by name without a live client. Empty means
// the default driver, and an unknown name reports no capabilities.
func InfoForDriver(name string) DriverInfo {
	if name == "" || strings.EqualFold(name, DriverBuildKit) {
		return buildKitInfo()
	}
	return DriverInfo{Name: name, Capabilities: DriverCapabilities{Platforms: []string{}}}
}

// CacheConfig returns the cache backends this client was configured with.
func (c *Client) CacheConfig() CacheConfig { return c.cache }

// ImageSize reports a built image's size in bytes from the docker image store, 0 when unknown.
func (c *Client) ImageSize(ctx context.Context, tag string) int64 {
	info, err := c.docker.ImageInspect(ctx, tag)
	if err != nil {
		return 0
	}
	return info.Size
}

// DriverCacheID scopes a cache id to a driver so two drivers never share a cache.
// Empty and buildkit keep the id unchanged, so existing caches stay valid.
func DriverCacheID(driver, id string) string {
	if driver == "" || strings.EqualFold(driver, DriverBuildKit) {
		return id
	}
	return driver + "-" + id
}
