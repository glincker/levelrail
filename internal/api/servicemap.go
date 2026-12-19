package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/otlpingest"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Runtime settings bounding one service map read.
const (
	KeyServiceMapMaxWindowMinutes = "observability.service_map_max_window_minutes"
	KeyServiceMapMaxSpans         = "observability.service_map_max_spans"
	KeyServiceMapTimeoutSeconds   = "observability.service_map_timeout_seconds"
)

const serviceMapDefaultWindow = time.Hour

func init() {
	// ref: ad9b090b6855
	for _, d := range []struct {
		key, env, def, title, desc string
		lo, hi                     int
	}{
		{KeyServiceMapMaxWindowMinutes, "APP_SERVICE_MAP_MAX_WINDOW_MINUTES", "1440", "Service map: longest window (minutes)",
			"The longest window one service map request may ask for.", 1, 43200},
		{KeyServiceMapMaxSpans, "APP_SERVICE_MAP_MAX_SPANS", "50000", "Service map: spans read per request",
			"Newest inbound spans one request reads; a map that hits it is marked truncated.", 100, 500000},
		{KeyServiceMapTimeoutSeconds, "APP_SERVICE_MAP_TIMEOUT_SECONDS", "10", "Service map: query timeout (seconds)",
			"A service map query is cancelled after this long.", 1, 120},
	} {
		lo, hi := d.lo, d.hi
		runtimesettings.Register(runtimesettings.Definition{
			Key: d.key, Category: runtimesettings.CategoryObservability, Kind: runtimesettings.KindInt,
			Default: d.def, Env: d.env, Apply: runtimesettings.ApplyLive, EnvLoose: true,
			CheckValue:  func(canonical string) error { return checkIntRange(canonical, lo, hi) },
			Title:       d.title,
			Description: d.desc + " The environment variable only seeds the default.",
		})
	}
}

type serviceMapStore interface {
	ListCallSpans(ctx context.Context, resourceIDs []string, from, to time.Time, limit int) ([]telemetry.CallSpan, bool, error)
}

type serviceMapEdgeResource struct {
	From       string  `json:"from"`
	To         string  `json:"to"`
	Calls      int     `json:"calls"`
	Errors     int     `json:"errors"`
	ErrorShare float64 `json:"error_share"`
	P50Ms      float64 `json:"p50_ms"`
	P95Ms      float64 `json:"p95_ms"`
	State      string  `json:"state"`
}

type serviceMapResource struct {
	From             time.Time                `json:"from"`
	To               time.Time                `json:"to"`
	WindowSeconds    int64                    `json:"window_seconds"`
	MaxWindowSeconds int64                    `json:"max_window_seconds"`
	SpanLimit        int                      `json:"span_limit"`
	Truncated        bool                     `json:"truncated"`
	Edges            []serviceMapEdgeResource `json:"edges"`
}

// handleGetServiceMap handles GET /api/v1/service-map?window=1h. Only apps the
// caller can read are queried, so a hidden peer shows nothing at all, not even
// through the truncation flag.
func (rt *Router) handleGetServiceMap(w http.ResponseWriter, r *http.Request) {
	src, ok := rt.traces.(serviceMapStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "trace storage is not configured on this control plane")
		return
	}
	ctx := r.Context()
	maxWindow := time.Duration(rt.runtimeSettings.Int(ctx, KeyServiceMapMaxWindowMinutes)) * time.Minute
	window := min(serviceMapDefaultWindow, maxWindow)
	if v := r.URL.Query().Get("window"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute {
			writeError(w, http.StatusBadRequest, "window must be a duration of at least 1m, for example 15m or 6h")
			return
		}
		if d > maxWindow {
			writeError(w, http.StatusBadRequest, "window is longer than the allowed "+maxWindow.String())
			return
		}
		window = d
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: service map: visibility", err)
		return
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: service map: list apps", err)
		return
	}
	var ids []string
	for _, a := range apps {
		if canRead(a.Name) {
			ids = append(ids, "service:"+a.Name)
		}
	}
	limit := rt.runtimeSettings.Int(ctx, KeyServiceMapMaxSpans)
	to := time.Now().UTC()
	from := to.Add(-window)
	qctx, cancel := context.WithTimeout(ctx, time.Duration(rt.runtimeSettings.Int(ctx, KeyServiceMapTimeoutSeconds))*time.Second)
	defer cancel()
	spans, truncated, err := src.ListCallSpans(qctx, ids, from, to, limit)
	if errors.Is(err, context.DeadlineExceeded) {
		writeError(w, http.StatusServiceUnavailable, "service map query timed out, try a shorter window")
		return
	}
	if err != nil {
		rt.internalError(w, "api: service map: read spans", err)
		return
	}
	out := serviceMapResource{From: from, To: to, WindowSeconds: int64(window.Seconds()),
		MaxWindowSeconds: int64(maxWindow.Seconds()), SpanLimit: limit, Truncated: truncated, Edges: []serviceMapEdgeResource{}}
	for _, e := range otlpingest.BuildServiceMap(spans, truncated) {
		out.Edges = append(out.Edges, serviceMapEdgeResource(e))
	}
	writeJSON(w, http.StatusOK, out)
}
