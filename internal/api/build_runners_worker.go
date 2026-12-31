package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/buildrunners"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

const (
	elasticActorID = "build-runners"
	// elasticMinInterval matches the floor of the interval setting, so a missing value never spins.
	elasticMinInterval = 10 * time.Second
	elasticEventRing   = 100
	elasticRoleBuild   = "build"
)

// Event kinds the worker records in the audit log as build_runners.<kind>.
const (
	elasticEvWouldProvision = "would_provision"
	elasticEvWouldDestroy   = "would_destroy"
	elasticEvProvision      = "provision"
	elasticEvDestroy        = "destroy"
	elasticEvCancelled      = "destroy_cancelled"
	elasticEvRefused        = "refused"
	elasticEvOrphan         = "orphan"
	elasticEvError          = "error"
)

// elasticEvent is one worker decision, kept for the preview and written to the audit log.
type elasticEvent struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	Arch     string    `json:"arch,omitempty"`
	RunnerID string    `json:"runner_id,omitempty"`
	Reason   string    `json:"reason,omitempty"`
}

// elasticWorker turns build demand into short lived runners and removes idle ones.
type elasticWorker struct {
	rt *Router
	// mu makes a tick single flight inside this process; the pending unique index covers other replicas.
	mu        sync.Mutex
	failures  int
	nextAt    time.Time
	announced map[string]bool
	// misses counts consecutive ticks a ready row's node was absent from a successful read.
	misses map[string]int

	evMu   sync.Mutex
	events []elasticEvent
}

func (rt *Router) elasticBuildWorker() *elasticWorker {
	rt.elasticWorkerOnce.Do(func() { rt.elasticWorker = &elasticWorker{rt: rt, announced: map[string]bool{}} })
	return rt.elasticWorker
}

// RunElasticBuildRunners ticks until ctx ends and returns at once. With the module off a tick only tears down leftover elastic runners.
func (rt *Router) RunElasticBuildRunners(ctx context.Context) {
	if rt.nodeProvisions == nil || rt.nodes == nil {
		return
	}
	w := rt.elasticBuildWorker()
	footprint.AfterVar(ctx, 0, w.interval, func(ctx context.Context) {
		w.tick(ctx, time.Now())
		// Servers whose delete is not finished are followed up here too, so nobody has to open the page for it.
		rt.followUpServerDeletes(ctx)
	})
}

// followUpServerDeletes has its own recover: this loop runs outside any request, so a panic would end the control plane.
func (rt *Router) followUpServerDeletes(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			rt.logger.Error("api: node provision: follow up of server deletes panicked", slog.Any("panic", r))
		}
	}()
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		rt.logger.Warn("api: node provision: list for the follow up failed", slog.String("error", err.Error()))
		return
	}
	rt.reconcileStaleNodeProvisions(ctx, rows)
}

func (w *elasticWorker) interval(ctx context.Context) time.Duration {
	rs := w.rt.RuntimeSettings()
	if rs == nil {
		return elasticMinInterval
	}
	if d := time.Duration(rs.Int(ctx, KeyElasticRunnersInterval)) * time.Second; d >= elasticMinInterval {
		return d
	}
	return elasticMinInterval
}

func (w *elasticWorker) settingDuration(ctx context.Context, key string) time.Duration {
	if rs := w.rt.RuntimeSettings(); rs != nil {
		return time.Duration(rs.Int(ctx, key)) * time.Second
	}
	return 0
}

// recent returns the latest decisions, newest last.
func (w *elasticWorker) recent() []elasticEvent {
	w.evMu.Lock()
	defer w.evMu.Unlock()
	return append([]elasticEvent{}, w.events...)
}

