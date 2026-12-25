package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// drainBlocked is an app a drain could not move.
type drainBlocked struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// drainPlacer resolves the destination of each resource in one drain: the
// explicit target when given, else simple spread scheduling. GPU claims
// are checked against free GPUs, and a claim is reserved only once the
// caller confirms the move with commit.
type drainPlacer struct {
	rt       *Router
	fromID   string
	explicit bool
	target   string
	// dry is a preview: capacity is still counted between items, but no
	// placement decision is written.
	dry bool

	loaded     bool
	nodes      []store.Node
	cands      []placement.Candidate
	counts     map[string]int
	planner    *gpuPlanner
	autoPlaced bool
	pending    func(context.Context)
}

// commit records the last next() pick as occupied. Call it only after the
// placement update succeeded, so a failed move holds no capacity.
func (p *drainPlacer) commit(ctx context.Context) {
	if p.pending != nil {
		p.pending(ctx)
		p.pending = nil
	}
}

func (p *drainPlacer) load(ctx context.Context) error {
	if p.loaded {
		return nil
	}
	inv, err := p.rt.loadPlacementInventory(ctx)
	if err != nil {
		return err
	}
	cands, err := p.rt.candidatesFrom(ctx, inv)
	if err != nil {
		return err
	}
	planner, err := p.rt.newGPUPlanner(ctx)
	if err != nil {
		return err
	}
	p.nodes, p.counts, p.cands, p.planner, p.loaded = inv.nodes, inv.counts, cands, planner, true
	return nil
}

// drainRef names the resource being placed and what it asks for.
type drainRef struct {
	kind  string
	name  string
	needs placement.Resources
}

// next returns the node for one resource. claim is nil unless the
// resource asks for GPUs; a *errNoGPUTarget means it must stay put. A
// resource no node has room for returns an error naming each shortfall.
func (p *drainPlacer) next(ctx context.Context, claim *gpu.Claim, ref drainRef) (string, error) {
	p.pending = nil
	if claim != nil && p.rt.models != nil {
		return p.nextGPU(ctx, *claim)
	}
	if p.explicit {
		return p.target, p.rt.checkImageArch(ctx, ref.kind, ref.name, p.target)
	}
	if !p.rt.autoPlacementEnabled {
		return "", p.rt.checkImageArch(ctx, ref.kind, ref.name, "")
	}
	if err := p.load(ctx); err != nil {
		return "", err
	}
	cands, req, err := p.rt.ruledRequest(ctx, ref.kind, ref.name, p.cands, placement.Request{Exclude: p.fromID, Needs: ref.needs, Policy: p.rt.currentPlacementPolicy(ctx)})
	if err != nil {
		return "", err
	}
	d, err := core.PlanDrain(ctx, ref.kind, ref.name, cands, req)
	if err != nil {
		if !errors.Is(err, core.ErrPaused) && p.rt.controlHostCanTake(ctx, ref.kind, ref.name, p.fromID) {
			return "", nil
		}
		if errors.Is(err, core.ErrPaused) || d.CapacityBlocked() {
			return "", err
		}
		return "", p.rt.checkImageArch(ctx, ref.kind, ref.name, "")
	}
	picked := d.NodeID
	p.pending = func(ctx context.Context) {
		p.counts[picked]++
		p.autoPlaced = true
		for i := range p.cands {
			if p.cands[i].ID == picked {
				p.cands[i].Load++
				p.cands[i].Requested = p.cands[i].Requested.Add(ref.needs)
			}
		}
		if !p.dry {
			p.rt.recordPlacement(ctx, ref.kind, ref.name, placementTriggerDrain, d)
		}
	}
	return picked, nil
}

func (p *drainPlacer) nextGPU(ctx context.Context, claim gpu.Claim) (string, error) {
	if err := p.load(ctx); err != nil {
		return "", err
	}
	var (
		target string
		auto   bool
		err    error
	)
	switch {
	case p.explicit:
		if fitErr := p.planner.fit(p.target, claim); fitErr != nil {
			return "", &errNoGPUTarget{reason: "no GPU node available (" + p.planner.label(p.target) + ": " + fitErr.Error() + ")"}
		}
		target = p.target
	case !p.rt.autoPlacementEnabled:
		if fitErr := p.planner.fit("", claim); fitErr != nil {
			return "", &errNoGPUTarget{reason: "no GPU node available (" + p.planner.label("") + ": " + fitErr.Error() + ")"}
		}
	default:
		target, err = p.planner.spread(p.nodes, p.counts, p.fromID, claim)
		if err != nil {
			return "", err
		}
		auto = true
	}
	p.pending = func(context.Context) {
		if auto {
			p.counts[target]++
			p.autoPlaced = p.autoPlaced || target != ""
		}
		p.planner.reserve(target, claim)
	}
	return target, nil
}

