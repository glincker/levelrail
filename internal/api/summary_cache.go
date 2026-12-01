package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	fleetSummaryCacheMaxEntries = 64
	fleetSummaryComputeBound    = 20 * time.Second
)

// fleetSummaryCache shares one fleet summary computation between dashboard widgets.
// Keys always include a hash of the caller's abilities, so one scope never
// reads a result computed for another.
type fleetSummaryCache struct {
	mu      sync.Mutex
	entries map[string]fleetSummaryEntry
	group   singleflight.Group
}

type fleetSummaryEntry struct {
	val any
	at  time.Time
}

// summaryScopeKey names the endpoint plus the caller's ability set.
func (rt *Router) summaryScopeKey(r *http.Request, endpoint string) (string, error) {
	_, _, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return "", err
	}
	sorted := append([]string(nil), abilities...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, ",")))
	return endpoint + "#" + hex.EncodeToString(sum[:8]), nil
}

// cachedSummary returns the value for key, recomputing it at most once per TTL.
// A zero TTL disables caching. Callers must not mutate the returned value.
func (rt *Router) cachedSummary(ctx context.Context, key string, compute func(context.Context) (any, error)) (any, error) {
	ttl := rt.statusBucketTTL(ctx)
	if ttl <= 0 {
		return compute(ctx)
	}
	c := &rt.summaries
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && time.Since(e.at) < ttl {
		c.mu.Unlock()
		return e.val, nil
	}
	c.mu.Unlock()
	ch := c.group.DoChan(key, func() (any, error) {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fleetSummaryComputeBound)
		defer cancel()
		v, err := compute(cctx)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		if c.entries == nil {
			c.entries = map[string]fleetSummaryEntry{}
		}
		if len(c.entries) >= fleetSummaryCacheMaxEntries {
			for k, e := range c.entries {
				if time.Since(e.at) >= ttl {
					delete(c.entries, k)
				}
			}
			if len(c.entries) >= fleetSummaryCacheMaxEntries {
				c.entries = map[string]fleetSummaryEntry{}
			}
		}
		c.entries[key] = fleetSummaryEntry{val: v, at: time.Now()}
		c.mu.Unlock()
		return v, nil
	})
	select {
	case res := <-ch:
		return res.Val, res.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
