package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	canvasViewsKeyPrefix    = "canvas_views:"
	canvasViewsEventCreated = "preferences.canvas_views.created"
	canvasViewsEventUpdated = "preferences.canvas_views.updated"
	canvasViewsEventDeleted = "preferences.canvas_views.deleted"
	canvasViewNameMaxRunes  = 48
	canvasViewIDBytes       = 7
	canvasViewIDChars       = 10
)

var (
	canvasViewIDRe     = lazyre.New(`^v_[a-z2-7]{10}$`)
	canvasViewLayerIDs = map[string]bool{"data": true, "domains": true, "network": true, "jobs": true, "pipelines": true, "hosts": true}
	canvasViewMapModes = map[string]bool{"edit": true, "locked": true, "wall": true}
	canvasViewUsage    = map[string]bool{"off": true, "cpu": true, "memory": true, "cost": true, "errors": true, "backups": true}
	canvasViewIDEnc    = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// canvasViewLocks serializes read, check and write of one user's views doc so two tabs cannot drop each other's view.
var canvasViewLocks [64]sync.Mutex

func lockCanvasViews(userID, key string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(userID + "\x00" + key))
	mu := &canvasViewLocks[h.Sum32()%uint32(len(canvasViewLocks))]
	mu.Lock()
	return mu.Unlock
}

type canvasViewCamera struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

// canvasView is one saved camera plus layer set. CreatedBy stays the caller today so a later shared scope needs no reshape.
type canvasView struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Camera    canvasViewCamera `json:"camera"`
	Layers    []string         `json:"layers"`
	ShowEmpty *bool            `json:"show_empty"`
	MapMode   string           `json:"map_mode,omitempty"`
	UsageMode string           `json:"usage_mode,omitempty"`
	CreatedBy string           `json:"created_by"`
	UpdatedAt string           `json:"updated_at"`
}

type canvasViewsDoc struct {
	Views []canvasView `json:"views"`
}

type canvasViewsResource struct {
	Views []canvasView `json:"views"`
	Hash  string       `json:"hash"`
}

// canvasViewResource is a single view plus the hash of the whole doc, which the next base_hash must carry.
type canvasViewResource struct {
	canvasView
	Hash string `json:"hash"`
}

type canvasViewCreateRequest struct {
	Name      string           `json:"name"`
	Camera    canvasViewCamera `json:"camera"`
	Layers    []string         `json:"layers"`
	ShowEmpty *bool            `json:"show_empty"`
	MapMode   string           `json:"map_mode"`
	UsageMode string           `json:"usage_mode"`
	BaseHash  *string          `json:"base_hash"`
}

type canvasViewPatchRequest struct {
	Name      *string           `json:"name"`
	Camera    *canvasViewCamera `json:"camera"`
	Layers    *[]string         `json:"layers"`
	ShowEmpty *bool             `json:"show_empty"`
	MapMode   *string           `json:"map_mode"`
	UsageMode *string           `json:"usage_mode"`
	BaseHash  *string           `json:"base_hash"`
}

type canvasViewLimits struct {
	maxViews, maxBytes int
	zoomMin, zoomMax   float64
	coordBound         float64
}

func (rt *Router) canvasViewLimits(ctx context.Context) canvasViewLimits {
	// ref: 9bdb5f268ebe
	limit := func(key string) int {
		if rt.runtimeSettings == nil {
			return runtimesettings.ClampLimit(key, 0)
		}
		return rt.runtimeSettings.Limit(ctx, key)
	}
	return canvasViewLimits{
		maxViews:   limit(runtimesettings.KeyCanvasViewsMaxPerProject),
		maxBytes:   limit(runtimesettings.KeyCanvasViewsMaxBytes),
		zoomMin:    float64(limit(runtimesettings.KeyCanvasViewsZoomMinPct)) / 100,
		zoomMax:    float64(limit(runtimesettings.KeyCanvasViewsZoomMaxPct)) / 100,
		coordBound: float64(limit(runtimesettings.KeyCanvasLayoutCoordBound)),
	}
}

