package docker

import (
	"context"
	"sync"
	"time"

	dockertypes "github.com/docker/docker/api/types"
)

// volumeSizeRetryFloor is the first wait after a failed size report; it doubles up to the TTL.
const volumeSizeRetryFloor = 5 * time.Minute

// volumeSizeCache shares one disk usage report between every caller of ListNamedVolumes.
type volumeSizeCache struct {
	mu    sync.Mutex
	ttl   func() time.Duration
	sizes map[string]int64
	next  time.Time
	retry time.Duration
}

// SetVolumeSizeTTL makes volume sizes reused for ttl, read on every call. Unset or zero asks the daemon every time.
func (c *Client) SetVolumeSizeTTL(ttl func() time.Duration) {
	// ref: 46ad21ca3565
	c.volSizes.mu.Lock()
	defer c.volSizes.mu.Unlock()
	c.volSizes.ttl = ttl
}

// volumeSizes returns the last known sizes; a failed report keeps them and backs off.
func (c *Client) volumeSizes(ctx context.Context) map[string]int64 {
	vc := &c.volSizes
	// Held across the daemon call so concurrent callers wait for one report instead of starting more.
	vc.mu.Lock()
	defer vc.mu.Unlock()
	var ttl time.Duration
	if vc.ttl != nil {
		ttl = vc.ttl()
	}
	now := time.Now()
	if ttl > 0 && now.Before(vc.next) {
		return vc.sizes
	}
	du, err := c.cli.DiskUsage(ctx, dockertypes.DiskUsageOptions{Types: []dockertypes.DiskUsageObject{dockertypes.VolumeObject}})
	if err != nil {
		if ttl <= 0 {
			return nil
		}
		vc.retry = min(max(vc.retry*2, volumeSizeRetryFloor), max(ttl, volumeSizeRetryFloor))
		vc.next = now.Add(vc.retry)
		return vc.sizes
	}
	sizes := make(map[string]int64, len(du.Volumes))
	for _, v := range du.Volumes {
		if v != nil {
			sizes[v.Name] = volumeSize(v)
		}
	}
	vc.sizes, vc.retry, vc.next = sizes, 0, now.Add(ttl)
	return sizes
}
