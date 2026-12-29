package api

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	canvasLayoutViewArchitecture = "architecture"
	canvasLayoutEventUpdated     = "preferences.canvas_layout.updated"
	canvasLayoutEventReset       = "preferences.canvas_layout.reset"
	canvasLayoutNodeIDMaxBytes   = 300
)

var (
	canvasLayoutViews    = map[string]bool{canvasLayoutViewArchitecture: true}
	canvasLayoutNodeIDRe = lazyre.New(`^[a-z][a-z_]{0,31}:\S+$`)
)

// canvasLayoutStore is the slice of the store the layout routes need. Every call takes the caller's own user id.
type canvasLayoutStore interface {
	GetCanvasLayout(ctx context.Context, userID, projectID, view string) (store.CanvasLayout, bool, error)
	MergeCanvasLayout(ctx context.Context, userID, projectID, view string, m store.CanvasLayoutMerge) (store.CanvasLayout, error)
	DeleteCanvasLayout(ctx context.Context, userID, projectID, view string) error
}

type canvasLayoutResource struct {
	View      string                      `json:"view"`
	Positions map[string]canvasDraftPoint `json:"positions"`
	UpdatedAt string                      `json:"updated_at,omitempty"`
}

// canvasLayoutPatch moves only the ids it names; a null value forgets that id.
type canvasLayoutPatch struct {
	Positions map[string]*canvasDraftPoint `json:"positions"`
}

type canvasLayoutLimits struct {
	maxBytes, maxNodes int
	bound              float64
}

func (rt *Router) canvasLayoutDB() canvasLayoutStore {
	// ref: ac2800674b67
	if s, ok := rt.projects.(canvasLayoutStore); ok {
		return s
	}
	return nil
}

func (rt *Router) canvasLayoutLimits(ctx context.Context) canvasLayoutLimits {
	limit := func(key string) int {
		if rt.runtimeSettings == nil {
			return runtimesettings.ClampLimit(key, 0)
		}
		return rt.runtimeSettings.Limit(ctx, key)
	}
	return canvasLayoutLimits{
		maxBytes: limit(runtimesettings.KeyCanvasLayoutMaxBytes),
		maxNodes: limit(runtimesettings.KeyCanvasLayoutMaxNodes),
		bound:    float64(limit(runtimesettings.KeyCanvasLayoutCoordBound)),
	}
}

func toCanvasLayoutResource(l store.CanvasLayout) canvasLayoutResource {
	out := canvasLayoutResource{View: l.View, Positions: make(map[string]canvasDraftPoint, len(l.Positions)), UpdatedAt: l.UpdatedAt}
	for id, p := range l.Positions {
		out.Positions[id] = canvasDraftPoint{X: p.X, Y: p.Y}
	}
	return out
}

// canvasLayoutRequest resolves the caller's own account, the store, the view and a project the caller may read.
// A closed project answers 404 like an unknown one, so a denial is not an existence oracle.
func (rt *Router) canvasLayoutRequest(w http.ResponseWriter, r *http.Request) (userID string, viaSession bool, db canvasLayoutStore, projectID, view string, ok bool) {
	need := AbilityRead
	if r.Method != http.MethodGet {
		need = AbilityWrite
	}
	userID, viaSession, ok = rt.accountCaller(w, r, need)
	if !ok {
		return "", false, nil, "", "", false
	}
	db = rt.canvasLayoutDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "saved canvas layouts are not available on this server")
		return "", false, nil, "", "", false
	}
	view = r.URL.Query().Get("view")
	if view == "" {
		view = canvasLayoutViewArchitecture
	}
	if !canvasLayoutViews[view] {
		writeError(w, http.StatusBadRequest, "view must be architecture")
		return "", false, nil, "", "", false
	}
	projectID = r.PathValue("id")
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "project not found"), projectRef(projectID)) {
		return "", false, nil, "", "", false
	}
	if _, err := rt.projects.GetProject(r.Context(), projectID); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return "", false, nil, "", "", false
	} else if err != nil {
		rt.internalError(w, "api: canvas layout: load project failed", err, slog.String("id", projectID))
		return "", false, nil, "", "", false
	}
	return userID, viaSession, db, projectID, view, true
}

// canvasLayoutVisibleIDs builds the caller's project graph without facts, statuses or DNS, so a stored id is
// exactly a node the caller sees at a fraction of the cost of a full topology read.
func (rt *Router) canvasLayoutVisibleIDs(r *http.Request, projectID string) (map[string]bool, error) {
	ctx := r.Context()
	allServices, err := rt.apps.ListDesiredServicesByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	allDatabases, err := rt.databases.ListDesiredDatabasesByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	var services []store.DesiredService
	for _, s := range allServices {
		if canSeeApp(s.Name) {
			services = append(services, s)
		}
	}
	var databases []store.DesiredDatabase
	for _, d := range allDatabases {
		if canSeeDB(d.Name) {
			databases = append(databases, d)
		}
	}
	graph := buildTopologyGraph(services, databases, nil, nil)
	lbServices := map[string]bool{}
	if rt.lb.store != nil {
		rows, err := rt.lb.store.ListLoadBalancerRows(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			lbServices[row.Service] = true
		}
	}
	nodesByID := map[string]store.Node{}
	if rt.nodes != nil {
		nodes, err := rt.nodes.ListNodes(ctx)
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			nodesByID[n.ID] = n
		}
	}
	addInfraNodes(&graph, services, databases, lbServices, nodesByID, rt.localNodeID)
	// Job cards are draggable too; the latest run only colours them, so it is skipped.
	tasks, pipes, _ := rt.topologyJobSources(r, graph)
	addJobNodes(&graph, tasks, pipes, nil, topologyJobScope{ProjectID: projectID, Sees: rt.topologyPipelineSees(r)}, time.Now(), topologyJobNodeMax())
	// No certificates or DNS counts: this only adds the ingress card that domains bring.
	applyTopologyFacts(&graph, nil, nil)
	rt.addBoundaryNodes(r, &graph, services, rt.callerHasAbility(r, AbilityRoot))
	out := make(map[string]bool, len(graph.Nodes))
	for _, n := range graph.Nodes {
		out[n.ID] = true
	}
	return out, nil
}