func (w *elasticWorker) record(ctx context.Context, e elasticEvent, status int) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	w.evMu.Lock()
	if len(w.events) >= elasticEventRing {
		w.events = append(w.events[:0], w.events[1:]...)
	}
	w.events = append(w.events, e)
	w.evMu.Unlock()
	rt := w.rt
	rt.logger.Info("api: elastic build runners", slog.String("event", e.Kind), slog.String("runner_id", e.RunnerID), slog.String("arch", e.Arch))
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	detail, _ := json.Marshal(e)
	entry := store.AuditEntry{
		ID: id, CreatedAt: store.FormatAuditTime(e.At), ActorType: auditActorSystem, ActorID: elasticActorID, ActorName: "build runners",
		Ability: AbilityRoot, Method: http.MethodPost, Path: "/api/v1/builds/runners/elastic", StatusCode: status,
		ClientKind: "system", Action: "build_runners." + e.Kind, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: save elastic runner audit failed", slog.String("error", err.Error()))
	}
}

// once records an event only the first tick its key appears, so a standing plan does not flood the log.
func (w *elasticWorker) once(ctx context.Context, seen map[string]bool, key string, e elasticEvent, status int) {
	seen[key] = true
	if w.announced[key] {
		return
	}
	w.record(ctx, e, status)
}

func (w *elasticWorker) backoff(ctx context.Context, now time.Time, reason string) {
	w.failures++
	base := w.interval(ctx)
	limit := w.settingDuration(ctx, KeyElasticRunnersBackoffMax)
	wait := base
	for i := 1; i < w.failures && wait < limit; i++ {
		wait *= 2
	}
	if limit > 0 && wait > limit {
		wait = limit
	}
	w.nextAt = now.Add(wait)
	w.rt.logger.Warn("api: elastic build runners backing off", slog.Int("failures", w.failures), slog.Duration("wait", wait), slog.String("reason", reason))
}

func (w *elasticWorker) tick(ctx context.Context, now time.Time) {
	if !w.mu.TryLock() {
		return
	}
	defer w.mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			w.rt.logger.Error("api: elastic build runners tick panicked", slog.Any("panic", r))
			w.backoff(ctx, now, "panic")
			w.record(ctx, elasticEvent{Kind: elasticEvError, Reason: "the worker tick failed and will retry after a delay"}, http.StatusInternalServerError)
		}
	}()
	rs := w.rt.RuntimeSettings()
	if rs == nil {
		return
	}
	if !rs.Bool(ctx, KeyElasticRunnersEnabled) {
		w.teardownOnly(ctx, now)
		return
	}
	caps, view := w.rt.elasticCaps(ctx)
	facts := w.rt.gatherElasticFacts(ctx, now)
	caps.SpentMonthUSD, caps.PriceBySize = facts.spend+facts.projected, facts.prices
	var demands []buildrunners.Demand
	if w.rt.elasticDemand != nil {
		demands = w.rt.elasticDemand.ElasticDemands(ctx)
	}
	plan := buildrunners.Decide(demands, facts.runners, caps, now)
	// The enroll timeout deletes a server that never joined, so it runs even in dry run or backoff.
	w.refreshPending(ctx, facts)
	seen := map[string]bool{}
	if view.DryRun {
		w.dryRun(ctx, plan, facts, now, seen)
	} else if now.Before(w.nextAt) {
		w.rt.logger.Info("api: elastic build runners waiting out a backoff", slog.Time("until", w.nextAt))
	} else {
		w.live(ctx, plan, facts, now, seen)
	}
	w.sweep(ctx, view.DryRun, facts, now, seen)
	w.announced = seen
}

// teardownOnly runs with the module off: it removes idle or orphaned elastic runners so they stop billing, and never creates anything.
func (w *elasticWorker) teardownOnly(ctx context.Context, now time.Time) {
	rt := w.rt
	if rt.nodeProvisions == nil {
		return
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return
	}
	has := false
	for _, p := range rows {
		if p.Elastic {
			has = true
			break
		}
	}
	if !has {
		w.announced = map[string]bool{}
		return
	}
	facts := rt.elasticFactsFromRows(ctx, now, rows, false)
	w.refreshPending(ctx, facts)
	_, view := rt.elasticCaps(ctx)
	// No demands and no cap on creation: the plan can only hold destroys.
	plan := buildrunners.Decide(nil, facts.runners, buildrunners.Caps{IdleTTL: time.Duration(view.IdleTTLSeconds) * time.Second}, now)
	plan.Provisions = nil
	seen := map[string]bool{}
	// Dry run only withholds creates, so a runner left behind by a switched off module still stops billing.
	if now.Before(w.nextAt) {
		w.rt.logger.Info("api: elastic build runners waiting out a backoff", slog.Time("until", w.nextAt))
	} else {
		w.ensureLabels(ctx, facts)
		for _, d := range w.destroyCandidates(ctx, plan, facts, now) {
			if ctx.Err() != nil {
				break
			}
			w.destroy(ctx, d, now)
		}
	}
	w.sweep(ctx, false, facts, now, seen)
	w.announced = seen
}