// drainModelBlocks lists models pinned to the node: a model has no move
// operation, so a drain reports them instead of dropping them silently.
func (rt *Router) drainModelBlocks(ctx context.Context, nodeID string) ([]drainBlocked, error) {
	if rt.models == nil {
		return nil, nil
	}
	views, err := rt.models.List(ctx)
	if err != nil {
		rt.logger.Error("api: drain node: list models failed", "error", err.Error(), "node_id", nodeID)
		return nil, fmt.Errorf("list models: %w", err)
	}
	var out []drainBlocked
	for _, v := range views {
		if v.Model.NodeID == nodeID && !v.Model.Deleting {
			out = append(out, drainBlocked{Kind: "model", Name: v.Model.Name, Reason: "models cannot be moved; delete it and deploy it on another GPU node with --node"})
		}
	}
	return out, nil
}

// drainKindCopy is a read copy of a database whose primary runs on another node.
const drainKindCopy = "database_copy"

// drainCopyBlocks lists read copies on the node: a copy is rebuilt from its primary, never moved,
// so a drain names it instead of leaving it behind silently.
func (rt *Router) drainCopyBlocks(ctx context.Context, nodeID string) ([]drainBlocked, error) {
	l, ok := rt.databases.(interface {
		ListReplicaDatabaseCopies(ctx context.Context) ([]store.DatabaseCopy, error)
	})
	if !ok {
		return nil, nil
	}
	copies, err := l.ListReplicaDatabaseCopies(ctx)
	if err != nil {
		return nil, fmt.Errorf("list database copies: %w", err)
	}
	var out []drainBlocked
	for _, c := range copies {
		if rt.onNode(c).NodeID == nodeID {
			out = append(out, drainBlocked{Kind: drainKindCopy, Name: c.DatabaseName, Reason: "read copies cannot be moved; add a copy on another server first if you still need one, then remove this one"})
		}
	}
	return out, nil
}

// databaseMoveBlock refuses, before anything stops, a database whose data must not be copied now:
// an unfinished branch, one with read copies, or one being upgraded.
func (rt *Router) databaseMoveBlock(ctx context.Context, name string) error {
	if s, ok := rt.databases.(branchAPIStore); ok {
		b, err := s.GetDatabaseBranch(ctx, name)
		switch {
		case errors.Is(err, store.ErrDatabaseBranchNotFound):
		case err != nil:
			return fmt.Errorf("check branch state of database %q: %w", name, err)
		case !dbbranch.Reachable(b.State):
			return nodemove.Permanent(fmt.Errorf("branch %q is %s and not available yet", name, b.State))
		}
	}
	if s, ok := rt.databases.(databasePromoteStore); ok {
		// The store keeps a fenced writer on its node, so a move would stop it only to roll back.
		f, err := s.GetDatabaseFence(ctx, name)
		if err != nil {
			return fmt.Errorf("check copies of database %q: %w", name, err)
		}
		if f != nil && f.Replicas > 0 {
			return nodemove.Permanent(fmt.Errorf("database %q cannot be moved: %s", name, databaseHasCopiesMessage))
		}
		if f != nil {
			return nodemove.Permanent(fmt.Errorf("database %q cannot be moved: a read copy was promoted before, which ties its writer to this server; back it up and restore it on another server", name))
		}
	}
	if s, ok := rt.databases.(interface {
		ListActiveDBUpgradeRuns(ctx context.Context) ([]store.DBUpgradeRun, error)
		ListRunningMajorUpgrades(ctx context.Context) ([]store.MajorUpgrade, error)
	}); ok {
		runs, err := s.ListActiveDBUpgradeRuns(ctx)
		if err != nil {
			return fmt.Errorf("check upgrades of database %q: %w", name, err)
		}
		major, err := s.ListRunningMajorUpgrades(ctx)
		if err != nil {
			return fmt.Errorf("check upgrades of database %q: %w", name, err)
		}
		if slices.ContainsFunc(runs, func(u store.DBUpgradeRun) bool { return u.DatabaseName == name }) ||
			slices.ContainsFunc(major, func(u store.MajorUpgrade) bool { return u.DatabaseName == name }) {
			return nodemove.Permanent(fmt.Errorf("an upgrade is running on database %q: wait for it to finish or cancel it, then move it", name))
		}
	}
	return nil
}

// drainGroup is what must end up on one server with a resource. Without the mesh an app only
// reaches databases beside it, so an app and its databases leave together or stay together.
type drainGroup struct {
	// members are the linked resources still on the source.
	members []nodemove.Resource
	// pins are the servers linked databases already moved to.
	pins []string
}

// databaseNode is where the database runs, or will run once the preview's earlier moves are done.
func (e *moveExecutor) databaseNode(db *store.DesiredDatabase) string {
	if to, ok := e.leaving[db.Name]; ok {
		return to
	}
	return db.NodeID
}

