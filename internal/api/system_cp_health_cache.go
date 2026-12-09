package api

import (
	"os"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// EnvCPHealthCacheTTL is the seconds a computed control plane health result is reused; 0 turns the cache off.
const EnvCPHealthCacheTTL = "APP_CP_HEALTH_CACHE_TTL_SECONDS"

const defaultCPHealthCacheTTLSecs = 3

func cpHealthCacheTTL() time.Duration {
	// ref: 0972f7a26b3d
	secs := defaultCPHealthCacheTTLSecs
	if n, err := strconv.Atoi(os.Getenv(EnvCPHealthCacheTTL)); err == nil && n >= 0 {
		secs = n
	}
	return time.Duration(secs) * time.Second
}

// cpHealthCache reuses one snapshot for a short TTL and computes it once for concurrent callers.
type cpHealthCache struct {
	mu  sync.Mutex
	at  time.Time
	res cpHealthResource
	ok  bool
	sf  singleflight.Group
}

func (c *cpHealthCache) get(ttl time.Duration, compute func() (cpHealthResource, bool)) (cpHealthResource, bool) {
	if ttl <= 0 {
		return compute()
	}
	c.mu.Lock()
	if c.ok && time.Since(c.at) < ttl {
		res := c.res
		c.mu.Unlock()
		return res, true
	}
	c.mu.Unlock()
	v, _, _ := c.sf.Do("snapshot", func() (any, error) {
		res, ok := compute()
		if ok {
			c.mu.Lock()
			c.res, c.at, c.ok = res, time.Now(), true
			c.mu.Unlock()
		}
		return cpHealthCacheResult{res, ok}, nil
	})
	r := v.(cpHealthCacheResult)
	return r.res, r.ok
}

type cpHealthCacheResult struct {
	res cpHealthResource
	ok  bool
}