func (w *elasticWorker) dryRun(ctx context.Context, plan buildrunners.Plan, facts elasticFacts, now time.Time, seen map[string]bool) {
	for _, p := range plan.Provisions {
		w.once(ctx, seen, "p:"+p.Arch, elasticEvent{At: now, Kind: elasticEvWouldProvision, Arch: p.Arch,
			Reason: fmt.Sprintf("size %s in %s, %.2f USD a month, for %s demand", p.Size, p.Region, p.MonthlyUSD, p.Kind)}, http.StatusOK)
	}
	// A destroy already started is finished, not previewed: dry run only holds back new decisions.
	halfDone := facts
	halfDone.rows = maps.Clone(facts.rows)
	maps.DeleteFunc(halfDone.rows, func(_ string, p store.NodeProvision) bool { return p.Status != store.NodeProvisionStatusDestroying })
	w.ensureLabels(ctx, halfDone)
	for _, d := range w.destroyCandidates(ctx, plan, facts, now) {
		if facts.rows[d.RunnerID].Status == store.NodeProvisionStatusDestroying {
			if ctx.Err() == nil && !now.Before(w.nextAt) {
				w.destroy(ctx, d, now)
			}
			continue
		}
		w.once(ctx, seen, "d:"+d.RunnerID, elasticEvent{At: now, Kind: elasticEvWouldDestroy, Arch: d.Arch, RunnerID: d.RunnerID, Reason: d.Reason}, http.StatusOK)
	}
}

// destroyCandidates adds idle runners this worker already cordoned, which the planner skips, so a crash between cordon and delete resumes.
func (w *elasticWorker) destroyCandidates(ctx context.Context, plan buildrunners.Plan, facts elasticFacts, now time.Time) []buildrunners.Destroy {
	out := append([]buildrunners.Destroy{}, plan.Destroys...)
	have := map[string]bool{}
	for _, d := range out {
		have[d.RunnerID] = true
	}
	ttl := w.settingDuration(ctx, KeyElasticRunnersIdleTTL)
	for _, r := range facts.runners {
		p := facts.rows[r.ID]
		resumable := p.Status == store.NodeProvisionStatusDestroying || (p.Status == store.NodeProvisionStatusReady && r.Cordoned)
		if have[r.ID] || !resumable || r.ActiveBuilds > 0 || ttl <= 0 {
			continue
		}
		if p.Status == store.NodeProvisionStatusReady && (r.IdleSince.IsZero() || now.Sub(r.IdleSince) < ttl) {
			continue
		}
		out = append(out, buildrunners.Destroy{RunnerID: r.ID, Arch: r.Arch, Reason: "resuming a destroy that was cordoned before"})
	}
	return out
}

func (w *elasticWorker) live(ctx context.Context, plan buildrunners.Plan, facts elasticFacts, now time.Time, seen map[string]bool) {
	w.ensureLabels(ctx, facts)
	for _, r := range plan.Refusals {
		w.once(ctx, seen, "r:"+r.Arch+r.Code, elasticEvent{At: now, Kind: elasticEvRefused, Arch: r.Arch, Reason: r.Code + ": " + r.Reason}, http.StatusConflict)
	}
	// Destroys first so a slot is freed before a create asks for one.
	for _, d := range w.destroyCandidates(ctx, plan, facts, now) {
		if ctx.Err() != nil {
			return
		}
		w.destroy(ctx, d, now)
	}
	for _, p := range plan.Provisions {
		if ctx.Err() != nil {
			return
		}
		w.create(ctx, p, now, seen)
	}
}

