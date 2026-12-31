package alerting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// NoiseStore is what NoiseControl reads and writes. *DB satisfies it.
type NoiseStore interface {
	ListActiveSilences(ctx context.Context, now time.Time) ([]Silence, error)
	ListMaintenanceWindows(ctx context.Context) ([]MaintenanceWindow, error)
	RecordHistory(ctx context.Context, e HistoryEntry) error
	PruneHistory(ctx context.Context, cutoff time.Time) (int64, error)
}

// PlacementSource resolves which node an app runs on and whether it is
// offline. *store.DB satisfies it.
type PlacementSource interface {
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	ListNodes(ctx context.Context) ([]store.Node, error)
}

// SendFunc delivers one event to its channel.
type SendFunc func(ctx context.Context, ev Event) error

// NoiseControl sits between evaluation and notification and applies debounce, flapping, silences, and rate limits.
// Its state is in memory, so a restart forgets pending groups and streaks; silenced alerts come back through restoreHeld.
type NoiseControl struct {
	cfg       NoiseConfig
	store     NoiseStore
	placement PlacementSource
	logger    *slog.Logger

	mu         sync.Mutex
	streaks    *streakTracker
	flaps      *flapTracker
	limiter    *rateLimiter
	groups     *groupBuffer
	suppressed map[string]suppression
	// restored marks rules whose held alert was looked up once since the start.
	restored map[string]bool
	// seen holds, per shared rule, the apps already told about and when each last fired.
	seen      map[string]map[string]time.Time
	lastPrune time.Time

	// enrich adds logs and recent changes to an event just before it is sent.
	enrich func(context.Context, *Event)

	// onFired lets a best-effort consumer see recorded firings; it must not block.
	onFired func(HistoryEntry)
}

// SetFiredHook registers fn to be called with each recorded firing.
func (n *NoiseControl) SetFiredHook(fn func(HistoryEntry)) { n.onFired = fn }

type suppression struct {
	ev        Event
	outcome   string
	silenceID string
	// waiting is set on a rule that watches every app: the apps whose notice is still owed.
	waiting map[string]heldApp
	// told means part of this firing already went out, so its end must be told too.
	told bool
	// lastTry is the outcome of a failed release, so that retries do not fill the history.
	lastTry string
	// tries counts failed releases; nextTry is when the next one may run.
	tries   int
	nextTry time.Time
	// heldRoutes is why each routed channel last refused this release, so only a change is logged.
	heldRoutes map[string]string
	// buffered means the release waits in a group.
	buffered bool
}

// NewNoiseControl builds a NoiseControl. placement may be nil, which
// disables node-based matching and inhibition.
func NewNoiseControl(cfg NoiseConfig, st NoiseStore, placement PlacementSource, logger *slog.Logger) *NoiseControl {
	if logger == nil {
		logger = slog.Default()
	}
	return &NoiseControl{
		cfg: cfg, store: st, placement: placement, logger: logger,
		streaks: newStreakTracker(), flaps: newFlapTracker(), limiter: newRateLimiter(),
		groups: newGroupBuffer(), suppressed: map[string]suppression{}, restored: map[string]bool{},
		seen: map[string]map[string]time.Time{},
	}
}

