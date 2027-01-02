package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type attentionCacheKey struct {
	router *Router
	scope  [sha256.Size]byte
}

type attentionCacheEntry struct {
	done chan struct{}
	// Written before done closes, read only after.
	items      []attention.Item
	incomplete bool
	ok         bool
	expires    time.Time
}

func (e *attentionCacheEntry) stale(now time.Time) bool {
	// ref: ec17071f3f63
	select {
	case <-e.done:
		return !e.ok || !now.Before(e.expires)
	default:
		return false
	}
}

var attentionCache = struct {
	sync.Mutex
	entries map[attentionCacheKey]*attentionCacheEntry
}{entries: map[attentionCacheKey]*attentionCacheEntry{}}

func (rt *Router) attentionCacheTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return 0
	}
	return time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAttentionFeedCacheSeconds)) * time.Second
}

// attentionScopeKey digests everything that decides what this caller sees. ok is false
// when any part cannot be resolved, so the caller computes without the cache.
func (rt *Router) attentionScopeKey(r *http.Request, abilities []string) (key [sha256.Size]byte, ok bool) {
	ctx := r.Context()
	if _, system := systemCallerFrom(ctx); system {
		return key, false
	}
	c, err := rt.newRefCaller(r)
	if err != nil {
		return key, false
	}
	vis, err := rt.principalVisibility(ctx, c.principalType, c.principalID)
	if err != nil {
		return key, false
	}
	teams, err := rt.principalTeamScope(ctx, c.principalType, c.principalID)
	if err != nil {
		return key, false
	}
	teams = narrowTeamScope(r, teams)
	gate, gated := callerTeamScope(ctx)

	// The credential itself is part of the key: some items are about this session or token alone.
	cookie := ""
	if ck, err := r.Cookie(sessionCookieName); err == nil {
		cookie = ck.Value
		if sid, ok := rt.sessionIDOf(cookie); ok {
			cookie = sid
		}
	}
	bearerValue, _ := bearerToken(r)
	userID, _ := rt.currentSessionUserID(r)
	_, restricted := rt.restrictedAgent(r)

	policies := slices.Clone(c.policies)
	slices.SortFunc(policies, func(a, b store.Policy) int { return strings.Compare(a.ID, b.ID) })
	granted := slices.Sorted(slices.Values(abilities))
	principalAbilities := slices.Sorted(slices.Values(c.abilities))
	encoded, err := json.Marshal([]any{
		c.principalType, c.principalID, userID, cookie, bearerValue, granted, principalAbilities, policies,
		vis, gated, restricted, rt.callerIsAgent(r), r.URL.RawQuery, rt.attentionDismissals(r),
	})
	if err != nil {
		return key, false
	}
	h := sha256.New()
	_, _ = h.Write(encoded)
	// teamScope has no exported fields; fmt prints its maps in key order.
	_, _ = fmt.Fprintf(h, "\x00%v\x00%v", teams, gate)
	h.Sum(key[:0])
	return key, true
}

// cachedAttention computes once per key per ttl; concurrent callers of one key wait for the first.
func cachedAttention(r *http.Request, key attentionCacheKey, ttl time.Duration, compute func() ([]attention.Item, bool)) (items []attention.Item, incomplete bool) {
	for {
		now := time.Now()
		attentionCache.Lock()
		for k, e := range attentionCache.entries {
			if e.stale(now) {
				delete(attentionCache.entries, k)
			}
		}
		e, found := attentionCache.entries[key]
		if !found {
			e = &attentionCacheEntry{done: make(chan struct{})}
			attentionCache.entries[key] = e
			attentionCache.Unlock()
			return fillAttention(r, key, e, ttl, compute)
		}
		attentionCache.Unlock()
		select {
		case <-e.done:
			if e.ok {
				return slices.Clone(e.items), e.incomplete
			}
		case <-r.Context().Done():
			return []attention.Item{}, true
		}
	}
}

// fillAttention drops the entry after a panic or a cancelled request, whose items may be partial.
func fillAttention(r *http.Request, key attentionCacheKey, e *attentionCacheEntry, ttl time.Duration, compute func() ([]attention.Item, bool)) (items []attention.Item, incomplete bool) {
	defer func() {
		if !e.ok {
			attentionCache.Lock()
			delete(attentionCache.entries, key)
			attentionCache.Unlock()
		}
		close(e.done)
	}()
	items, incomplete = compute()
	if r.Context().Err() == nil {
		e.items, e.incomplete, e.expires, e.ok = slices.Clone(items), incomplete, time.Now().Add(ttl), true
	}
	return items, incomplete
}
