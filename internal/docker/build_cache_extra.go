package docker

import (
	"context"
	"time"
)

// SetBuildCacheSource adds a second build cache (for example the Buildah image storage) that BuildCacheRecords and PruneBuildCacheOlderThan also cover.
func (c *Client) SetBuildCacheSource(src BuildCacheAdmin) {
	c.extraCacheMu.Lock()
	c.extraCache = src
	c.extraCacheMu.Unlock()
}

func (c *Client) extraSource() BuildCacheAdmin {
	c.extraCacheMu.RLock()
	defer c.extraCacheMu.RUnlock()
	return c.extraCache
}

func (c *Client) extraRecords(ctx context.Context) ([]BuildCacheRecord, error) {
	if src := c.extraSource(); src != nil {
		return src.BuildCacheRecords(ctx)
	}
	return nil, nil
}

func (c *Client) extraPrune(ctx context.Context, olderThan time.Duration) (PruneBuildCacheResult, error) {
	if src := c.extraSource(); src != nil {
		return src.PruneBuildCacheOlderThan(ctx, olderThan)
	}
	return PruneBuildCacheResult{}, nil
}
