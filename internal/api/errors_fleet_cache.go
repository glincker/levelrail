package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// errorCauseCacheMaxEntries bounds memory; each entry is one view of the errors.
const errorCauseCacheMaxEntries = 64

type errorCauseResult struct {
	list  errorCauseList
	items []errorFleetItem
}

type errorCauseEntry struct {
	result errorCauseResult
	at     time.Time
}

// errorCauseCache reuses grouped causes. Its key covers everything the caller
// may see, so equal keys may share a result and a revoked grant changes the key.
type errorCauseCache struct {
	mu      sync.Mutex
	entries map[string]errorCauseEntry
	flights singleflight.Group
	// gen moves on every drop, so a load started before it is not kept.
	gen     uint64
	longest time.Duration
}

func errorCauseKey(parts ...any) (string, error) {
	// ref: fab3669a6664
	raw, err := json.Marshal(parts)
	if err != nil {
		return "", fmt.Errorf("api: error causes: cache key: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// drop forgets every entry, after a change of status.
func (c *errorCauseCache) drop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
	c.gen++
}

func (c *errorCauseCache) store(key string, gen uint64, res errorCauseResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	for k, e := range c.entries {
		if time.Since(e.at) >= c.longest {
			delete(c.entries, k)
		}
	}
	if c.entries == nil || len(c.entries) >= errorCauseCacheMaxEntries {
		c.entries = map[string]errorCauseEntry{}
	}
	c.entries[key] = errorCauseEntry{result: res, at: time.Now()}
}

// do answers from an entry younger than maxAge or runs load once for all waiting callers.
func (c *errorCauseCache) do(ctx context.Context, key string, maxAge time.Duration, load func(context.Context) (errorCauseResult, error)) (errorCauseResult, error) {
	c.mu.Lock()
	e, ok := c.entries[key]
	gen := c.gen
	c.longest = max(c.longest, maxAge)
	c.mu.Unlock()
	if ok && time.Since(e.at) < maxAge {
		return e.result, nil
	}
	ch := c.flights.DoChan(fmt.Sprintf("%d/%s", gen, key), func() (v any, err error) {
		// This goroutine is outside the per request recover.
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("api: error causes panicked: %v", p)
			}
		}()
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fleetSummaryComputeBound)
		defer cancel()
		res, err := load(lctx)
		if err != nil {
			return nil, err
		}
		// A partial result is retried, never reused.
		if !res.list.Incomplete {
			c.store(key, gen, res)
		}
		return res, nil
	})
	select {
	case res := <-ch:
		out, _ := res.Val.(errorCauseResult)
		return out, res.Err
	case <-ctx.Done():
		return errorCauseResult{}, ctx.Err()
	}
}