// ApplyStreak enforces the consecutive-failure threshold on one
// evaluated rule before its state is persisted.
func (n *NoiseControl) ApplyStreak(prev, next Rule, now time.Time) Rule {
	need := prev.ConsecutiveFailures
	if need == 0 {
		need = n.cfg.ConsecutiveFailures
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.streaks.apply(prev, next, need, now)
}

// IsPlatformKind reports whether a rule kind watches the whole control
// plane rather than one app.
func IsPlatformKind(k Kind) bool {
	switch k {
	case KindCertExpiry, KindPatchStatus, KindNodeDiskSpace, KindNodeHostGuardrail, KindNodeResourceUsage, KindNodeCPU, KindNodeMemory, KindCPUPressure, KindDockerLogHazard, KindNodeOffline, KindMeshLinkDown,
		KindNodeCertExpiring, KindControlPlaneBackupStale, KindLogArchiveStale, KindExportBehind, KindBackupCopyBehind, KindBackupSizeAnomaly, KindReplicaLag, KindBackupDuration, KindCostAnomaly, KindBackupUnprotected, KindDeployDurationRegression, KindRegistryRefreshFailing, KindDNSCredentialFailing, KindRestoreDrillFailed, KindReconcilerLagging, KindAuditChainBroken, KindSecretRefFailing, KindSecretExpiring, KindCertWriteFailing, KindCertServedMismatch,
		KindCertExpiring, KindCertRenewalStalled, KindBudgetThreshold, KindParkedDomainCertExpiry, KindDomainRegistrationExpiry:
		return true
	default:
		return false
	}
}

type alertScope struct {
	ac          AlertContext
	nodeOffline bool
	sleeping    bool
}

// SleepSource reports whether an app is asleep on purpose. *store.DB satisfies it.
type SleepSource interface {
	GetAppSleep(ctx context.Context, serviceName string) (store.AppSleep, error)
}

// appSleeping is true when the app is stopped by sleep-when-idle and the
// operator has not asked for notices about it. A lookup error counts as awake.
func (n *NoiseControl) appSleeping(ctx context.Context, app string) bool {
	if n.cfg.NotifyOnSleepFn != nil && n.cfg.NotifyOnSleepFn(ctx) {
		return false
	}
	src, ok := n.placement.(SleepSource)
	if !ok || app == "" {
		return false
	}
	a, err := src.GetAppSleep(ctx, app)
	return err == nil && a.Sleeping
}

func (n *NoiseControl) describe(ctx context.Context, r Rule) alertScope {
	sc := alertScope{ac: AlertContext{RuleID: r.ID, Kind: string(r.Kind), Metric: r.Metric, Labels: r.Labels, Severity: severityOrDefault(r.Severity)}}
	if IsPlatformKind(r.Kind) {
		return sc
	}
	sc.ac.App = strings.TrimPrefix(r.target(), "service:")
	sc.ac.WholeServer = WatchesWholeServer(r)
	if r.Subject == "" && r.ResourceID == DefaultRuleResource {
		// History keeps the resource name, but an app of that name must not mute, hold or place a built-in rule.
		sc.ac.WholeServer = true
		return sc
	}
	if n.placement == nil {
		return sc
	}
	sc.sleeping = n.appSleeping(ctx, sc.ac.App)
	svc, err := n.placement.GetDesiredService(ctx, sc.ac.App)
	if err != nil || svc == nil || svc.NodeID == "" {
		return sc
	}
	sc.ac.NodeID = svc.NodeID
	nodes, err := n.placement.ListNodes(ctx)
	if err != nil {
		return sc
	}
	for _, node := range nodes {
		if node.ID == svc.NodeID {
			sc.ac.NodeName = node.Name
			sc.nodeOffline = node.Status == store.NodeStatusOffline
		}
	}
	return sc
}

// silenceHit is why an alert is currently muted.
type silenceHit struct {
	id     string
	detail string
}

// MuteHit names the silence or maintenance window muting an alert.
type MuteHit struct {
	ID     string
	Detail string
	Window bool
}

// FindMute reports whether any active silence or enabled maintenance
// window in effect at now mutes the alert c.
func FindMute(silences []Silence, windows []MaintenanceWindow, c AlertContext, now time.Time) (MuteHit, bool) {
	for _, s := range silences {
		if s.Status(now) == SilenceActive && s.Matchers.Matches(c) {
			return MuteHit{ID: s.ID, Detail: "silence " + s.ID}, true
		}
	}
	for _, w := range windows {
		if !w.Enabled || !w.Covers(c) {
			continue
		}
		if st, err := w.StateAt(now); err == nil && st.Active {
			return MuteHit{ID: w.ID, Detail: "maintenance window " + w.Name, Window: true}, true
		}
	}
	return MuteHit{}, false
}

func (n *NoiseControl) silencedBy(ctx context.Context, ac AlertContext, now time.Time) (silenceHit, bool) {
	silences, err := n.store.ListActiveSilences(ctx, now)
	if err != nil {
		n.logger.Error("alerting: list silences failed, treating alert as not silenced", slog.String("error", err.Error()))
	}
	windows, err := n.store.ListMaintenanceWindows(ctx)
	if err != nil {
		n.logger.Error("alerting: list maintenance windows failed, treating alert as not in maintenance", slog.String("error", err.Error()))
	}
	hit, ok := FindMute(silences, windows, ac, now)
	return silenceHit{id: hit.ID, detail: hit.Detail}, ok
}

func (n *NoiseControl) record(ctx context.Context, sc alertScope, r Rule, event, outcome, detail, silenceID string, sendErr error, now time.Time, opts ...func(*HistoryEntry)) {
	e := HistoryEntry{
		At: now, RuleID: r.ID, RuleName: r.Name, RuleKind: string(r.Kind), ResourceID: r.ResourceID,
		App: sc.ac.App, Node: firstNonEmpty(sc.ac.NodeName, sc.ac.NodeID), Severity: severityOrDefault(r.Severity),
		Event: event, Outcome: outcome, Detail: detail, SilenceID: silenceID, ChannelID: r.ChannelID,
	}
	if sendErr != nil {
		e.Error = RedactDeliveryError(sendErr.Error())
	}
	for _, o := range opts {
		o(&e)
	}
	if err := n.store.RecordHistory(ctx, e); err != nil {
		n.logger.Error("alerting: record history failed", slog.String("rule_id", r.ID), slog.String("error", err.Error()))
		return
	}
	if n.onFired != nil && event == EventFired {
		n.onFired(e)
	}
}

// certHistory keeps the notice text as the human message and attaches the first fact as structured data.
func certHistory(ev Event) func(*HistoryEntry) {
	return func(e *HistoryEntry) {
		if ev.Resolved || len(ev.CertFacts) == 0 {
			return
		}
		if e.Detail == "" {
			e.Detail = ev.CertFacts[0].Notice()
		}
		p := ev.CertFacts[0].Payload()
		e.Cert = &p
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func eventName(ev Event) string {
	if ev.Resolved {
		return EventResolved
	}
	return EventFired
}

func targetKey(r Rule) string {
	if r.ChannelID != "" {
		return "channel:" + r.ChannelID
	}
	return "url:" + r.NotifyURL
}

// Route decides what happens to one firing or resolved event.
func (n *NoiseControl) Route(ctx context.Context, ev Event, now time.Time, send SendFunc) {
	r := ev.Rule
	if ev.Resolved && r.Kind == KindCertExpiry {
		if g, ok := n.store.(interface {
			ResolveAllowed(ctx context.Context, ruleID, resourceID string, kind Kind) (bool, error)
		}); ok {
			if allowed, err := g.ResolveAllowed(ctx, r.ID, r.ResourceID, r.Kind); err == nil && !allowed {
				return
			}
		}
	}
	sc := n.describe(ctx, r)
	muted := !ev.Resolved && n.fullyMuted(ctx, sc, r, now)

	n.mu.Lock()
	threshold, window := r.FlapThreshold, r.FlapWindow
	if threshold == 0 {
		threshold = n.cfg.FlapThreshold
	}
	if window == 0 {
		window = n.cfg.FlapWindow
	}
	var flapping, entered bool
	if muted {
		// Nobody hears a muted firing, so it must not make the rule too noisy for the next app.
		n.flaps.note(ev)
	} else {
		flapping, entered = n.flaps.observe(ev, threshold, window, now)
	}
	fires := n.flaps.fireCount(r.ID)
	sup, wasSuppressed := n.suppressed[r.ID]
	if ev.Resolved && wasSuppressed {
		delete(n.suppressed, r.ID)
	}
	buffered := false
	if ev.Resolved {
		delete(n.seen, r.ID)
		buffered = n.groups.remove(r.ID)
	}
	n.mu.Unlock()

	switch {
	case ev.Resolved && wasSuppressed && !sup.told:
		n.record(ctx, sc, r, EventResolved, sup.outcome, "resolved; the firing notification was never sent", sup.silenceID, nil, now)
		return
	case ev.Resolved && buffered:
		n.record(ctx, sc, r, EventResolved, OutcomeGrouped, "resolved before its group was sent; nothing was delivered", "", nil, now)
		return
	case entered:
		ev.Headline = fmt.Sprintf("[FLAPPING] %s (%s) fired %d times in %s; further notifications are held until it settles", r.Name, r.Kind, fires, window)
		n.deliver(ctx, sc, ev, EventFlapping, now, send)
		return
	case flapping:
		n.record(ctx, sc, r, eventName(ev), OutcomeFlapping, "rule is flapping; notification held", "", nil, now)
		return
	}
	n.deliver(ctx, sc, ev, eventName(ev), now, send)
}

// deliver applies silences, inhibition, grouping and rate limiting, then sends.
func (n *NoiseControl) deliver(ctx context.Context, sc alertScope, ev Event, event string, now time.Time, send SendFunc) {
	r := ev.Rule
	if len(r.firing) > 0 && !ev.Resolved {
		n.deliverShared(ctx, ev, event, now, send)
		return
	}
	if hit, ok := n.silencedBy(ctx, sc.ac, now); ok {
		n.holdIfFiring(ev, OutcomeSilenced, hit.id)
		n.record(ctx, sc, r, event, OutcomeSilenced, hit.detail, hit.id, nil, now)
		return
	}
	if event == EventFired && n.quietNow(ctx, r, now) {
		n.holdIfFiring(ev, OutcomeQuiet, "")
		n.record(ctx, sc, r, event, OutcomeQuiet, "channel quiet hours; sent when they end if still firing", "", nil, now)
		return
	}
	if sc.nodeOffline && !ev.Resolved && event == EventFired {
		n.holdIfFiring(ev, OutcomeInhibited, "")
		n.record(ctx, sc, r, event, OutcomeInhibited, "node "+firstNonEmpty(sc.ac.NodeName, sc.ac.NodeID)+" is offline", "", nil, now)
		return
	}
	if sc.sleeping && event == EventFired {
		n.holdIfFiring(ev, OutcomeInhibited, "")
		n.record(ctx, sc, r, event, OutcomeInhibited, "app is asleep by design; sent if it is still firing after it wakes", "", nil, now)
		return
	}
	if n.groupWindow(ctx) > 0 && event == EventFired {
		n.mu.Lock()
		n.groups.add(targetKey(r)+"|"+r.ResourceID, ev, now)
		n.mu.Unlock()
		return
	}
	n.sendNow(ctx, sc, ev, event, "", now, send)
}

// groupWindow reads the live setting when wired, so a change applies on the next alert.
func (n *NoiseControl) groupWindow(ctx context.Context) time.Duration {
	if n.cfg.GroupWindowFn != nil {
		return n.cfg.GroupWindowFn(ctx)
	}
	return n.cfg.GroupWindow
}

func (n *NoiseControl) holdIfFiring(ev Event, outcome, silenceID string) {
	if ev.Resolved {
		return
	}
	n.mu.Lock()
	n.suppressed[ev.Rule.ID] = suppression{ev: ev, outcome: outcome, silenceID: silenceID}
	n.mu.Unlock()
}

func (n *NoiseControl) sendNow(ctx context.Context, sc alertScope, ev Event, event, detail string, now time.Time, send SendFunc) {
	r := ev.Rule
	ev.sentAt = now
	n.mu.Lock()
	ok := n.limiter.allow(targetKey(r), n.cfg.RateLimit, n.cfg.RateWindow, now)
	lastTry := n.suppressed[r.ID].lastTry
	n.mu.Unlock()
	var err error
	if ok {
		err = send(ctx, ev)
	}
	res := judgeSend(ev, ok, err, detail)
	n.settle(ev, res.delivered, res.outcome)
	if ev.released != "" && !res.delivered && res.outcome == lastTry {
		return
	}
	n.record(ctx, sc, r, event, res.outcome, res.detail, "", res.err, now, certHistory(ev))
}

type sendResult struct {
	// delivered is true when at least one channel took the notice.
	delivered       bool
	outcome, detail string
	err             error
}

// judgeSend turns one send into its history outcome. A release that only some channels took is not
// repeated, and its detail must not look owed to restoreHeld.
func judgeSend(ev Event, allowed bool, err error, detail string) sendResult {
	res := sendResult{outcome: OutcomeSent, detail: detail}
	var partial *partialDeliveryError
	switch {
	case !allowed:
		res.outcome, res.detail = OutcomeRateLimited, "channel rate limit reached"
		if ev.released != "" {
			res.detail = detail + "; channel rate limit reached"
		}
	case err == nil:
		res.delivered = true
	case errors.As(err, &partial):
		res.delivered, res.outcome, res.err = true, OutcomeFailed, err
		res.detail = strings.TrimSuffix(partialDetail+"; "+detail, "; ")
	case errors.Is(err, errRouteRateLimited):
		res.outcome = OutcomeRateLimited
	case errors.Is(err, errRouteQuiet):
		res.outcome = OutcomeQuiet
	default:
		res.outcome, res.err = OutcomeFailed, err
	}
	if len(ev.Rule.firing) > 0 {
		res.detail = withAppsDetail(res.detail, appNames(ev.Rule.firing)...)
	}
	return res
}

// Recheck releases a held firing notification once its silence, window
// or node outage is over while the rule is still firing. The hold ends only once a notice got out.
func (n *NoiseControl) Recheck(ctx context.Context, r Rule, now time.Time, send SendFunc) {
	n.mu.Lock()
	sup, ok := n.suppressed[r.ID]
	n.mu.Unlock()
	if !ok || sup.buffered || now.Before(sup.nextTry) {
		return
	}
	if sup.waiting != nil {
		n.recheckShared(ctx, sup, now, send)
		return
	}
	sc := n.describe(ctx, r)
	if _, still := n.silencedBy(ctx, sc.ac, now); still {
		return
	}
	if (sc.nodeOffline || sc.sleeping) && sup.outcome == OutcomeInhibited {
		return
	}
	if n.quietNow(ctx, r, now) {
		return
	}
	ev := sup.ev
	ev.Rule, ev.released = r, sup.outcome
	if n.enrich != nil {
		n.enrich(ctx, &ev)
	}
	if n.queueRelease(ctx, ev, now) {
		return
	}
	n.sendNow(ctx, sc, ev, EventFired, releasedDetail+sup.outcome, now, send)
}

// Sweep flushes due groups, ends calmed flapping rules and prunes history.
// Call once per evaluation tick.
func (n *NoiseControl) Sweep(ctx context.Context, now time.Time, send SendFunc) {
	n.mu.Lock()
	due := n.groups.due(n.groupWindow(ctx), now)
	ended := n.flaps.sweep(now)
	retention := n.cfg.HistoryRetention
	if n.cfg.HistoryRetentionFn != nil {
		retention = n.cfg.HistoryRetentionFn(ctx)
	}
	prune := retention > 0 && now.Sub(n.lastPrune) >= time.Hour
	if prune {
		n.lastPrune = now
	}
	held := make([]Rule, 0, len(n.suppressed))
	for _, sup := range n.suppressed {
		held = append(held, sup.ev.Rule)
	}
	n.mu.Unlock()

	for _, evs := range due {
		n.flushGroup(ctx, evs, now, send)
	}
	for _, r := range held {
		n.Recheck(ctx, r, now, send)
	}
	for _, ev := range ended {
		sc := n.describe(ctx, ev.Rule)
		ev.Headline = fmt.Sprintf("[STABLE] %s (%s) stopped flapping; current state: %s", ev.Rule.Name, ev.Rule.Kind, stateWord(ev.Resolved))
		n.deliver(ctx, sc, ev, EventFlapEnded, now, send)
	}
	if prune {
		if _, err := n.store.PruneHistory(ctx, now.Add(-retention)); err != nil {
			n.logger.Warn("alerting: prune history failed", slog.String("error", err.Error()))
		}
	}
}

func stateWord(resolved bool) string {
	if resolved {
		return "resolved"
	}
	return "firing"
}

// FlushAll sends every buffered group immediately, for shutdown.
func (n *NoiseControl) FlushAll(ctx context.Context, now time.Time, send SendFunc) {
	n.mu.Lock()
	due := n.groups.due(0, now)
	n.mu.Unlock()
	for _, evs := range due {
		n.flushGroup(ctx, evs, now, send)
	}
}

func (n *NoiseControl) flushGroup(ctx context.Context, evs []Event, now time.Time, send SendFunc) {
	evs = n.dropNewlyMuted(ctx, evs, now)
	if len(evs) == 0 {
		return
	}
	combined := combineGroup(evs)
	for _, e := range evs {
		if e.released != "" {
			combined.released = e.released
		}
	}
	n.mu.Lock()
	allowed := n.limiter.allow(targetKey(combined.Rule), n.cfg.RateLimit, n.cfg.RateWindow, now)
	n.mu.Unlock()

	var sendErr error
	if allowed {
		sendErr = send(ctx, combined)
	}
	for _, e := range evs {
		e.sentAt = now
		sc := n.describe(ctx, e.Rule)
		if len(e.Rule.firing) > 0 {
			sc = n.rowScope(ctx, e.Rule, appNames(e.Rule.firing))
		}
		detail := groupDetail(len(evs))
		if e.released != "" {
			detail = strings.TrimSuffix(releasedDetail+e.released+"; "+detail, "; ")
		}
		res := judgeSend(e, allowed, sendErr, detail)
		if res.outcome == OutcomeSent && len(evs) > 1 {
			res.outcome = OutcomeGrouped
		}
		n.mu.Lock()
		lastTry := n.suppressed[e.Rule.ID].lastTry
		n.mu.Unlock()
		n.settle(e, res.delivered, res.outcome)
		if e.released != "" && !res.delivered && res.outcome == lastTry {
			continue
		}
		var opts []func(*HistoryEntry)
		if res.outcome == OutcomeSent {
			opts = append(opts, certHistory(e))
		}
		n.record(ctx, sc, e.Rule, EventFired, res.outcome, res.detail, "", res.err, now, opts...)
	}
}

// dropNewlyMuted removes buffered events whose silence or maintenance window
// began after they were buffered, recording them as silenced and holding them.
func (n *NoiseControl) dropNewlyMuted(ctx context.Context, evs []Event, now time.Time) []Event {
	live := make([]Event, 0, len(evs))
	for _, e := range evs {
		if len(e.Rule.firing) > 0 {
			loud, held := n.splitCovered(ctx, e.Rule, now)
			n.holdApps(ctx, e, held, now)
			switch {
			case len(held) == 0:
				live = append(live, e)
			case len(loud) > 0:
				live = append(live, n.narrow(ctx, e, loud))
			}
			continue
		}
		sc := n.describe(ctx, e.Rule)
		hit, muted := n.silencedBy(ctx, sc.ac, now)
		if !muted {
			live = append(live, e)
			continue
		}
		n.holdIfFiring(e, OutcomeSilenced, hit.id)
		n.record(ctx, sc, e.Rule, EventFired, OutcomeSilenced, hit.detail, hit.id, nil, now)
	}
	return live
}

func groupDetail(count int) string {
	if count <= 1 {
		return ""
	}
	return fmt.Sprintf("sent as 1 message covering %d alerts", count)
}

// RecordSkipped notes an event dropped because its rule or channel is disabled.
func (n *NoiseControl) RecordSkipped(ctx context.Context, r Rule, resolved bool, now time.Time) {
	ev := Event{Rule: r, Resolved: resolved}
	n.record(ctx, n.describe(ctx, r), r, eventName(ev), OutcomeSkipped, "rule or channel disabled", "", nil, now)
}