// refreshPending advances unfinished elastic rows, since nothing else polls them: enroll, role and the enroll timeout all run there.
func (w *elasticWorker) refreshPending(ctx context.Context, facts elasticFacts) {
	for _, p := range facts.rows {
		if !nodeProvisionSettled(p.Status) {
			w.rt.refreshNodeProvision(ctx, p)
		}
	}
}

// ensureLabels tags enrolled elastic nodes; a destroy later requires this tag next to the row.
// It adds the one label on top of a fresh read and never writes when that read fails.
func (w *elasticWorker) ensureLabels(ctx context.Context, facts elasticFacts) {
	rt := w.rt
	if rt.multiNode == nil || !facts.labelsKnown {
		return
	}
	for _, p := range facts.rows {
		taggable := p.Status == store.NodeProvisionStatusReady || p.Status == store.NodeProvisionStatusDestroying
		if !taggable || p.NodeID == "" {
			continue
		}
		if facts.labels[p.NodeID][elasticLabelKey] == elasticLabelValue {
			continue
		}
		cur, err := rt.multiNode.store.GetNodeLabels(ctx, p.NodeID)
		if err != nil {
			rt.logger.Warn("api: elastic runner label read failed", slog.String("node_id", p.NodeID), slog.String("error", err.Error()))
			continue
		}
		next := map[string]string{}
		for k, v := range cur {
			next[k] = v
		}
		next[elasticLabelKey] = elasticLabelValue
		if err := rt.multiNode.store.SetNodeLabels(ctx, p.NodeID, next); err != nil {
			rt.logger.Warn("api: elastic runner label failed", slog.String("node_id", p.NodeID), slog.String("error", err.Error()))
		}
	}
}

func (w *elasticWorker) create(ctx context.Context, p buildrunners.Provision, now time.Time, seen map[string]bool) {
	rt := w.rt
	rs := rt.RuntimeSettings()
	addr := strings.TrimSpace(rs.String(ctx, KeyElasticRunnersControlAddr))
	if !controlPlaneAddrRe.MatchString(addr) {
		w.once(ctx, seen, "r:"+p.Arch+"addr", elasticEvent{At: now, Kind: elasticEvRefused, Arch: p.Arch, Reason: "control_plane_addr_unset: set the control plane address runners dial"}, http.StatusConflict)
		return
	}
	_, provider, ok := rt.elasticProvisioner(ctx, p.AccountID)
	if !ok {
		w.once(ctx, seen, "r:"+p.Arch+"acct", elasticEvent{At: now, Kind: elasticEvRefused, Arch: p.Arch, Reason: "account_unavailable: the cloud account cannot be used"}, http.StatusConflict)
		return
	}
	name, err := elasticRunnerName(p.Arch)
	if err != nil {
		w.backoff(ctx, now, "name")
		return
	}
	req := createNodeProvisionRequest{Provider: provider, Region: p.Region, Size: p.Size, Name: name, Role: elasticRoleBuild, ControlPlaneAddr: addr, AccountID: p.AccountID}
	rec, fail := rt.provisionNode(ctx, provisionInput{Req: req, Role: elasticRoleBuild, Actor: elasticActorID, Elastic: true, Arch: p.Arch})
	if fail != nil {
		if fail.LogMsg != "" {
			rt.logger.Error(fail.LogMsg, slog.String("error", errText(fail.Err)))
		}
		w.once(ctx, seen, "r:"+p.Arch+"create", elasticEvent{At: now, Kind: elasticEvRefused, Arch: p.Arch, Reason: fail.Error()}, fail.Status)
		if fail.Status >= http.StatusInternalServerError {
			w.backoff(ctx, now, "provider")
		}
		return
	}
	w.failures = 0
	if c, ok := rt.elasticDemand.(ElasticDemandClearer); ok {
		c.ClearElasticDemand(p.Arch)
	}
	w.record(ctx, elasticEvent{At: now, Kind: elasticEvProvision, Arch: p.Arch, RunnerID: rec.ID, Reason: fmt.Sprintf("size %s in %s", p.Size, p.Region)}, http.StatusCreated)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// elasticRunnerName makes a lowercase hostname safe name from the architecture and a random suffix.
func elasticRunnerName(arch string) (string, error) {
	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil {
		return "", fmt.Errorf("random runner name: %w", err)
	}
	short := arch
	if i := strings.LastIndex(arch, "/"); i >= 0 {
		short = arch[i+1:]
	}
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(short))
	return "build-runner-" + clean + "-" + hex.EncodeToString(suffix), nil
}

