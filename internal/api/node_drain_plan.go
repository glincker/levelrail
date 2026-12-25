package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// drainPlanNode names where an item would go. An empty id is the control host.
type drainPlanNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// drainPlanItem is one app, database, read copy or model on the node and its planned fate.
type drainPlanItem struct {
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	TargetNode *drainPlanNode `json:"target_node"`
	Reason     string         `json:"reason,omitempty"`
	Method     string         `json:"method,omitempty"`
}

type drainPlanResponse struct {
	NodeID string          `json:"node_id"`
	Items  []drainPlanItem `json:"items"`
	Moves  int             `json:"moves"`
	Stays  int             `json:"stays"`
	// Retire is set only with ?retire=true, because it asks the server's agent.
	Retire *nodeRetireCheck `json:"retire,omitempty"`
}

// handleGetDrainPlan previews a drain: where each app and database would move and what cannot.
// It uses the same placer as the real drain and writes nothing.
func (rt *Router) handleGetDrainPlan(w http.ResponseWriter, r *http.Request) {
	// ref: 367d6f67868c
	id := r.PathValue("id")
	ctx := r.Context()
	node, err := rt.nodes.GetNode(ctx, id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: drain plan: look up node failed", err, slog.String("node_id", id))
		return
	}
	targetSpecified := r.URL.Query().Get("target_node_id") != ""
	target := r.URL.Query().Get("target_node_id")
	if targetSpecified {
		if target == id {
			writeError(w, http.StatusBadRequest, "target_node_id must be a different node")
			return
		}
		if err := rt.authorizePlacementTarget(r, target); err != nil {
			switch {
			case errors.Is(err, store.ErrNodeNotFound):
				writeError(w, http.StatusBadRequest, "unknown target_node_id")
			case errors.Is(err, errNodeCordoned):
				writeError(w, http.StatusBadRequest, "target node is cordoned and not accepting new placements")
			default:
				rt.internalError(w, "api: drain plan: validate target failed", err, slog.String("node_id", id))
			}
			return
		}
	}
	names := map[string]string{}
	out := drainPlanResponse{NodeID: id, Items: []drainPlanItem{}}
	add := func(kind, name, to, reason string) {
		item := drainPlanItem{Kind: kind, Name: name, Reason: reason}
		if reason == "" {
			item.TargetNode = &drainPlanNode{ID: to, Name: rt.planNodeName(ctx, names, to)}
			out.Moves++
		} else {
			out.Stays++
		}
		out.Items = append(out.Items, item)
	}
	if rt.multiNode != nil {
		methods := map[string]string{}
		err = rt.planViaExecutor(ctx, id, target, add, methods)
		for i := range out.Items {
			out.Items[i].Method = methods[out.Items[i].Kind+"/"+out.Items[i].Name]
		}
	} else {
		err = rt.planViaPlacer(ctx, id, target, targetSpecified, add)
	}
	if err != nil {
		rt.internalError(w, "api: drain plan failed", err, slog.String("node_id", id))
		return
	}
	if r.URL.Query().Get("retire") == "true" {
		check, err := rt.checkNodeRetire(ctx, node)
		if err != nil {
			rt.internalError(w, "api: node retire check failed", err, slog.String("node_id", id))
			return
		}
		out.Retire = &check
	}
	writeJSON(w, http.StatusOK, out)
}

