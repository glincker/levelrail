package api

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const uploadHintWindow = 24 * time.Hour

type uploadLimitHint struct {
	Count         int   `json:"count"`
	Truncated     bool  `json:"truncated"`
	WindowSeconds int64 `json:"window_seconds"`
	LimitBytes    int64 `json:"limit_bytes"`
	// SuggestedBytes is 0 when raising the app cap would not help or is not possible.
	SuggestedBytes int64 `json:"suggested_bytes"`
	// Domain names the per-domain limit that refused, when the app cap did not.
	Domain string `json:"domain,omitempty"`
}

type uploadRefusals struct {
	count   int
	largest int64
	limit   int64
	domain  string
}

func (u *uploadRefusals) add(size, limit int64, domain string) {
	// ref: 7fbb9aa5195a
	u.count++
	u.limit, u.domain = limit, domain
	u.largest = max(u.largest, size)
}

// handleGetUploadLimitHint reports recent too large uploads and suggests an app body cap.
func (rt *Router) handleGetUploadLimitHint(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	searcher, ok := rt.accessSearcher(w)
	if !ok {
		return
	}
	st := rt.edgeStore()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "edge settings are not available")
		return
	}
	ctx := r.Context()
	if _, err := rt.apps.GetDesiredService(ctx, name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: upload limit hint: load app", err, slog.String("name", name))
		return
	}
	caps, err := rt.appLimitsResource(ctx, st, r, name)
	if err != nil {
		rt.internalError(w, "api: upload limit hint: load limits", err, slog.String("name", name))
		return
	}
	appCap := caps.InstanceMaxBodyBytes
	if caps.MaxBodyBytes != nil {
		appCap = *caps.MaxBodyBytes
	}

	lim := rt.RuntimeSettings().AccessSearchLimits(ctx)
	if accessSearchInflight.Add(1) > int64(lim.MaxConc) {
		accessSearchInflight.Add(-1)
		writeError(w, http.StatusTooManyRequests, "too many access log searches are running, retry shortly")
		return
	}
	window := min(uploadHintWindow, lim.MaxWindow)
	now := time.Now()
	res := searcher.SearchAccess(searcher.AppKeys(name), ingress.AccessSearch{
		From: now.Add(-window), To: now,
		StatusMin: http.StatusRequestEntityTooLarge, StatusMax: http.StatusRequestEntityTooLarge,
		Limit: lim.MaxRows, MaxScan: lim.MaxScan,
	})
	accessSearchInflight.Add(-1)

	byApp, byDomain, err := rt.edgeUploadRefusals(ctx, res.Records, appCap)
	if err != nil {
		rt.internalError(w, "api: upload limit hint: domain limits", err, slog.String("name", name))
		return
	}
	out := uploadLimitHint{Truncated: res.Truncated || res.Next != nil, WindowSeconds: int64(window / time.Second), LimitBytes: appCap}
	switch {
	case byApp.count > 0:
		ceiling := int64(rt.RuntimeSettings().Limit(ctx, runtimesettings.KeyDomainLimitsMaxBodyBytes))
		out.Count, out.SuggestedBytes = byApp.count, suggestBodyCap(byApp.largest, appCap, ceiling)
	case byDomain.count > 0:
		out.Count, out.LimitBytes, out.Domain = byDomain.count, byDomain.limit, byDomain.domain
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// edgeUploadRefusals keeps the 413s the edge itself answered: a body over the host's cap never
// reaches the app, so a 413 for a smaller or unknown size is the app's own and is not counted.
func (rt *Router) edgeUploadRefusals(ctx context.Context, records []ingress.AccessRecord, appCap int64) (byApp, byDomain uploadRefusals, err error) {
	ceiling := int64(rt.RuntimeSettings().Limit(ctx, runtimesettings.KeyDomainLimitsMaxBodyBytes))
	domainCaps := map[string]int64{}
	for _, rec := range records {
		host := strings.ToLower(rec.Host)
		if h, _, splitErr := net.SplitHostPort(host); splitErr == nil {
			host = h
		}
		domainCap, seen := domainCaps[host]
		if !seen {
			l, found, gerr := rt.domainLimits.GetDomainLimits(ctx, host)
			if gerr != nil {
				return byApp, byDomain, gerr
			}
			if found {
				domainCap = l.MaxBodyBytes
				if ceiling > 0 {
					domainCap = min(domainCap, ceiling)
				}
			}
			domainCaps[host] = domainCap
		}
		switch {
		case domainCap > 0:
			if rec.BytesIn > domainCap {
				byDomain.add(rec.BytesIn, domainCap, host)
			}
		case appCap > 0 && rec.BytesIn > appCap:
			byApp.add(rec.BytesIn, appCap, "")
		}
	}
	return byApp, byDomain, nil
}

// suggestBodyCap is the next power of two MiB holding the largest refused body, held under ceiling.
func suggestBodyCap(largest, current, ceiling int64) int64 {
	next := int64(1 << 20)
	for next < largest && next <= math.MaxInt64/2 {
		next *= 2
	}
	if ceiling > 0 {
		next = min(next, ceiling)
	}
	if next <= current {
		return 0
	}
	return next
}