func newCanvasViewID() (string, error) {
	b := make([]byte, canvasViewIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "v_" + strings.ToLower(canvasViewIDEnc.EncodeToString(b))[:canvasViewIDChars], nil
}

// canvasViewsRequest resolves the caller, the store and the preference key. Listing needs read and
// saving needs write, like the draft routes; a closed project is a 404.
func (rt *Router) canvasViewsRequest(w http.ResponseWriter, r *http.Request) (userID string, viaSession bool, db userPreferencesStore, key string, ok bool) {
	ability := AbilityRead
	if r.Method != http.MethodGet {
		ability = AbilityWrite
	}
	userID, viaSession, ok = rt.accountCaller(w, r, ability)
	if !ok {
		return "", false, nil, "", false
	}
	db = rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "saved canvas views are not available on this server")
		return "", false, nil, "", false
	}
	id := r.PathValue("id")
	if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "project not found"), projectRef(id)) {
		return "", false, nil, "", false
	}
	if _, err := rt.projects.GetProject(r.Context(), id); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return "", false, nil, "", false
	} else if err != nil {
		rt.internalError(w, "api: canvas views: load project failed", err, slog.String("id", id))
		return "", false, nil, "", false
	}
	return userID, viaSession, db, canvasViewsKeyPrefix + id, true
}

// loadCanvasViews reads the caller's doc. A corrupt doc reads as empty and the next write replaces it.
func (rt *Router) loadCanvasViews(ctx context.Context, db userPreferencesStore, userID, key string) (views []canvasView, hash string, err error) {
	v, found, err := db.GetUserPreference(ctx, userID, key)
	if err != nil {
		return nil, "", err
	}
	if !found {
		return []canvasView{}, "", nil
	}
	var doc canvasViewsDoc
	if json.Unmarshal([]byte(v), &doc) != nil || doc.Views == nil {
		rt.logger.Warn("api: canvas views: stored doc unreadable, treating as empty", slog.String("key", key))
		return []canvasView{}, canvasDraftHash([]byte(v)), nil
	}
	return doc.Views, canvasDraftHash([]byte(v)), nil
}

// saveCanvasViews writes the doc, or drops the row when no view is left. It answers 413 itself and returns the new hash.
func (rt *Router) saveCanvasViews(w http.ResponseWriter, r *http.Request, db userPreferencesStore, userID, key string, views []canvasView, lim canvasViewLimits) (string, bool) {
	if len(views) == 0 {
		if err := db.DeleteUserPreference(r.Context(), userID, key); err != nil {
			rt.internalError(w, "api: delete canvas views failed", err)
			return "", false
		}
		return "", true
	}
	stored, err := json.Marshal(canvasViewsDoc{Views: views})
	if err != nil {
		rt.internalError(w, "api: encode canvas views failed", err)
		return "", false
	}
	if len(stored) > lim.maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "saved views are too large, delete one first")
		return "", false
	}
	if err := db.SetUserPreference(r.Context(), userID, key, string(stored), lim.maxBytes); err != nil {
		if errors.Is(err, store.ErrUserPreferenceTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "saved views are too large, delete one first")
			return "", false
		}
		rt.internalError(w, "api: save canvas views failed", err)
		return "", false
	}
	return canvasDraftHash(stored), true
}

func validCanvasViewName(name string) bool {
	n := utf8.RuneCountInString(name)
	if n < 1 || n > canvasViewNameMaxRunes || name != strings.TrimSpace(name) {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsControl)
}