// planViaExecutor asks the move executor the Drain button runs, in its order, so the plan names the
// same targets. Dry mode skips only the placement decision write.
func (rt *Router) planViaExecutor(ctx context.Context, id, target string, add func(kind, name, to, reason string), methods map[string]string) error {
	e := &moveExecutor{rt: rt, dry: true, leaving: map[string]string{}}
	remaining, err := e.Remaining(ctx, id)
	if err != nil {
		return fmt.Errorf("list resources: %w", err)
	}
	for _, res := range remaining {
		to, err := e.PickTarget(ctx, res, id, target)
		reason, rerr := planReason(err)
		if rerr != nil {
			return fmt.Errorf("pick target for %s %s: %w", res.Kind, res.Name, rerr)
		}
		if reason != "" {
			add(res.Kind, res.Name, "", reason)
			continue
		}
		var method string
		if res.Kind == store.NodeMoveKindDatabase || len(res.Volumes) > 0 {
			if method, err = e.dataMethod(ctx, res.Kind, res.Name, id, to); err != nil {
				return fmt.Errorf("data method for %s %s: %w", res.Kind, res.Name, err)
			}
		}
		add(res.Kind, res.Name, to, "")
		if res.Kind == store.NodeMoveKindDatabase {
			e.leaving[res.Name] = to
		}
		methods[res.Kind+"/"+res.Name] = method
	}
	blocks, err := e.Blocked(ctx, id)
	if err != nil {
		return fmt.Errorf("list blocked: %w", err)
	}
	for _, b := range blocks {
		add(b.Kind, b.Name, "", b.Reason)
	}
	return nil
}

// planViaPlacer is the single node path: the same placer the inline drain uses, never committed.
func (rt *Router) planViaPlacer(ctx context.Context, id, target string, explicit bool, add func(kind, name, to, reason string)) error {
	services, err := rt.apps.ListDesiredServicesByNode(ctx, id)
	if err != nil {
		return fmt.Errorf("list services: %w", err)
	}
	databases, err := rt.databases.ListDesiredDatabasesByNode(ctx, id)
	if err != nil {
		return fmt.Errorf("list databases: %w", err)
	}
	placer := &drainPlacer{rt: rt, fromID: id, explicit: explicit, target: target, dry: true}
	one := func(kind, name string, claim *gpu.Claim, needs placement.Resources) error {
		to, err := placer.next(ctx, claim, drainRef{kind: kind, name: name, needs: needs})
		reason, rerr := planReason(err)
		if rerr != nil {
			return fmt.Errorf("place %s %s: %w", kind, name, rerr)
		}
		if reason != "" {
			add(kind, name, "", reason)
			return nil
		}
		add(kind, name, to, "")
		placer.commit(ctx)
		return nil
	}
	for _, svc := range services {
		var claim *gpu.Claim
		if c, ok := models.ServiceClaim(svc); ok {
			claim = &c
		}
		if err := one(store.NodeMoveKindApp, svc.Name, claim, serviceRequests(svc.Resources, svc.Replicas)); err != nil {
			return err
		}
	}
	for _, d := range databases {
		if err := one(store.NodeMoveKindDatabase, d.Name, nil, placement.Resources{}); err != nil {
			return err
		}
	}
	blocks, err := rt.drainModelBlocks(ctx, id)
	if err != nil {
		return err
	}
	copies, err := rt.drainCopyBlocks(ctx, id)
	if err != nil {
		return err
	}
	for _, b := range append(blocks, copies...) {
		add(b.Kind, b.Name, "", b.Reason)
	}
	return nil
}

// planReason maps the expected "cannot move" outcomes to an operator reason. Anything else is a
// real failure: it is returned so the handler answers 500 and no raw error text reaches the page.
func planReason(err error) (string, error) {
	if err == nil {
		return "", nil
	}
	var noGPU *errNoGPUTarget
	var blocked *nodemove.BlockedError
	switch {
	case errors.As(err, &noGPU):
		return noGPU.reason, nil
	case errors.As(err, &blocked):
		return blocked.Reason, nil
	case errors.Is(err, core.ErrPaused), errors.Is(err, nodemove.ErrPaused):
		return "placement is paused, so nothing is moved automatically", nil
	case errors.Is(err, placement.ErrNoEligibleNode):
		return err.Error(), nil
	default:
		return "", err
	}
}

// planNodeName resolves a node id once per request. An empty id is the control host.
func (rt *Router) planNodeName(ctx context.Context, cache map[string]string, id string) string {
	if id == "" {
		return "control host"
	}
	if n, ok := cache[id]; ok {
		return n
	}
	name := id
	if n, err := rt.nodes.GetNode(ctx, id); err == nil && n.Name != "" {
		name = n.Name
	}
	cache[id] = name
	return name
}
