package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/hostbaseline"
	"github.com/glincker/levelrail/internal/store"
)

type nodeBaselineStore interface {
	nodeBaselineLister
	GetNodeBaseline(ctx context.Context, nodeID string) (store.NodeBaseline, error)
	AcceptNodeBaseline(ctx context.Context, nodeID, revision, by string, at time.Time) error
}

type nodeBaselineSectionResource struct {
	Section string `json:"section"`
	// Readable is false when the latest snapshot could not read this section.
	Readable bool `json:"readable"`
	// KeepsPrevious means accepting leaves the earlier accepted copy of this section.
	KeepsPrevious bool     `json:"keeps_previous,omitempty"`
	Added         []string `json:"added,omitempty"`
	Removed       []string `json:"removed,omitempty"`
	Changed       []string `json:"changed,omitempty"`
	// Details holds old and new facts of changed entries that have them.
	Details []hostbaseline.ItemDetail `json:"details,omitempty"`
}

type nodeBaselineResource struct {
	NodeID     string     `json:"node_id"`
	SnapshotAt time.Time  `json:"snapshot_at"`
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
	AcceptedBy string     `json:"accepted_by,omitempty"`
	// Revision covers the snapshot and the accepted copy, so an accept matches what was shown.
	Revision string                        `json:"revision"`
	Pending  bool                          `json:"pending"`
	Sections []nodeBaselineSectionResource `json:"sections"`
}

func toNodeBaselineResource(b store.NodeBaseline) nodeBaselineResource {
	// ref: da55eb2d16c6
	res := nodeBaselineResource{
		NodeID: b.NodeID, SnapshotAt: b.SnapshotAt, AcceptedBy: b.AcceptedBy,
		Revision: b.Revision, Sections: []nodeBaselineSectionResource{},
	}
	if b.Accepted != nil {
		res.AcceptedAt = &b.AcceptedAt
	}
	// A section never accepted is compared with an empty one, so every item in it is listed.
	before := store.NodeSnapshot{}
	for name, s := range b.Snapshot {
		if s.Known {
			before[name] = store.NodeBaselineSection{Known: true, Data: json.RawMessage(`{}`)}
		}
	}
	maps.Copy(before, b.Accepted)
	diffs := map[string]hostbaseline.SectionDiff{}
	for _, d := range hostbaseline.Diff(before, b.Snapshot) {
		diffs[d.Section] = d
	}
	names := slices.Collect(maps.Keys(before))
	names = slices.AppendSeq(names, maps.Keys(b.Snapshot))
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		d := diffs[name]
		s := nodeBaselineSectionResource{Section: name, Readable: b.Snapshot[name].Known, Added: d.Added, Removed: d.Removed, Changed: d.Changed, Details: d.Details}
		s.KeepsPrevious = !s.Readable && b.Accepted[name].Known
		if s.Readable && (!b.Accepted[name].Known || len(d.Added)+len(d.Removed)+len(d.Changed) > 0) {
			res.Pending = true
		}
		res.Sections = append(res.Sections, s)
	}
	return res
}

// loadNodeBaseline gates on an instance admin and reads one server's row, writing the refusal itself.
func (rt *Router) loadNodeBaseline(w http.ResponseWriter, r *http.Request) (nodeBaselineStore, store.NodeBaseline, bool) {
	abilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: node baseline: read abilities failed", err)
		return nil, store.NodeBaseline{}, false
	}
	if !rt.isInstanceAdmin(r, abilities) {
		writeError(w, http.StatusForbidden, "only an instance admin may read or accept a server baseline")
		return nil, store.NodeBaseline{}, false
	}
	bs, ok := rt.nodes.(nodeBaselineStore)
	if !ok {
		writeError(w, http.StatusNotFound, "this server has no snapshot yet")
		return nil, store.NodeBaseline{}, false
	}
	id := r.PathValue("id")
	if id == NodeGuardrailLocalID {
		id = rt.localBaselineID(r.Context(), bs)
	}
	b, err := bs.GetNodeBaseline(r.Context(), id)
	if errors.Is(err, store.ErrNodeBaselineNotFound) {
		writeError(w, http.StatusNotFound, "this server has no snapshot yet")
		return nil, store.NodeBaseline{}, false
	}
	if err != nil {
		rt.internalError(w, "api: get node baseline failed", err, slog.String("node_id", id))
		return nil, store.NodeBaseline{}, false
	}
	return bs, b, true
}

// localBaselineID finds the row of this server when it has no node record and is addressed as "local".
func (rt *Router) localBaselineID(ctx context.Context, bs nodeBaselineStore) string {
	if rt.localNodeID != "" {
		return rt.localNodeID
	}
	rows, err := bs.ListNodeBaselines(ctx)
	if err != nil || len(rows) != 1 {
		return NodeGuardrailLocalID
	}
	if _, err := rt.nodes.GetNode(ctx, rows[0].NodeID); !errors.Is(err, store.ErrNodeNotFound) {
		return NodeGuardrailLocalID
	}
	return rows[0].NodeID
}

// handleGetNodeBaseline returns a server's latest snapshot compared with the accepted one.
func (rt *Router) handleGetNodeBaseline(w http.ResponseWriter, r *http.Request) {
	_, b, ok := rt.loadNodeBaseline(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toNodeBaselineResource(b))
}

type acceptNodeBaselineRequest struct {
	Revision string `json:"revision"`
}

// handleAcceptNodeBaseline makes the shown snapshot the baseline that drift is reported against.
func (rt *Router) handleAcceptNodeBaseline(w http.ResponseWriter, r *http.Request) {
	var req acceptNodeBaselineRequest
	if !decodeReqLimit(w, r, &req, stepUpBodyLimit) {
		return
	}
	bs, b, ok := rt.loadNodeBaseline(w, r)
	if !ok {
		return
	}
	const changed = "the snapshot or the accepted baseline changed, review it again"
	if req.Revision != b.Revision {
		writeError(w, http.StatusConflict, changed)
		return
	}
	err := bs.AcceptNodeBaseline(r.Context(), b.NodeID, b.Revision, rt.accessActor(r).name, time.Now())
	if errors.Is(err, store.ErrNodeBaselineChanged) {
		writeError(w, http.StatusConflict, changed)
		return
	}
	if err != nil {
		rt.internalError(w, "api: accept node baseline failed", err, slog.String("node_id", b.NodeID))
		return
	}
	after, err := bs.GetNodeBaseline(r.Context(), b.NodeID)
	if err != nil {
		rt.internalError(w, "api: get accepted node baseline failed", err, slog.String("node_id", b.NodeID))
		return
	}
	writeJSON(w, http.StatusOK, toNodeBaselineResource(after))
}
