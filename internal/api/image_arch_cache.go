package api

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/distribution/reference"
)

const (
	envImageArchTimeout = "APP_IMAGE_ARCH_LOOKUP_TIMEOUT"
	envImageArchTTL     = "APP_IMAGE_ARCH_CACHE_TTL"

	imageArchTimeoutDefault = 3 * time.Second
	imageArchTTLDefault     = 15 * time.Minute
	imageArchCacheMax       = 2048
)

func durationSetting(name string, def time.Duration) time.Duration {
	// ref: d5dce95f152e
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name))); err == nil && d > 0 {
		return d
	}
	return def
}

type imageArchEntry struct {
	archs []string
	until time.Time
}

// imageArchCache remembers registry answers, failures included, so placement does not ask on every
// decision. A registry that timed out is skipped as a whole until the entry expires.
type imageArchCache struct {
	mu      sync.Mutex
	entries map[string]imageArchEntry
}

func (c *imageArchCache) get(key string, now time.Time) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return e.archs, ok && now.Before(e.until)
}

func (c *imageArchCache) put(key string, archs []string, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= imageArchCacheMax {
		c.entries = map[string]imageArchEntry{}
	}
	c.entries[key] = imageArchEntry{archs: archs, until: until}
}

// registryImageArchs is the CPU types a registry image has a build for, nil when it cannot be read.
func (rt *Router) registryImageArchs(ctx context.Context, image string) []string {
	src, ok := rt.dockerPinger.(interface {
		ImageArchs(ctx context.Context, ref string) ([]string, error)
	})
	named, err := reference.ParseNormalizedNamed(image)
	if !ok || err != nil {
		return nil
	}
	now, hostKey := time.Now(), "registry "+reference.Domain(named)
	if archs, hit := rt.imageArchs.get(image, now); hit {
		return archs
	}
	if _, down := rt.imageArchs.get(hostKey, now); down {
		return nil
	}
	lctx, cancel := context.WithTimeout(ctx, durationSetting(envImageArchTimeout, imageArchTimeoutDefault))
	defer cancel()
	archs, err := src.ImageArchs(lctx, image)
	if ctx.Err() != nil {
		return nil
	}
	until := now.Add(durationSetting(envImageArchTTL, imageArchTTLDefault))
	if err != nil && errors.Is(lctx.Err(), context.DeadlineExceeded) {
		rt.imageArchs.put(hostKey, nil, until)
		return nil
	}
	rt.imageArchs.put(image, archs, until)
	return archs
}
