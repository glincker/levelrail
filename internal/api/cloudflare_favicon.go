package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	defaultFaviconMaxBytes    = 65536
	defaultFaviconTTLSecs     = 604800
	defaultFaviconNegativeTTL = 86400
	faviconCSP                = "default-src 'none'; style-src 'unsafe-inline'; sandbox"
	faviconSlotPoll           = 50 * time.Millisecond
	faviconTransientCap       = 5 * time.Minute
)

// faviconEntry is a stored fetch outcome; a negative one keeps a failing site from being refetched.
type faviconEntry struct {
	res      *faviconResult
	negative bool
}

var (
	cloudflareFavicons  hubReadCache[faviconEntry]
	faviconFlights      singleflight.Group
	faviconInflight     sync.Map
	faviconSlotMu       sync.Mutex
	faviconSlotsInUse   int
	cloudflareFaviconFx = &faviconFetcher{policy: platformimport.NetworkPolicy{}}
)

func faviconKey(zoneName string) string { return strings.ToLower(zoneName) }

// faviconCached reports whether stored bytes exist for the zone.
func faviconCached(zoneName string) bool {
	// ref: 2cd1244d421e
	e, ok := cloudflareFavicons.get(faviconKey(zoneName))
	return ok && !e.negative
}

// faviconSlot caps icon and health fetches at the Cloudflare fan-out limit with its own counter, separate from the cloudflarehub limiter.
func faviconSlot(ctx context.Context) bool {
	for {
		faviconSlotMu.Lock()
		if faviconSlotsInUse < cloudflarehub.FanoutLimit() {
			faviconSlotsInUse++
			faviconSlotMu.Unlock()
			return true
		}
		faviconSlotMu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-time.After(faviconSlotPoll):
		}
	}
}

func faviconRelease() {
	faviconSlotMu.Lock()
	faviconSlotsInUse--
	faviconSlotMu.Unlock()
}

// startFaviconFetch runs one background fetch per zone and stores the outcome. Only the first miss
// starts a goroutine, so repeated requests never stack them.
func (rt *Router) startFaviconFetch(ctx context.Context, zoneName string) {
	key := faviconKey(zoneName)
	if _, busy := faviconInflight.LoadOrStore(key, struct{}{}); busy {
		return
	}
	maxBytes := rt.settingInt(ctx, runtimesettings.KeyCloudflareFaviconMaxBytes, defaultFaviconMaxBytes)
	ttl := time.Duration(rt.settingInt(ctx, runtimesettings.KeyCloudflareFaviconTTLSecs, defaultFaviconTTLSecs)) * time.Second
	negTTL := time.Duration(rt.settingInt(ctx, runtimesettings.KeyCloudflareFaviconNegativeTTLSecs, defaultFaviconNegativeTTL)) * time.Second
	// A failure that says nothing about the site is retried after the breaker cooldown, at most 5 minutes.
	cooldown := time.Duration(rt.settingInt(ctx, runtimesettings.KeyCloudflareBreakerCooldownSecs, defaultBreakerCooldownSec)) * time.Second
	transientTTL := min(cooldown, faviconTransientCap)
	maxEntries := rt.hubReadCacheMax(ctx)
	fx := cloudflareFaviconFx
	go func() {
		defer faviconInflight.Delete(key)
		_, _, _ = faviconFlights.Do(key, func() (any, error) {
			slotCtx, cancelSlot := context.WithTimeout(context.Background(), faviconSlotWait)
			ok := faviconSlot(slotCtx)
			cancelSlot()
			if !ok {
				cloudflareFavicons.put(key, faviconEntry{negative: true}, transientTTL, maxEntries)
				return nil, nil
			}
			defer faviconRelease()
			fetchCtx, cancel := context.WithTimeout(context.Background(), faviconTotalTimeout)
			defer cancel()
			res, err := fx.fetch(fetchCtx, key, maxBytes)
			switch {
			case err == nil:
				cloudflareFavicons.put(key, faviconEntry{res: res}, ttl, maxEntries)
			case errors.Is(err, errFaviconRejected):
				cloudflareFavicons.put(key, faviconEntry{negative: true}, negTTL, maxEntries)
			default:
				cloudflareFavicons.put(key, faviconEntry{negative: true}, transientTTL, maxEntries)
			}
			return nil, nil
		})
	}()
}

const faviconSlotWait = 10 * time.Second

func (rt *Router) handleGetCloudflareZoneFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	zoneID, ok := cacheZoneID(w, r)
	if !ok {
		return
	}
	tok, ok := rt.cacheToken(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	ctx := r.Context()
	name, err := rt.cacheZoneName(ctx, rt.workersConsole(tok), zoneID)
	if err != nil {
		rt.cacheError(w, "api: cloudflare favicon: read zone", err)
		return
	}
	rt.answerFavicon(w, r, name)
}

func (rt *Router) answerFavicon(w http.ResponseWriter, r *http.Request, name string) {
	ctx := r.Context()
	e, ok := cloudflareFavicons.get(faviconKey(name))
	switch {
	case !ok:
		rt.startFaviconFetch(ctx, name)
		writeCloudflareError(w, http.StatusNotFound, "favicon_pending", "the icon is being fetched, ask again shortly")
	case e.negative:
		writeCloudflareError(w, http.StatusNotFound, "favicon_unavailable", "this site has no usable icon")
	default:
		ttl := rt.settingInt(ctx, runtimesettings.KeyCloudflareFaviconTTLSecs, defaultFaviconTTLSecs)
		h := w.Header()
		h.Set("ETag", e.res.etag)
		h.Set("Cache-Control", "private, max-age="+strconv.Itoa(ttl))
		if inm := r.Header.Get("If-None-Match"); inm != "" && inm == e.res.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.Set("Content-Type", e.res.ctype)
		if e.res.ctype == "image/svg+xml" {
			h.Set("Content-Security-Policy", faviconCSP)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(e.res.data)
	}
}
