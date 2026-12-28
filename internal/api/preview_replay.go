package api

import (
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"slices"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/prpreview"
	"github.com/glincker/levelrail/internal/reqinspect"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// KeyPreviewReplayMax caps the requests one replay run sends to each side.
const KeyPreviewReplayMax = "deploy.preview_replay_max_requests"

const maxPreviewReplayRequests = 100

func init() {
	// ref: c9972ba89ad4
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyPreviewReplayMax, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: "20", Apply: runtimesettings.ApplyLive,
		CheckValue:  rangeCheck(1, maxPreviewReplayRequests),
		Title:       "Preview replay size",
		Description: "Most captured GET requests one preview replay run sends to the preview and to the live app.",
	})
}

type previewReplaySide struct {
	Status     int     `json:"status"`
	DurationMs float64 `json:"duration_ms"`
	Error      string  `json:"error,omitempty"`
}

type previewReplayItem struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Live    previewReplaySide `json:"live"`
	Preview previewReplaySide `json:"preview"`
	// ShapeAdded and ShapeRemoved are JSON key paths that differ, never values.
	ShapeAdded   []string `json:"shape_added,omitempty"`
	ShapeRemoved []string `json:"shape_removed,omitempty"`
	Differs      bool     `json:"differs"`
}

type previewReplayResponse struct {
	Items   []previewReplayItem `json:"items"`
	Differs int                 `json:"differs"`
}

// handlePreviewReplay resends recently captured GET and HEAD requests of the
// live app to it and to one preview, without the visitor's credentials.
func (rt *Router) handlePreviewReplay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	app, ok := rt.inspectableApp(w, r)
	if !ok {
		return
	}
	p, ok := rt.loadPreviewForAction(w, r)
	if !ok {
		return
	}
	if p.Status != store.PreviewStatusActive || p.Domain == "" {
		writeError(w, http.StatusConflict, "this preview has no live URL to replay against")
		return
	}
	names, err := rt.previewServiceNames(ctx, p.PreviewAppID)
	if err != nil {
		rt.internalError(w, "api: preview replay: list services failed", err)
		return
	}
	ownerOf := ingress.DefaultRequestStats().OwnerOf
	owner := ownerOf(p.Domain)
	if !slices.Contains(names, owner) {
		writeError(w, http.StatusConflict, "the preview domain is not served by this preview")
		return
	}
	limit := 20
	if rt.runtimeSettings != nil {
		limit = rt.runtimeSettings.Int(ctx, KeyPreviewReplayMax)
	}
	records := replayCandidates(reqinspect.Default().Records(ctx, app), limit)
	if len(records) == 0 {
		writeError(w, http.StatusConflict, "no captured GET requests: start a request capture on the app first")
		return
	}
	gate := rt.previewReplayAuth(ctx, app)
	ipHeaders := ingress.ClientIPHeadersFromEnv(os.Getenv)
	out := previewReplayResponse{Items: make([]previewReplayItem, 0, len(records))}
	for _, rec := range records {
		if ctx.Err() != nil {
			return
		}
		live, liveErr := reqinspect.Default().ReplaySafe(ctx, rec, reqinspect.SafeTarget{Owner: app}, ownerOf, ipHeaders...)
		pre, preErr := reqinspect.Default().ReplaySafe(ctx, rec, reqinspect.SafeTarget{Owner: owner, Host: p.Domain, Auth: gate}, ownerOf, ipHeaders...)
		item := previewReplayItem{Method: rec.Method, Path: secretmask.Mask(rec.Path), Live: replaySide(live, liveErr), Preview: replaySide(pre, preErr)}
		if liveErr == nil && preErr == nil && !live.Truncated && !pre.Truncated {
			item.ShapeAdded, item.ShapeRemoved = prpreview.ShapeDiff(prpreview.Shape(live.Body), prpreview.Shape(pre.Body))
		}
		item.Differs = liveErr != nil || preErr != nil || live.Status != pre.Status || len(item.ShapeAdded)+len(item.ShapeRemoved) > 0
		if item.Differs {
			out.Differs++
		}
		out.Items = append(out.Items, item)
	}
	writeJSON(w, http.StatusOK, out)
}

// replayCandidates keeps the newest distinct reads that reached the app.
func replayCandidates(records []*reqinspect.Record, limit int) []*reqinspect.Record {
	seen := map[string]bool{}
	var out []*reqinspect.Record
	for _, rec := range records {
		key := rec.Method + " " + rec.Path + "?" + rec.RawQuery
		if len(out) >= limit || seen[key] || rec.Replayed || rec.Rejected || rec.Upgrade ||
			(rec.Method != http.MethodGet && rec.Method != http.MethodHead) {
			continue
		}
		seen[key] = true
		out = append(out, rec)
	}
	return out
}

// previewReplayAuth signs a preview hop through its own basic auth gate. The password never leaves the server.
func (rt *Router) previewReplayAuth(ctx context.Context, appName string) func(http.Header) {
	s := rt.previewSettings(ctx, appName)
	if !s.GateBasicAuth || rt.secrets == nil {
		return nil
	}
	password, err := rt.secrets.Resolve(ctx, previewGateSecretPrefix+appName, previewGateSecretKey)
	if err != nil || password == "" {
		return nil
	}
	value := "Basic " + base64.StdEncoding.EncodeToString([]byte(s.GateUsername+":"+password))
	return func(h http.Header) { h.Set("Authorization", value) }
}

func replaySide(res reqinspect.ReplayResult, err error) previewReplaySide {
	if err != nil {
		return previewReplaySide{Error: err.Error()}
	}
	return previewReplaySide{Status: res.Status, DurationMs: res.DurationMs}
}