// destroy removes one idle runner: cordon, recheck, lease compare and swap, then the recorded server only.
func (w *elasticWorker) destroy(ctx context.Context, d buildrunners.Destroy, now time.Time) {
	rt := w.rt
	row, err := rt.nodeProvisions.GetNodeProvision(ctx, d.RunnerID)
	if err != nil {
		return
	}
	cancel := func(reason string) {
		w.record(ctx, elasticEvent{At: now, Kind: elasticEvCancelled, Arch: row.Arch, RunnerID: row.ID, Reason: reason}, http.StatusConflict)
	}
	if !row.Elastic {
		cancel("not recorded as an elastic runner")
		return
	}
	if row.NodeID != "" {
		node, nerr := rt.nodes.GetNode(ctx, row.NodeID)
		if nerr != nil {
			cancel("the node record is gone, the orphan sweep handles it")
			return
		}
		var labels map[string]string
		if rt.multiNode != nil {
			labels, _ = rt.multiNode.store.GetNodeLabels(ctx, row.NodeID)
		}
		if labels[elasticLabelKey] != elasticLabelValue {
			cancel("the node is not tagged as an elastic runner")
			return
		}
		// Checked before the cordon, so a node running apps stays schedulable.
		why := ""
		if busy, err := rt.provisionHasWorkloads(ctx, row); err != nil {
			why = serverKeptUnchecked
		} else if busy {
			why = serverKeptWorkloads
		}
		if why = rt.refusalAfterAccept(ctx, row, why); why != "" {
			w.keep(ctx, row, why, now)
			return
		}
		wasSchedulable := node.Schedulable
		if err := rt.nodes.SetNodeSchedulable(ctx, row.NodeID, false); err != nil {
			cancel("could not cordon the node")
			return
		}
		if busy, known := w.nodeBusy(ctx, row.NodeID); busy || !known {
			if wasSchedulable {
				_ = rt.ReopenNode(ctx, row.NodeID)
			}
			cancel("a build is running or queued on the runner")
			return
		}
	}
	fresh, err := rt.nodeProvisions.GetNodeProvision(ctx, row.ID)
	if err != nil {
		return
	}
	won, err := rt.nodeProvisions.BumpNodeProvisionLease(ctx, fresh.ID, fresh.LeaseGen)
	if err != nil || !won {
		cancel("another destroy holds the lease")
		return
	}
	w.finishDestroy(ctx, fresh, "destroy: ", d.Reason, now)
}

// finishDestroy records a destroy only once the provider no longer has the server; until then a later tick asks again.
func (w *elasticWorker) finishDestroy(ctx context.Context, p store.NodeProvision, refused, reason string, now time.Time) {
	done, fail := w.rt.destroyProvision(ctx, p, false)
	switch {
	case fail != nil && fail.Status == http.StatusFailedDependency:
		w.keep(ctx, p, fail.Msg, now)
	case fail != nil:
		w.record(ctx, elasticEvent{At: now, Kind: elasticEvRefused, Arch: p.Arch, RunnerID: p.ID, Reason: refused + fail.Error()}, fail.Status)
		if fail.Status >= http.StatusInternalServerError {
			w.backoff(ctx, now, "provider")
		}
	default:
		w.failures = 0
		if done.Status == store.NodeProvisionStatusDestroyed {
			w.audit(ctx, p)
			w.record(ctx, elasticEvent{At: now, Kind: elasticEvDestroy, Arch: p.Arch, RunnerID: p.ID, Reason: reason}, http.StatusOK)
		}
	}
}

