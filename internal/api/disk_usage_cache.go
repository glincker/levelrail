package api

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// defaultDiskUsageCacheTTL bounds how stale docker_disk_usage on
// GET /system/status can be. The underlying docker system df call takes
// hundreds of milliseconds on a host with real images and volumes.
const defaultDiskUsageCacheTTL = 30 * time.Second

// Fallbacks when no runtime settings are wired.
const (
	defaultDiskUsageFetchTimeout = 30 * time.Second
	defaultDiskUsageMaxAgeFactor = 10
)

// diskUsageMaxBackoffShift caps the hold after repeated failures at ttl << shift.
const diskUsageMaxBackoffShift = 4

// cachedDiskUsager memoises successful DiskUsage results for ttl. A single
// failure is retried at once; repeated ones back off so a slow daemon is not
// asked again by every request. With stale > 0, an
// expired entry younger than ttl+stale is served while one background
// refresh runs, so a request never pays the docker call after warm-up.
type cachedDiskUsager struct {
	inner DockerDiskUsager
	ttl   time.Duration
	stale time.Duration
	now   func() time.Time
	// limits reads the live fetch timeout and the held-age factor; nil uses the defaults.
	limits func() (timeout time.Duration, maxAgeFactor int)

	mu      sync.Mutex
	usage   docker.DiskUsage
	fetched time.Time
	valid   bool
	flight  chan struct{} // non-nil while a background refresh runs

	failures int
	retryAt  time.Time
	lastErr  error
}

// recordLocked stores a fetch outcome.
func (c *cachedDiskUsager) recordLocked(u docker.DiskUsage, err error) {
	if err == nil {
		c.usage, c.fetched, c.valid = u, c.now(), true
		c.failures, c.retryAt, c.lastErr = 0, time.Time{}, nil
		return
	}
	c.failures++
	c.lastErr = err
	if c.failures > 1 {
		c.retryAt = c.now().Add(c.ttl << min(c.failures-2, diskUsageMaxBackoffShift))
	}
}

// heldLocked answers from the last outcome while backing off.
func (c *cachedDiskUsager) heldLocked() (docker.DiskUsage, error) {
	if c.valid {
		return c.usage, nil
	}
	return docker.DiskUsage{}, c.lastErr
}

func newCachedDiskUsager(inner DockerDiskUsager, ttl time.Duration) *cachedDiskUsager {
	return &cachedDiskUsager{inner: inner, ttl: ttl, now: time.Now}
}

// DiskUsage returns the cached result while it is fresh, else refetches.
// A blocking fetch holds the lock so concurrent callers share one call.
func (c *cachedDiskUsager) DiskUsage(ctx context.Context) (docker.DiskUsage, error) {
	c.mu.Lock()
	if c.now().Before(c.retryAt) {
		defer c.mu.Unlock()
		return c.heldLocked()
	}
	if c.valid {
		age := c.now().Sub(c.fetched)
		if age < c.ttl {
			defer c.mu.Unlock()
			return c.usage, nil
		}
		if c.stale > 0 && age < c.ttl+c.stale {
			c.startRefreshLocked()
			defer c.mu.Unlock()
			return c.usage, nil
		}
	}
	if flight := c.flight; flight != nil {
		c.mu.Unlock()
		select {
		case <-flight:
		case <-ctx.Done():
			return docker.DiskUsage{}, ctx.Err()
		}
		c.mu.Lock()
		if c.valid {
			defer c.mu.Unlock()
			return c.usage, nil
		}
	}
	defer c.mu.Unlock()
	// Another caller may have failed while this one waited on the lock.
	if c.now().Before(c.retryAt) {
		return c.heldLocked()
	}
	u, err := c.inner.DiskUsage(ctx)
	// A caller giving up says nothing about the daemon.
	if err == nil || ctx.Err() == nil {
		c.recordLocked(u, err)
	}
	if err != nil {
		return docker.DiskUsage{}, err
	}
	return u, nil
}

func (c *cachedDiskUsager) startRefreshLocked() {
	if c.flight != nil {
		return
	}
	c.flight = make(chan struct{})
	go c.refresh(c.flight)
}

// refresh fetches outside the request path; a failure keeps the old value.
func (c *cachedDiskUsager) refresh(flight chan struct{}) {
	u, err := c.fetchGuarded()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recordLocked(u, err)
	c.flight = nil
	close(flight)
}

// fetchGuarded keeps a panicking source from crashing the process off the
// request path, and a hung one from holding the single flight forever.
func (c *cachedDiskUsager) fetchGuarded() (docker.DiskUsage, error) {
	timeout, _ := c.limitsOrDefault()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	type result struct {
		u   docker.DiskUsage
		err error
	}
	ch := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{err: fmt.Errorf("api: docker disk usage panicked: %v", r)}
			}
		}()
		u, err := c.inner.DiskUsage(ctx)
		ch <- result{u, err}
	}()
	select {
	case r := <-ch:
		return r.u, r.err
	case <-ctx.Done():
		return docker.DiskUsage{}, fmt.Errorf("api: docker disk usage read timed out after %s", timeout)
	}
}

func (c *cachedDiskUsager) limitsOrDefault() (time.Duration, int) {
	timeout, factor := defaultDiskUsageFetchTimeout, defaultDiskUsageMaxAgeFactor
	if c.limits != nil {
		if t, f := c.limits(); t > 0 {
			timeout = t
			if f > 0 {
				factor = f
			}
		}
	}
	return timeout, factor
}

// prewarm starts one background fetch so the first dashboard load after a
// restart does not wait on the docker call.
func (c *cachedDiskUsager) prewarm() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.valid {
		c.startRefreshLocked()
	}
}

// heldDiskUsager is the request path view: it answers from memory only.
type heldDiskUsager interface {
	HeldDiskUsage() (docker.DiskUsage, bool)
}

// HeldDiskUsage returns the last good result of any age without calling
// docker, and starts one background refresh once it is older than ttl. With
// nothing held yet it reports false, so a slow df never holds a request.
func (c *cachedDiskUsager) HeldDiskUsage() (docker.DiskUsage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.now().Before(c.retryAt) && (!c.valid || c.now().Sub(c.fetched) >= c.ttl) {
		c.startRefreshLocked()
	}
	// A value older than factor times its ttl is dropped, so a stuck read never shows old numbers.
	if _, factor := c.limitsOrDefault(); c.valid && c.now().Sub(c.fetched) > c.ttl*time.Duration(factor) {
		return docker.DiskUsage{}, false
	}
	return c.usage, c.valid
}
