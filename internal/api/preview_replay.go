package api

import (
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"slices"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/rehearsal"
	"github.com/glincker/levelrail/internal/reqinspect"
	"github.com/glincker/levelrail/internal/runtimesettings"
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
	Reasons      []string `json:"reasons,omitempty"`
	// Compared is false when the live app gave no answer or both sides refused.
	Compared bool `json:"compared"`
	Refused  bool `json:"refused,omitempty"`
	Slower   bool `json:"slower,omitempty"`
}

type previewReplayResponse struct {
	Items   []previewReplayItem `json:"items"`
	Differs int                 `json:"differs"`
	Verdict rehearsal.Verdict   `json:"verdict"`
	Counts  rehearsal.Counts    `json:"counts"`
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
	records := reqinspect.Default().Records(ctx, app)
	if len(records) == 0 {
		writeError(w, http.StatusConflict, "no captured GET requests: start a request capture on the app first")
		return
	}
	report := rehearsal.Do(ctx, reqinspect.Default(), rehearsal.Run{
		Records:         records,
		Old:             reqinspect.SafeTarget{Owner: app},
		New:             reqinspect.SafeTarget{Owner: owner, Host: p.Domain, Auth: rt.previewReplayAuth(ctx, app)},
		OwnerOf:         ownerOf,
		ClientIPHeaders: ingress.ClientIPHeadersFromEnv(os.Getenv),
	}, rehearsal.OptionsFrom(ctx, rt.runtimeSettings, limit))
	if ctx.Err() != nil {
		return
	}
	writeJSON(w, http.StatusOK, previewReplayFrom(report))
}

func previewReplayFrom(report rehearsal.Report) previewReplayResponse {
	out := previewReplayResponse{
		Items:   make([]previewReplayItem, 0, len(report.Items)),
		Differs: report.Counts.Differs,
		Verdict: report.Verdict,
		Counts:  report.Counts,
	}
	for _, i := range report.Items {
		out.Items = append(out.Items, previewReplayItem{
			Method: i.Method, Path: i.Path,
			Live: previewReplaySide(i.Old), Preview: previewReplaySide(i.New),
			ShapeAdded: i.ShapeAdded, ShapeRemoved: i.ShapeRemoved,
			Differs: len(i.Reasons) > 0, Reasons: i.Reasons,
			Compared: i.Compared, Refused: i.Refused, Slower: i.Slower,
		})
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
