package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reqinspect"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

func init() { reqinspect.SetValueMasker(secretmask.Mask) }

type requestCaptureResource struct {
	App      string               `json:"app"`
	Capture  reqinspect.Status    `json:"capture"`
	Requests []reqinspect.Summary `json:"requests"`
}

type startRequestCaptureRequest struct {
	DurationSeconds int64 `json:"duration_seconds,omitempty"`
}

func wireRequestInspectorSettings(svc *runtimesettings.Service) {
	// ref: d36df1982e02
	reqinspect.SetLiveLimits(func(ctx context.Context) reqinspect.Limits {
		return reqinspect.Limits{
			DefaultDuration: svc.Duration(ctx, runtimesettings.KeyRequestInspectorDefaultDuration),
			MaxDuration:     svc.Duration(ctx, runtimesettings.KeyRequestInspectorMaxDuration),
			MaxRequests:     svc.Int(ctx, runtimesettings.KeyRequestInspectorMaxRequests),
			MaxBodyBytes:    int64(svc.Int(ctx, runtimesettings.KeyRequestInspectorMaxBodyBytes)),
			MaxTotalBytes:   int64(svc.Int(ctx, runtimesettings.KeyRequestInspectorMaxTotalBytes)),
			ReplayTimeout:   svc.Duration(ctx, runtimesettings.KeyRequestInspectorReplayTimeout),
			ReplayMaxBytes:  int64(svc.Int(ctx, runtimesettings.KeyRequestInspectorReplayMaxBytes)),
			Retention:       svc.Duration(ctx, runtimesettings.KeyRequestInspectorRetention),

			ReplayCredentials: svc.Bool(ctx, runtimesettings.KeyRequestInspectorReplayCredentials),
		}
	})
}

// forgetCapturesOnDelete covers every delete path at the store, the one place they all pass.
func forgetCapturesOnDelete(apps AppStore) {
	if s, ok := apps.(interface{ SetServiceDeletedHook(func(name string)) }); ok {
		s.SetServiceDeletedHook(reqinspect.Default().Forget)
	}
}

// inspectableApp resolves the path's app to a single service, since the ingress records per service.
func (rt *Router) inspectableApp(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.PathValue("name")
	_, err := rt.apps.GetDesiredService(r.Context(), name)
	if err == nil {
		return name, true
	}
	if !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: request capture: load app failed", err, slog.String("name", name))
		return "", false
	}
	if rt.appGroups != nil {
		services, err := rt.appGroups.ListServicesByApp(r.Context(), name)
		if err != nil {
			rt.internalError(w, "api: request capture: list services failed", err, slog.String("name", name))
			return "", false
		}
		if len(services) > 0 {
			writeError(w, http.StatusBadRequest, "this app has several services, capture one of them by name, for example "+services[0].Name)
			return "", false
		}
	}
	writeError(w, http.StatusNotFound, "app not found")
	return "", false
}

func requestCaptureOf(ctx context.Context, app string) requestCaptureResource {
	inspect := reqinspect.Default()
	records := inspect.Records(ctx, app)
	out := requestCaptureResource{App: app, Capture: inspect.Status(ctx, app), Requests: make([]reqinspect.Summary, 0, len(records))}
	for _, rec := range records {
		out.Requests = append(out.Requests, rec.Summary())
	}
	return out
}

func (rt *Router) handleListRequestCapture(w http.ResponseWriter, r *http.Request) {
	if app, ok := rt.inspectableApp(w, r); ok {
		writeJSON(w, http.StatusOK, requestCaptureOf(r.Context(), app))
	}
}

func (rt *Router) handleStartRequestCapture(w http.ResponseWriter, r *http.Request) {
	// Read before the existence check, so a delete in between refuses the start.
	gen := reqinspect.Default().Generation(r.PathValue("name"))
	app, ok := rt.inspectableApp(w, r)
	if !ok {
		return
	}
	var req startRequestCaptureRequest
	if r.ContentLength != 0 {
		if !decodeReq(w, r, &req) {
			return
		}
	} else {
		_, _ = io.Copy(io.Discard, r.Body)
	}
	if req.DurationSeconds < 0 || req.DurationSeconds > int64((24*time.Hour)/time.Second) {
		writeError(w, http.StatusBadRequest, "duration_seconds is out of range")
		return
	}
	if _, err := reqinspect.Default().StartIfCurrent(r.Context(), app, time.Duration(req.DurationSeconds)*time.Second, gen); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, reqinspect.ErrGone) {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, requestCaptureOf(r.Context(), app))
}

func (rt *Router) handleStopRequestCapture(w http.ResponseWriter, r *http.Request) {
	app, ok := rt.inspectableApp(w, r)
	if !ok {
		return
	}
	reqinspect.Default().Stop(app)
	writeJSON(w, http.StatusOK, requestCaptureOf(r.Context(), app))
}

func (rt *Router) handleGetCapturedRequest(w http.ResponseWriter, r *http.Request) {
	app, ok := rt.inspectableApp(w, r)
	if !ok {
		return
	}
	rec, err := reqinspect.Default().Get(r.Context(), app, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec.Detail())
}

func (rt *Router) handleReplayCapturedRequest(w http.ResponseWriter, r *http.Request) {
	app, ok := rt.inspectableApp(w, r)
	if !ok {
		return
	}
	res, err := reqinspect.Default().Replay(r.Context(), app, r.PathValue("id"), ingress.DefaultRequestStats().OwnerOf,
		ingress.ClientIPHeadersFromEnv(os.Getenv)...)
	switch {
	case errors.Is(err, reqinspect.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, reqinspect.ErrTruncated), errors.Is(err, reqinspect.ErrUpgrade), errors.Is(err, reqinspect.ErrRejected), errors.Is(err, reqinspect.ErrTarget):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusOK, res)
	}
}
