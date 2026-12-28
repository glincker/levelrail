package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/nodeprofile"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxProfileBody    = 1 << 14
	maxProfileTargets = 100
)

type nodeProfileStore interface {
	nodeThresholdStore
	patchSafetyStore
	GetNodeLabels(ctx context.Context, nodeID string) (map[string]string, error)
	SetNodeLabels(ctx context.Context, nodeID string, labels map[string]string) error
	GetNodeGuardrails(ctx context.Context, nodeID string) (store.NodeGuardrails, bool, error)
	SetNodeGuardrails(ctx context.Context, g store.NodeGuardrails, now time.Time) error
}

type nodeProfileTarget struct {
	NodeID  string               `json:"node_id"`
	Name    string               `json:"name"`
	Changes []nodeprofile.Change `json:"changes"`
	Applied bool                 `json:"applied,omitempty"`
	Error   string               `json:"error,omitempty"`
}

type nodeProfileResult struct {
	Fingerprint string              `json:"fingerprint"`
	Targets     []nodeProfileTarget `json:"targets"`
}

type nodeProfileRequest struct {
	Targets     []string `json:"targets"`
	Sections    []string `json:"sections"`
	Fingerprint string   `json:"fingerprint"`
}

func (rt *Router) registerNodeProfileRoutes(mux *http.ServeMux) {
	// ref: d23a5e14046d
	// The settings of a server that can be copied to others.
	mux.HandleFunc("GET /api/v1/nodes/{id}/profile", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeProfile))
	// What copying them onto the chosen servers would change.
	mux.HandleFunc("POST /api/v1/nodes/{id}/profile/preview", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeProfile(false)))
	// Copy them, only if nothing changed since the preview.
	mux.HandleFunc("POST /api/v1/nodes/{id}/profile/apply", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeProfile(true)))
}

func (rt *Router) readNodeProfile(ctx context.Context, st nodeProfileStore, id string) (nodeprofile.Profile, error) {
	var p nodeprofile.Profile
	var err error
	if p.Labels, err = st.GetNodeLabels(ctx, id); err != nil {
		return p, fmt.Errorf("read labels: %w", err)
	}
	o, err := st.GetNodeThresholdOverride(ctx, id)
	if err != nil {
		return p, fmt.Errorf("read thresholds: %w", err)
	}
	p.Thresholds = [3]*int{o.CPUPercent, o.MemoryPercent, o.DiskPercent}
	g, ok, err := st.GetNodeGuardrails(ctx, rt.guardKey(id))
	if err != nil {
		return p, fmt.Errorf("read guardrails: %w", err)
	}
	if ok {
		p.Guardrails = &nodeprofile.Guardrails{AutoClean: g.AutoClean, Values: [8]*float64{
			g.DiskWarnFreePct, g.DiskCritFreePct, g.InodeWarnFreePct, g.InodeCritFreePct,
			g.MemWarnAvailPct, g.MemCritAvailPct, g.SwapWarnUsedPct, g.SwapCritUsedPct,
		}}
	}
	if p.PatchSafety, err = st.PatchSafetyEnabled(ctx, rt.guardKey(id)); err != nil {
		return p, fmt.Errorf("read patch safety: %w", err)
	}
	return p, nil
}

// writeNodeProfile saves only the sections that have a change.
func (rt *Router) writeNodeProfile(ctx context.Context, st nodeProfileStore, id, actor string, p nodeprofile.Profile, changes []nodeprofile.Change) error {
	has := func(section string) bool {
		return slices.ContainsFunc(changes, func(c nodeprofile.Change) bool { return c.Section == section && c.Skipped == "" })
	}
	if has(nodeprofile.SectionLabels) {
		if err := placement.ValidateLabels(p.Labels); err != nil {
			return err
		}
		if err := st.SetNodeLabels(ctx, id, p.Labels); err != nil {
			return fmt.Errorf("save labels: %w", err)
		}
	}
	if has(nodeprofile.SectionThresholds) {
		o := store.NodeThresholdOverride{NodeID: id, CPUPercent: p.Thresholds[0], MemoryPercent: p.Thresholds[1], DiskPercent: p.Thresholds[2]}
		if err := st.SetNodeThresholdOverride(ctx, o); err != nil {
			return fmt.Errorf("save thresholds: %w", err)
		}
	}
	if has(nodeprofile.SectionGuardrails) && p.Guardrails != nil {
		v := p.Guardrails.Values
		g := store.NodeGuardrails{NodeID: rt.guardKey(id), DiskWarnFreePct: v[0], DiskCritFreePct: v[1], InodeWarnFreePct: v[2], InodeCritFreePct: v[3],
			MemWarnAvailPct: v[4], MemCritAvailPct: v[5], SwapWarnUsedPct: v[6], SwapCritUsedPct: v[7], AutoClean: p.Guardrails.AutoClean, UpdatedBy: actor}
		if err := st.SetNodeGuardrails(ctx, g, time.Now()); err != nil {
			return fmt.Errorf("save guardrails: %w", err)
		}
	}
	if has(nodeprofile.SectionPatchSafety) {
		if err := st.SetPatchSafety(ctx, rt.guardKey(id), p.PatchSafety); err != nil {
			return fmt.Errorf("save patch safety: %w", err)
		}
	}
	return nil
}