// keep records on the row and in the audit log, once per cause, why a server was not deleted.
func (w *elasticWorker) keep(ctx context.Context, p store.NodeProvision, why string, now time.Time) {
	if w.rt.noteServerKept(ctx, p, why) {
		w.record(ctx, elasticEvent{At: now, Kind: elasticEvRefused, Arch: p.Arch, RunnerID: p.ID, Reason: serverKeptMarker + why}, http.StatusConflict)
	}
}

func (w *elasticWorker) audit(ctx context.Context, p store.NodeProvision) {
	if p.ProviderServerID != "" {
		w.rt.auditSystemServerDelete(ctx, p, elasticActorID, "build runners")
	}
}

// nodeBusy reports whether builds run or wait on the node; known is false when the build facts are unavailable, which counts as busy.
func (w *elasticWorker) nodeBusy(ctx context.Context, nodeID string) (busy, known bool) {
	if w.rt.buildRunnerNodes == nil {
		return true, false
	}
	list, err := w.rt.buildRunnerNodes(ctx)
	if err != nil {
		return true, false
	}
	for _, n := range list {
		if n.ID == nodeID {
			return n.SlotsUsed+n.Waiting > 0, true
		}
	}
	return false, true
}

// sweep reports orphans every tick and destroys them only when live and older than the orphan age.
func (w *elasticWorker) sweep(ctx context.Context, dry bool, facts elasticFacts, now time.Time, seen map[string]bool) {
	rt := w.rt
	minAge := w.settingDuration(ctx, KeyElasticRunnersOrphanAge)
	haveRow := map[string]bool{}
	nextMisses := map[string]int{}
	for _, p := range facts.rows {
		haveRow[p.NodeID] = true
		_, nodeThere := facts.nodes[p.NodeID]
		orphan := ""
		switch {
		// An unread node list proves nothing, and one miss may be a race with enrollment, so two reads in a row must agree.
		// A destroy cut off midway whose node record is already gone has nothing else to resume it.
		case facts.nodesKnown && (p.Status == store.NodeProvisionStatusReady || p.Status == store.NodeProvisionStatusDestroying) && p.NodeID != "" && !nodeThere:
			nextMisses[p.ID] = w.misses[p.ID] + 1
			orphan = "the node record is gone but the server is still recorded"
		case provisionServerLeaked(p):
			orphan = "a failed create left a server that was not confirmed deleted"
		case outcomeUnknownRow(p):
			// No server id, so nothing can be deleted here; it is only surfaced.
			w.once(ctx, seen, "o:"+p.ID, elasticEvent{At: now, Kind: elasticEvOrphan, Arch: p.Arch, RunnerID: p.ID, Reason: "the create outcome is unknown, run confirm-gone or check the provider console"}, http.StatusOK)
		}
		if orphan == "" {
			continue
		}
		w.once(ctx, seen, "o:"+p.ID, elasticEvent{At: now, Kind: elasticEvOrphan, Arch: p.Arch, RunnerID: p.ID, Reason: orphan}, http.StatusOK)
		if nextMisses[p.ID] == 1 {
			continue
		}
		if (dry && p.Status != store.NodeProvisionStatusDestroying) || minAge <= 0 || now.Sub(p.UpdatedAt) < minAge || now.Before(w.nextAt) || ctx.Err() != nil {
			continue
		}
		if why := rt.refusalAfterAccept(ctx, p, rt.serverDeleteRefusal(ctx, p)); why != "" {
			w.keep(ctx, p, why, now)
			continue
		}
		w.finishDestroy(ctx, p, "orphan destroy: ", orphan, now)
	}
	w.misses = nextMisses
	for nodeID, labels := range facts.labels {
		if facts.labelsKnown && labels[elasticLabelKey] == elasticLabelValue && !haveRow[nodeID] {
			w.once(ctx, seen, "n:"+nodeID, elasticEvent{At: now, Kind: elasticEvOrphan, RunnerID: nodeID, Reason: "a node is tagged as an elastic runner but has no elastic record, it is never destroyed"}, http.StatusOK)
		}
	}
}
