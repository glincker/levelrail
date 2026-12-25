package api

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/preview"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Visual compare states. Only visualCompareOK carries a verdict.
const (
	visualCompareOK            = "ok"
	visualCompareNoPicture     = "no_picture"
	visualCompareNotComparable = "not_comparable"
)

// deployVisualSide is one deploy's stored picture, or why it has none.
type deployVisualSide struct {
	DeployID   string     `json:"deploy_id,omitempty"`
	ImageURL   string     `json:"image_url,omitempty"`
	Path       string     `json:"path,omitempty"`
	Source     string     `json:"source,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	Width      int        `json:"width,omitempty"`
	Height     int        `json:"height,omitempty"`
	CapturedAt *time.Time `json:"captured_at,omitempty"`
}

// deployVisualCompareResource is GET .../deploys/visual-compare's response.
type deployVisualCompareResource struct {
	State string           `json:"state"`
	From  deployVisualSide `json:"from"`
	To    deployVisualSide `json:"to"`
	// Changed is false when the difference is under MinChangePercent.
	Changed          bool           `json:"changed"`
	ChangedPercent   float64        `json:"changed_percent"`
	MinChangePercent int            `json:"min_change_percent"`
	Areas            []preview.Area `json:"areas"`
}

// handleDeployVisualCompare handles GET /api/v1/apps/{name}/deploys/visual-compare.
// It is advisory: a missing picture is a normal answer, never an error.
func (rt *Router) handleDeployVisualCompare(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.requireReadableApp(w, r, name) {
		return
	}
	if rt.preview == nil {
		writeError(w, http.StatusNotImplemented, "deploy previews are not configured on this control plane")
		return
	}
	fromID, toID := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if fromID == "" {
		writeError(w, http.StatusBadRequest, "from is required")
		return
	}
	if _, ok := rt.loadDeployCompareSide(w, r, name, fromID); !ok {
		return
	}
	if toID == "" {
		toID = rt.latestSucceededAttemptID(r, name)
	} else if _, ok := rt.loadDeployCompareSide(w, r, name, toID); !ok {
		return
	}

	recs, err := rt.preview.List(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: visual compare: list previews failed", err, slog.String("name", name))
		return
	}
	byID := make(map[string]preview.Record, len(recs))
	for _, rec := range recs {
		byID[rec.DeploymentID] = rec
	}
	from, to := byID[fromID], byID[toID]
	out := deployVisualCompareResource{
		State: visualCompareState(from, to), Areas: []preview.Area{},
		From: toDeployVisualSide(name, fromID, from), To: toDeployVisualSide(name, toID, to),
		MinChangePercent: rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyPreviewCompareMinChange),
	}
	if out.State == visualCompareOK {
		if err := rt.fillVisualComparison(r, name, &out); err != nil {
			rt.logger.Warn("api: visual compare: pictures could not be compared", slog.String("name", name), slog.String("error", err.Error()))
			out.State = visualCompareNotComparable
			if errors.Is(err, preview.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
				out.State = visualCompareNoPicture
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// visualCompareState allows a verdict only for two real screenshots of the same
// path: a site image or another page would differ without any layout change.
func visualCompareState(from, to preview.Record) string {
	switch {
	case !from.HasFile() || !to.HasFile():
		return visualCompareNoPicture
	case !isScreenshot(from) || !isScreenshot(to) || from.Path != to.Path:
		return visualCompareNotComparable
	}
	return visualCompareOK
}

func isScreenshot(rec preview.Record) bool {
	return rec.Source == "" || rec.Source == preview.SourceScreenshot
}

func toDeployVisualSide(app, id string, rec preview.Record) deployVisualSide {
	side := deployVisualSide{DeployID: id}
	if rec.DeploymentID == "" {
		return side
	}
	at := rec.CapturedAt.UTC()
	side.ImageURL, side.Path, side.Source, side.Reason = previewImageURL(app, rec), rec.Path, rec.Source, rec.Reason
	side.Width, side.Height, side.CapturedAt = rec.Width, rec.Height, &at
	return side
}

func (rt *Router) fillVisualComparison(r *http.Request, app string, out *deployVisualCompareResource) error {
	before, err := rt.readPreviewPicture(r, app, out.From.DeployID)
	if err != nil {
		return err
	}
	after, err := rt.readPreviewPicture(r, app, out.To.DeployID)
	if err != nil {
		return err
	}
	cmp, err := preview.ComparePictures(before, after, rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyPreviewCompareTolerance))
	if err != nil {
		return err
	}
	percent := cmp.Ratio * 100
	out.ChangedPercent = math.Round(percent*10) / 10
	out.Changed = percent > 0 && percent >= float64(out.MinChangePercent)
	if out.Changed && cmp.Areas != nil {
		out.Areas = cmp.Areas
	}
	return nil
}

func (rt *Router) readPreviewPicture(r *http.Request, app, id string) ([]byte, error) {
	path, _, err := rt.preview.OpenImage(r.Context(), app, id)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path) //nolint:gosec // path comes from the preview FileStore, which validates app and deployment names
}