// validCanvasLayoutPatch refuses malformed ids and non-finite or out of bound coordinates instead of clamping them.
func validCanvasLayoutPatch(p canvasLayoutPatch, bound float64) string {
	for id, pt := range p.Positions {
		if len(id) > canvasLayoutNodeIDMaxBytes || !canvasLayoutNodeIDRe.MatchString(id) {
			return "positions must be keyed by node id, kind:name"
		}
		if pt == nil {
			continue
		}
		for _, v := range []float64{pt.X, pt.Y} {
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > bound {
				return "x and y must be finite and within the coordinate bound"
			}
		}
	}
	return ""
}

// handleGetCanvasLayout returns the caller's own saved card positions for the project, empty when none are saved.
func (rt *Router) handleGetCanvasLayout(w http.ResponseWriter, r *http.Request) {
	userID, _, db, projectID, view, ok := rt.canvasLayoutRequest(w, r)
	if !ok {
		return
	}
	l, _, err := db.GetCanvasLayout(r.Context(), userID, projectID, view)
	if err != nil {
		rt.internalError(w, "api: get canvas layout failed", err, slog.String("id", projectID))
		return
	}
	if len(l.Positions) > 0 {
		visible, err := rt.canvasLayoutVisibleIDs(r, projectID)
		if err != nil {
			rt.internalError(w, "api: canvas layout: visible nodes failed", err, slog.String("id", projectID))
			return
		}
		for id := range l.Positions {
			if !visible[id] {
				delete(l.Positions, id)
			}
		}
	}
	writeJSON(w, http.StatusOK, toCanvasLayoutResource(l))
}

// handlePatchCanvasLayout merges moved cards into the caller's layout. Ids the caller cannot see are dropped,
// so a write can neither store nor confirm a hidden name.
func (rt *Router) handlePatchCanvasLayout(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, db, projectID, view, ok := rt.canvasLayoutRequest(w, r)
	if !ok {
		return
	}
	lim := rt.canvasLayoutLimits(r.Context())
	// The body may carry nulls and unrounded numbers, so it gets twice the stored cap.
	bodyCap := int64(lim.maxBytes) * 2
	if r.ContentLength > bodyCap {
		writeError(w, http.StatusRequestEntityTooLarge, "canvas layout is too large")
		return
	}
	req, ok := decodeJSON[canvasLayoutPatch](w, r, bodyCap, decodeStrict(), decodeSingle(),
		decodeMessage("body must be {positions: {node id: {x, y} or null}}"))
	if !ok {
		return
	}
	if msg := validCanvasLayoutPatch(req, lim.bound); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	visible, err := rt.canvasLayoutVisibleIDs(r, projectID)
	if err != nil {
		// Fail closed: never store ids that were not checked against the caller's graph.
		rt.internalError(w, "api: canvas layout: visible nodes failed", err, slog.String("id", projectID))
		return
	}
	m := store.CanvasLayoutMerge{
		Set: map[string]store.CanvasPoint{}, Keep: func(id string) bool { return visible[id] },
		MaxNodes: lim.maxNodes, MaxBytes: lim.maxBytes, Now: time.Now().UTC().Format(time.RFC3339),
	}
	for id, pt := range req.Positions {
		if pt == nil {
			m.Remove = append(m.Remove, id)
		} else if visible[id] {
			m.Set[id] = store.CanvasPoint{X: pt.X, Y: pt.Y}
		}
	}
	l, err := db.MergeCanvasLayout(r.Context(), userID, projectID, view, m)
	if errors.Is(err, store.ErrCanvasLayoutTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "canvas layout is too large, reset it or place fewer cards")
		return
	}
	if err != nil {
		rt.internalError(w, "api: save canvas layout failed", err, slog.String("id", projectID))
		return
	}
	rt.recordAccountAction(r, userID, viaSession, canvasLayoutEventUpdated, http.StatusOK)
	writeJSON(w, http.StatusOK, toCanvasLayoutResource(l))
}

// handleDeleteCanvasLayout forgets the caller's saved positions for the view so the Canvas lays itself out again.
func (rt *Router) handleDeleteCanvasLayout(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, db, projectID, view, ok := rt.canvasLayoutRequest(w, r)
	if !ok {
		return
	}
	if err := db.DeleteCanvasLayout(r.Context(), userID, projectID, view); err != nil {
		rt.internalError(w, "api: reset canvas layout failed", err, slog.String("id", projectID))
		return
	}
	rt.recordAccountAction(r, userID, viaSession, canvasLayoutEventReset, http.StatusOK)
	writeJSON(w, http.StatusOK, toCanvasLayoutResource(store.CanvasLayout{View: view}))
}