func (e *moveExecutor) drainGroup(ctx context.Context, res nodemove.Resource, from string) (drainGroup, error) {
	var g drainGroup
	if e.meshEnabled() {
		return g, nil
	}
	services, err := e.rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return g, fmt.Errorf("list apps: %w", err)
	}
	seen := map[string]bool{res.Kind + "/" + res.Name: true}
	// linked holds the databases still on the source, the only ones that pull in further apps.
	linked := map[string]bool{}
	visit := func(name string) error {
		key := store.NodeMoveKindDatabase + "/" + name
		if linked[name] || (seen[key] && name != res.Name) {
			return nil
		}
		db, err := e.rt.databases.GetDesiredDatabase(ctx, name)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		if node := e.databaseNode(db); !e.sameNode(node, from) {
			if !slices.ContainsFunc(g.pins, func(p string) bool { return e.sameNode(p, node) }) {
				g.pins = append(g.pins, node)
			}
			return nil
		}
		linked[name] = true
		if !seen[key] {
			seen[key] = true
			g.members = append(g.members, nodemove.Resource{Kind: store.NodeMoveKindDatabase, Name: name, Volumes: databaseVolumes(*db)})
		}
		return nil
	}
	if res.Kind == store.NodeMoveKindDatabase {
		linked[res.Name] = true
	}
	done := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for i := range services {
			svc := &services[i]
			refs := serviceDatabaseRefs(svc)
			key := store.NodeMoveKindApp + "/" + svc.Name
			if done[svc.Name] || !e.sameNode(svc.NodeID, from) ||
				(!seen[key] && !slices.ContainsFunc(refs, func(n string) bool { return linked[n] })) {
				continue
			}
			done[svc.Name], changed = true, true
			if !seen[key] {
				seen[key] = true
				volumes, err := e.rt.volumesToMove(ctx, *svc)
				if err != nil {
					return g, err
				}
				g.members = append(g.members, nodemove.Resource{Kind: store.NodeMoveKindApp, Name: svc.Name, Volumes: volumes})
			}
			for _, name := range refs {
				if err := visit(name); err != nil {
					return g, err
				}
			}
		}
	}
	return g, nil
}

// groupFits refuses a move while anything linked to it could not follow to the same target.
func (e *moveExecutor) groupFits(ctx context.Context, res nodemove.Resource, g drainGroup, from, to string) error {
	leaving := map[string]string{}
	maps.Copy(leaving, e.leaving)
	for _, m := range append([]nodemove.Resource{res}, g.members...) {
		if m.Kind == store.NodeMoveKindDatabase {
			leaving[m.Name] = to
		}
	}
	for _, m := range g.members {
		_, err := e.pickTarget(ctx, m, drainGroup{pins: []string{to}}, from, "")
		if err == nil {
			err = e.preflightFor(ctx, m, from, to, leaving)
		}
		if err == nil {
			continue
		}
		var blocked *nodemove.BlockedError
		if !errors.As(err, &blocked) && !nodemove.IsPermanent(err) {
			err = e.uncheckedBlock(m, err)
		}
		return &nodemove.BlockedError{Reason: fmt.Sprintf("%s %q is linked to it and has to move with it without mesh networking (APP_MESH_ENABLED=1), but: %s", m.Kind, m.Name, err.Error())}
	}
	return nil
}

// refuseDrainDenied answers 403 unless the caller of a drain passes the move route checks of every
// database on the node, movable now or not, because one may become movable while the drain runs.
func (rt *Router) refuseDrainDenied(w http.ResponseWriter, r *http.Request, nodeID string) bool {
	denied, err := rt.drainDenials(r, nodeID)
	if err != nil {
		rt.internalError(w, "api: drain node: check databases failed", err, slog.String("node_id", nodeID))
		return true
	}
	if len(denied) > 0 {
		writeJSON(w, http.StatusForbidden, projectLifecycleRefusal{
			apiError: apiError{Error: "you are not allowed to move every database on this server"}, Denied: denied,
		})
	}
	return len(denied) > 0
}

func (rt *Router) drainDenials(r *http.Request, nodeID string) ([]projectLifecycleDenial, error) {
	ctx := r.Context()
	remaining, err := rt.moveExec().Remaining(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list resources: %w", err)
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	c, err := rt.newRefCaller(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	// Not refAllowed: it refuses an unfinished masked copy to everyone. That is a state the move
	// refuses by itself, and here it would hide whether the caller may move the database.
	actor.allowed = func(ctx context.Context, ability string, ref resourceRef) (bool, error) {
		allowed, hidden, err := rt.authorizeResourceInEnvironment(ctx, c.principalType, c.principalID, c.abilities, c.policies, ability, string(ref.kind)+":"+ref.id)
		return allowed && !hidden, err
	}
	var denied []projectLifecycleDenial
	for _, res := range remaining {
		if res.Kind != store.NodeMoveKindDatabase {
			continue
		}
		it := sleepBulkItem{Kind: res.Kind, Name: res.Name, Reasons: []sleepBulkReason{}}
		ok, err := rt.authorizeItemRoute(ctx, actor, AbilityRoot, "POST /api/v1/databases/{name}/move", &it)
		if err != nil {
			return nil, fmt.Errorf("database %q: %w", res.Name, err)
		}
		if ok {
			continue
		}
		d := projectLifecycleDenial{Kind: res.Kind, Name: res.Name, Status: it.Status, Reasons: it.Reasons}
		if it.Status == bulkNotFound {
			d.Name = ""
		}
		denied = append(denied, d)
	}
	return denied, nil
}