func (rt *Router) handleGetNodeProfile(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.nodes.(nodeProfileStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "server profiles are not configured on this control plane")
		return
	}
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	p, err := rt.readNodeProfile(r.Context(), st, id)
	if err != nil {
		rt.internalError(w, "api: node profile: read failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (rt *Router) handleNodeProfile(apply bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, ok := rt.nodes.(nodeProfileStore)
		if !ok {
			writeError(w, http.StatusNotImplemented, "server profiles are not configured on this control plane")
			return
		}
		req, ok := decodeJSON[nodeProfileRequest](w, r, maxProfileBody)
		if !ok {
			return
		}
		if len(req.Targets) == 0 || len(req.Targets) > maxProfileTargets {
			writeError(w, http.StatusBadRequest, "choose between 1 and 100 target servers")
			return
		}
		if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusForbidden, "your account may not change every chosen server"), mapRefs(req.Targets, nodeRef)...) {
			return
		}
		sections := req.Sections
		if len(sections) == 0 {
			sections = nodeprofile.Sections()
		}
		for _, s := range sections {
			if !slices.Contains(nodeprofile.Sections(), s) {
				writeError(w, http.StatusBadRequest, "unknown section "+s)
				return
			}
		}
		sourceID := r.PathValue("id")
		if _, err := rt.nodes.GetNode(r.Context(), sourceID); err != nil {
			writeError(w, http.StatusNotFound, "source server not found")
			return
		}
		source, err := rt.readNodeProfile(r.Context(), st, sourceID)
		if err != nil {
			rt.internalError(w, "api: node profile: read source failed", err, slog.String("node_id", sourceID))
			return
		}
		out := nodeProfileResult{Targets: []nodeProfileTarget{}}
		var merged []nodeprofile.Profile
		for _, id := range slices.Compact(slices.Sorted(slices.Values(req.Targets))) {
			if id == sourceID {
				continue
			}
			n, err := rt.nodes.GetNode(r.Context(), id)
			if err != nil {
				writeError(w, http.StatusNotFound, "target server not found: "+id)
				return
			}
			current, err := rt.readNodeProfile(r.Context(), st, id)
			if err != nil {
				rt.internalError(w, "api: node profile: read target failed", err, slog.String("node_id", id))
				return
			}
			next, changes := nodeprofile.Merge(source, current, sections)
			merged = append(merged, next)
			out.Targets = append(out.Targets, nodeProfileTarget{NodeID: id, Name: n.Name, Changes: changes})
		}
		out.Fingerprint = nodeprofile.Fingerprint(out.Targets)
		if apply {
			if req.Fingerprint != out.Fingerprint {
				writeCodedError(w, http.StatusConflict, "preview_stale", "settings changed since the preview, preview again")
				return
			}
			actor := rt.actorForRequest(r)
			for i := range out.Targets {
				t := &out.Targets[i]
				if err := rt.writeNodeProfile(r.Context(), st, t.NodeID, actor, merged[i], t.Changes); err != nil {
					rt.logger.Warn("api: node profile: apply failed", slog.String("node_id", t.NodeID), slog.String("error", err.Error()))
					t.Error = err.Error()
					continue
				}
				t.Applied = true
			}
		}
		writeJSON(w, http.StatusOK, out)
	}
}
