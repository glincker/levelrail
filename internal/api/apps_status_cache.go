package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	statusBucketCacheMaxEntries = 64
	// A scan may run this many TTLs before it is abandoned.
	statusBucketScanBoundFactor = 12
)

// statusBucketCache shares one status scan between the summary tiles and the
// failing sample. Entries are keyed by a hash of the visible app set, so a
// caller can only ever read buckets computed for exactly the apps they see.
type statusBucketCache struct {
	mu      sync.Mutex
	entries map[string]statusBucketEntry
	group   singleflight.Group
	gen     uint64
	now     func() time.Time
	scan    func(context.Context, []store.DesiredService) (map[string]string, error) // test seam
}

type statusBucketEntry struct {
	buckets map[string]string
	at      time.Time
}

func (c *statusBucketCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func statusBucketKey(svcs []store.DesiredService) string {
	parts := make([]string, len(svcs))
	for i, s := range svcs {
		parts[i] = s.Name + "\x00" + s.NodeID
	}
	sort.Strings(parts)
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0xff})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (rt *Router) statusBucketTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return 0
	}
	return time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyStatusBucketCacheSeconds)) * time.Second
}

// cachedAppStatusBuckets returns appStatusBuckets for the given visible apps,
// reusing a result younger than the TTL. Callers must not mutate the map.
func (rt *Router) cachedAppStatusBuckets(ctx context.Context, svcs []store.DesiredService) (map[string]string, error) {
	ttl := rt.statusBucketTTL(ctx)
	if ttl <= 0 {
		return rt.appStatusBuckets(ctx, svcs)
	}
	c := &rt.statusBuckets
	scan := rt.appStatusBuckets
	if c.scan != nil {
		scan = c.scan
	}
	c.mu.Lock()
	gen := c.gen
	key := statusBucketKey(svcs) + "#" + strconv.FormatUint(gen, 10)
	if e, ok := c.entries[key]; ok && c.clock().Sub(e.at) < ttl {
		c.mu.Unlock()
		return e.buckets, nil
	}
	c.mu.Unlock()
	ch := c.group.DoChan(key, func() (_ any, err error) {
		// DoChan runs off the request goroutine, where an unrecovered panic ends the process.
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("api: status scan panicked: %v", p)
			}
		}()
		// Detached but bounded: one cancelled request must not fail the scan others share.
		scanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ttl*statusBucketScanBoundFactor)
		defer cancel()
		// Stamped before the scan so a change during it is not hidden for a full TTL.
		started := c.clock()
		b, err := scan(scanCtx, svcs)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		if c.gen == gen {
			if c.entries == nil || len(c.entries) >= statusBucketCacheMaxEntries {
				c.entries = map[string]statusBucketEntry{}
			}
			c.entries[key] = statusBucketEntry{buckets: b, at: started}
		}
		c.mu.Unlock()
		return b, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		return res.Val.(map[string]string), nil
	}
}

// invalidate drops cached buckets after a mutation so the next
// read rescans; a scan already in flight is not stored under the new generation.
func (c *statusBucketCache) invalidate() {
	c.mu.Lock()
	c.gen++
	c.entries = nil
	c.mu.Unlock()
}