func canvasViewNameTaken(views []canvasView, name, exceptID string) bool {
	for _, v := range views {
		if v.ID != exceptID && strings.EqualFold(v.Name, name) {
			return true
		}
	}
	return false
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

func validCanvasViewCamera(c canvasViewCamera, lim canvasViewLimits) bool {
	return finite(c.X) && finite(c.Y) && finite(c.Zoom) &&
		math.Abs(c.X) <= lim.coordBound && math.Abs(c.Y) <= lim.coordBound &&
		c.Zoom >= lim.zoomMin && c.Zoom <= lim.zoomMax
}

// cleanCanvasViewLayers dedupes and rejects unknown ids; nil means a layer id was unknown.
func cleanCanvasViewLayers(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, id := range in {
		if !canvasViewLayerIDs[id] {
			return nil
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func validCanvasViewMode(m string, allowed map[string]bool) bool { return m == "" || allowed[m] }

func canvasViewErr(w http.ResponseWriter, msg string) { writeError(w, http.StatusBadRequest, msg) }

// decodeCanvasViewBody reads one strict JSON body capped by the saved-views byte limit.
func decodeCanvasViewBody(w http.ResponseWriter, r *http.Request, maxBytes int, dst any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, int64(maxBytes)+1))
	if err != nil {
		canvasViewErr(w, "invalid request body")
		return false
	}
	if len(raw) > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "saved view is too large")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.More() {
		canvasViewErr(w, "body must be {name, camera: {x, y, zoom}, layers, show_empty?, map_mode?, usage_mode?, base_hash?} with only known fields")
		return false
	}
	return true
}

// canvasViewsRoomForProject refuses a first view in a project once the user already has views in as many projects as the draft cap allows.
func (rt *Router) canvasViewsRoomForProject(w http.ResponseWriter, r *http.Request, userID string) bool {
	db := rt.canvasDraftDB()
	if db == nil {
		return true
	}
	n, err := db.CountUserPreferencesWithPrefix(r.Context(), userID, canvasViewsKeyPrefix)
	if err != nil {
		rt.internalError(w, "api: count canvas views failed", err)
		return false
	}
	_, maxProjects := rt.canvasDraftLimits(r)
	if n >= maxProjects {
		writeError(w, http.StatusConflict, "too many projects have saved views, delete the views of one first")
		return false
	}
	return true
}

// handleListCanvasViews returns the caller's saved views for the project, empty when none are saved.
func (rt *Router) handleListCanvasViews(w http.ResponseWriter, r *http.Request) {
	userID, _, db, key, ok := rt.canvasViewsRequest(w, r)
	if !ok {
		return
	}
	views, hash, err := rt.loadCanvasViews(r.Context(), db, userID, key)
	if err != nil {
		rt.internalError(w, "api: list canvas views failed", err)
		return
	}
	writeJSON(w, http.StatusOK, canvasViewsResource{Views: views, Hash: hash})
}

// handleCreateCanvasView saves a new named view for the caller. A base_hash that no longer matches answers 409.
func (rt *Router) handleCreateCanvasView(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, db, key, ok := rt.canvasViewsRequest(w, r)
	if !ok {
		return
	}
	lim := rt.canvasViewLimits(r.Context())
	var req canvasViewCreateRequest
	if !decodeCanvasViewBody(w, r, lim.maxBytes, &req) {
		return
	}
	layers := cleanCanvasViewLayers(req.Layers)
	switch {
	case !validCanvasViewName(req.Name):
		canvasViewErr(w, "name must be 1 to 48 characters on one line, without leading or trailing spaces")
		return
	case !validCanvasViewCamera(req.Camera, lim):
		canvasViewErr(w, "camera is outside the allowed range")
		return
	case layers == nil:
		canvasViewErr(w, "unknown layer id")
		return
	case !validCanvasViewMode(req.MapMode, canvasViewMapModes) || !validCanvasViewMode(req.UsageMode, canvasViewUsage):
		canvasViewErr(w, "unknown map mode or usage mode")
		return
	}
	defer lockCanvasViews(userID, key)()
	views, hash, err := rt.loadCanvasViews(r.Context(), db, userID, key)
	if err != nil {
		rt.internalError(w, "api: load canvas views failed", err)
		return
	}
	if req.BaseHash != nil && *req.BaseHash != hash {
		writeError(w, http.StatusConflict, "your saved views changed elsewhere, reload them before saving")
		return
	}
	if len(views) == 0 && !rt.canvasViewsRoomForProject(w, r, userID) {
		return
	}
	if len(views) >= lim.maxViews {
		writeError(w, http.StatusConflict, "saved view limit reached, delete one first")
		return
	}
	if canvasViewNameTaken(views, req.Name, "") {
		writeError(w, http.StatusConflict, "a saved view with that name already exists")
		return
	}
	id, err := newCanvasViewID()
	if err != nil {
		rt.internalError(w, "api: mint canvas view id failed", err)
		return
	}
	v := canvasView{
		ID: id, Name: req.Name, Camera: req.Camera, Layers: layers, ShowEmpty: req.ShowEmpty,
		MapMode: req.MapMode, UsageMode: req.UsageMode, CreatedBy: userID, UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	newHash, ok := rt.saveCanvasViews(w, r, db, userID, key, append(views, v), lim)
	if !ok {
		return
	}
	rt.recordAccountAction(r, userID, viaSession, canvasViewsEventCreated, http.StatusCreated)
	writeJSON(w, http.StatusCreated, canvasViewResource{canvasView: v, Hash: newHash})
}

// handlePatchCanvasView renames or overwrites one of the caller's views. A base_hash that no longer matches answers 409.
func (rt *Router) handlePatchCanvasView(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, db, key, ok := rt.canvasViewsRequest(w, r)
	if !ok {
		return
	}
	viewID := r.PathValue("viewId")
	if !canvasViewIDRe.MatchString(viewID) {
		writeError(w, http.StatusNotFound, "saved view not found")
		return
	}
	lim := rt.canvasViewLimits(r.Context())
	var req canvasViewPatchRequest
	if !decodeCanvasViewBody(w, r, lim.maxBytes, &req) {
		return
	}
	var layers []string
	switch {
	case req.Name != nil && !validCanvasViewName(*req.Name):
		canvasViewErr(w, "name must be 1 to 48 characters on one line, without leading or trailing spaces")
		return
	case req.Camera != nil && !validCanvasViewCamera(*req.Camera, lim):
		canvasViewErr(w, "camera is outside the allowed range")
		return
	case req.MapMode != nil && !validCanvasViewMode(*req.MapMode, canvasViewMapModes),
		req.UsageMode != nil && !validCanvasViewMode(*req.UsageMode, canvasViewUsage):
		canvasViewErr(w, "unknown map mode or usage mode")
		return
	}
	if req.Layers != nil {
		if layers = cleanCanvasViewLayers(*req.Layers); layers == nil {
			canvasViewErr(w, "unknown layer id")
			return
		}
	}
	defer lockCanvasViews(userID, key)()
	views, hash, err := rt.loadCanvasViews(r.Context(), db, userID, key)
	if err != nil {
		rt.internalError(w, "api: load canvas views failed", err)
		return
	}
	if req.BaseHash != nil && *req.BaseHash != hash {
		writeError(w, http.StatusConflict, "your saved views changed elsewhere, reload them before saving")
		return
	}
	idx := -1
	for i := range views {
		if views[i].ID == viewID {
			idx = i
		}
	}
	if idx < 0 {
		writeError(w, http.StatusNotFound, "saved view not found")
		return
	}
	v := views[idx]
	if req.Name != nil {
		if canvasViewNameTaken(views, *req.Name, viewID) {
			writeError(w, http.StatusConflict, "a saved view with that name already exists")
			return
		}
		v.Name = *req.Name
	}
	if req.Camera != nil {
		v.Camera = *req.Camera
	}
	if req.Layers != nil {
		v.Layers = layers
	}
	if req.ShowEmpty != nil {
		v.ShowEmpty = req.ShowEmpty
	}
	if req.MapMode != nil {
		v.MapMode = *req.MapMode
	}
	if req.UsageMode != nil {
		v.UsageMode = *req.UsageMode
	}
	v.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	views[idx] = v
	newHash, ok := rt.saveCanvasViews(w, r, db, userID, key, views, lim)
	if !ok {
		return
	}
	rt.recordAccountAction(r, userID, viaSession, canvasViewsEventUpdated, http.StatusOK)
	writeJSON(w, http.StatusOK, canvasViewResource{canvasView: v, Hash: newHash})
}

// handleDeleteCanvasView removes one of the caller's saved views; an unknown id is a 404.
func (rt *Router) handleDeleteCanvasView(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, db, key, ok := rt.canvasViewsRequest(w, r)
	if !ok {
		return
	}
	viewID := r.PathValue("viewId")
	if !canvasViewIDRe.MatchString(viewID) {
		writeError(w, http.StatusNotFound, "saved view not found")
		return
	}
	defer lockCanvasViews(userID, key)()
	views, _, err := rt.loadCanvasViews(r.Context(), db, userID, key)
	if err != nil {
		rt.internalError(w, "api: load canvas views failed", err)
		return
	}
	kept := make([]canvasView, 0, len(views))
	for _, v := range views {
		if v.ID != viewID {
			kept = append(kept, v)
		}
	}
	if len(kept) == len(views) {
		writeError(w, http.StatusNotFound, "saved view not found")
		return
	}
	if _, ok := rt.saveCanvasViews(w, r, db, userID, key, kept, rt.canvasViewLimits(r.Context())); !ok {
		return
	}
	rt.recordAccountAction(r, userID, viaSession, canvasViewsEventDeleted, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}
