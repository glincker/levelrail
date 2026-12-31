package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcemap"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	maxReleaseNameBytes    = 200
	maxSourceMapFileLength = 255
)

// sourceMapStore is the optional part of the error store that keeps source maps.
type sourceMapStore interface {
	PutSourceMap(ctx context.Context, resourceID, release, file string, data []byte, lim telemetry.SourceMapLimits, now time.Time) ([]string, error)
	ListSourceMaps(ctx context.Context, resourceID, release string) ([]telemetry.SourceMap, error)
	GetSourceMap(ctx context.Context, resourceID, release, file string) ([]byte, bool, error)
	DeleteSourceMaps(ctx context.Context, resourceID, release string) (int64, error)
	DeleteAllSourceMaps(ctx context.Context, resourceID string) error
	DeleteSourceMapsBefore(ctx context.Context, resourceID string, cutoff time.Time) error
}

type sourceMapListResource struct {
	SourceMaps []telemetry.SourceMap `json:"sourcemaps"`
}

type sourceMapUploadResource struct {
	Release   string `json:"release"`
	File      string `json:"file"`
	SizeBytes int    `json:"size_bytes"`
	// PrunedReleases are the oldest releases removed to stay within the retention setting.
	PrunedReleases []string `json:"pruned_releases,omitempty"`
}

type sourceMapDeleteResource struct {
	Release string `json:"release"`
	Deleted int64  `json:"deleted"`
}

func (rt *Router) sourceMapRequest(w http.ResponseWriter, r *http.Request) (sourceMapStore, string, bool) {
	// ref: 99526b83f7be
	name, ok := rt.requireAppForErrors(w, r)
	if !ok {
		return nil, "", false
	}
	st, ok := rt.errTrack.store.(sourceMapStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "source map storage is not configured on this control plane")
		return nil, "", false
	}
	return st, name, true
}

func validReleaseName(s string) bool {
	return s != "" && len(s) <= maxReleaseNameBytes && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// handleListSourceMaps lists the stored browser source maps, optionally for one ?release.
func (rt *Router) handleListSourceMaps(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.sourceMapRequest(w, r)
	if !ok {
		return
	}
	maps, err := st.ListSourceMaps(r.Context(), "service:"+name, r.URL.Query().Get("release"))
	if err != nil {
		rt.internalError(w, "api: list source maps", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, sourceMapListResource{SourceMaps: maps})
}

// handlePutSourceMap stores the body as the source map of ?file in ?release, with sourcesContent removed.
func (rt *Router) handlePutSourceMap(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.sourceMapRequest(w, r)
	if !ok {
		return
	}
	release, file := r.URL.Query().Get("release"), r.URL.Query().Get("file")
	if !validReleaseName(release) {
		writeError(w, http.StatusBadRequest, "release is required: at most 200 bytes, no control characters")
		return
	}
	if len(file) > maxSourceMapFileLength || !validReleaseName(file) || sourcemap.Basename(file) != file {
		writeError(w, http.StatusBadRequest, "file must be the minified file name without a path, for example app.4f2a.js")
		return
	}
	settings := rt.changesSettings()
	limit := int64(settings.Limit(r.Context(), runtimesettings.KeyErrorsSourceMapMaxBytes))
	rt.extendUploadDeadline(w, r)
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeError(w, http.StatusRequestEntityTooLarge, "source map is larger than the errors.sourcemap_max_bytes setting")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the source map")
		return
	}
	data, err := sourcemap.Strip(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pruned, err := st.PutSourceMap(r.Context(), "service:"+name, release, file, data, telemetry.SourceMapLimits{
		Releases:        settings.Limit(r.Context(), runtimesettings.KeyErrorsSourceMapReleases),
		FilesPerRelease: settings.Limit(r.Context(), runtimesettings.KeyErrorsSourceMapFiles),
		AppBytes:        int64(settings.Limit(r.Context(), runtimesettings.KeyErrorsSourceMapAppBytes)),
	}, time.Now())
	if errors.Is(err, telemetry.ErrSourceMapFiles) {
		writeError(w, http.StatusConflict, "this release already holds as many files as the errors.sourcemap_files setting allows")
		return
	}
	if errors.Is(err, telemetry.ErrSourceMapSpace) {
		writeError(w, http.StatusConflict, "this release is larger than the errors.sourcemap_app_max_bytes setting allows for one app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: store source map", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, sourceMapUploadResource{Release: release, File: file, SizeBytes: len(data), PrunedReleases: pruned})
}

// handleDeleteSourceMaps removes every source map of one ?release.
func (rt *Router) handleDeleteSourceMaps(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.sourceMapRequest(w, r)
	if !ok {
		return
	}
	release := r.URL.Query().Get("release")
	if !validReleaseName(release) {
		writeError(w, http.StatusBadRequest, "release is required")
		return
	}
	n, err := st.DeleteSourceMaps(r.Context(), "service:"+name, release)
	if err != nil {
		rt.internalError(w, "api: delete source maps", err, slog.String("name", name))
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "no source maps stored for that release")
		return
	}
	writeJSON(w, http.StatusOK, sourceMapDeleteResource{Release: release, Deleted: n})
}

// dropAppSourceMaps removes a deleted app's maps. A failure is logged, never fatal to the delete.
func (rt *Router) dropAppSourceMaps(ctx context.Context, name string) {
	st, ok := rt.errTrack.store.(sourceMapStore)
	if !ok {
		return
	}
	if err := st.DeleteAllSourceMaps(ctx, "service:"+name); err != nil {
		rt.logger.Warn("api: delete app source maps failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

// dropDeletedAppSourceMaps drops a deleted app's maps once its undo entry is gone.
func (rt *Router) dropDeletedAppSourceMaps(ctx context.Context, name string, deletedAt time.Time) {
	st, ok := rt.errTrack.store.(sourceMapStore)
	if !ok {
		return
	}
	if err := st.DeleteSourceMapsBefore(ctx, "service:"+name, deletedAt); err != nil {
		rt.logger.Warn("api: delete app source maps failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}
