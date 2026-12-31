package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/deployreceipt"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultImageHistoryLimit = 20
	maxImageHistoryLimit     = 100
)

type imageHistoryStore interface {
	ListDeployImageSizes(ctx context.Context, app string, limit int) ([]store.DeployImageSizePoint, error)
}

type appImageHistoryPoint struct {
	DeployID   string    `json:"deploy_id"`
	Image      string    `json:"image"`
	CommitSHA  string    `json:"commit_sha,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	Bytes      int64     `json:"bytes"`
	DeltaBytes int64     `json:"delta_bytes"`
	Grew       bool      `json:"grew"`
}

type appImageHistoryResponse struct {
	App         string `json:"app"`
	WarnPercent int    `json:"warn_percent"`
	// Points run oldest first; deploys with an unknown image size are left out.
	Points []appImageHistoryPoint `json:"points"`
}

// handleAppImageHistory returns the image size of each past deploy of an app.
func (rt *Router) handleAppImageHistory(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	limit := defaultImageHistoryLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxImageHistoryLimit {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and "+strconv.Itoa(maxImageHistoryLimit))
			return
		}
		limit = n
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: image history: load app", err)
		return
	}
	hs, ok := rt.deployAttempts.(imageHistoryStore)
	if !ok {
		rt.internalError(w, "api: image history", errors.New("deploy history store has no image sizes"))
		return
	}
	rows, err := hs.ListDeployImageSizes(r.Context(), name, limit)
	if err != nil {
		rt.internalError(w, "api: image history: read deploy history", err)
		return
	}
	pct := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyImageGrowthWarnPercent)
	writeJSON(w, http.StatusOK, appImageHistoryResponse{App: name, WarnPercent: pct, Points: imageHistoryPoints(rows, pct)})
}

// imageHistoryPoints takes rows newest first and compares each with the one before it.
func imageHistoryPoints(rows []store.DeployImageSizePoint, warnPercent int) []appImageHistoryPoint {
	out := make([]appImageHistoryPoint, 0, len(rows))
	var prev store.DeployImageSizePoint
	for _, row := range slices.Backward(rows) {
		if row.Bytes <= 0 {
			continue
		}
		cmp := deployreceipt.CompareImageSize(row.Bytes, prev.Bytes, prev.DeployID, warnPercent)
		out = append(out, appImageHistoryPoint{
			DeployID: row.DeployID, Image: row.Image, CommitSHA: row.CommitSHA, StartedAt: row.StartedAt,
			Bytes: row.Bytes, DeltaBytes: cmp.DeltaBytes, Grew: cmp.Grew,
		})
		prev = row
	}
	return out
}
