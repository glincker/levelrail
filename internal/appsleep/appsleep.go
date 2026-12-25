// Package appsleep stops opted-in apps that have had no requests for a while
// and wakes them on the next request, so idle apps cost no memory or CPU.
package appsleep

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// DefaultInterval is how often idle apps are looked for.
const DefaultInterval = time.Minute

// SleepStore is the sleep settings table.
type SleepStore interface {
	ListAppSleep(ctx context.Context) ([]store.AppSleep, error)
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
}

// Apps is the slice of the app store the scheduler needs.
type Apps interface {
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	UpdateServiceSuspended(ctx context.Context, name string, suspended bool) error
}

// Traffic reports each app's most recent request sample.
type Traffic interface {
	LatestByMetric(ctx context.Context, metric string) ([]telemetry.Sample, error)
}

// Nudger asks the reconcilers to run now.
type Nudger interface{ Nudge() }

// Metrics reads stored samples for the network activity check.
type Metrics interface {
	QueryMany(ctx context.Context, resourceIDs, metrics []string, from, to time.Time) ([]telemetry.Sample, error)
}

// Breakdowns reads per-route request counts, used to discount probe routes.
type Breakdowns interface {
	QueryBreakdown(ctx context.Context, resourceID string, from, to time.Time) (telemetry.Breakdown, error)
}

// ConnCounter counts established connections to an app's pinned host ports.
type ConnCounter interface {
	Open(ctx context.Context, app string, ports []int) int
}

// ActiveOps lists apps with a deploy, build or rollback in flight.
type ActiveOps interface {
	ServicesWithActiveDeploy(ctx context.Context) (map[string]bool, error)
}

// PortSyncer makes the port wake listeners match desired state.
type PortSyncer interface{ Sync(ctx context.Context) }

// StatsReader reads an app's sleep history aggregates.
type StatsReader interface {
	GetSleepStats(ctx context.Context, name string, now time.Time) (store.SleepStats, error)
}

// Scheduler puts idle opted-in apps to sleep.
type Scheduler struct {
	Sleep   SleepStore
	Apps    Apps
	Traffic Traffic
	Nudger  Nudger
	// Events records slept and woke history; nil skips it.
	Events EventStore
	Logger *slog.Logger
	Now    func() time.Time

	// Optional signals. Without one, that signal is not consulted.
	Metrics    Metrics
	Breakdowns Breakdowns
	Conns      ConnCounter
	Ops        ActiveOps
	Fleet      FleetStore
	PortWake   PortWaker
	PortSync   PortSyncer
	Cfg        Config
	// UsageWindow is how far back use is averaged before a sleep; nil uses DefaultUsageWindow.
	UsageWindow func(context.Context) time.Duration
	// ObservedFrom starts the observation window; zero means the first tick.
	ObservedFrom time.Time
	// Judge is the pluggable sleep policy asked after every hard hold passed; nil sleeps on idle alone.
	Judge func(context.Context, api.SleepFacts) api.SleepVerdict
	// Stats feeds the judge wake history; nil leaves those facts zero.
	Stats StatsReader

	mu       sync.Mutex
	lastTick time.Time
	tr       map[string]*appTrack
}

// appTrack is what the scheduler remembers about one app between ticks.
type appTrack struct {
	reqSeen     time.Time
	lastReal    time.Time
	lastNet     time.Time
	netChecked  time.Time
	connections int
	decision    Decision
	decided     bool
	heldBy      string
}

// Snapshot is the latest activity picture of one app.
type Snapshot struct {
	LastRequest     time.Time
	LastNetwork     time.Time
	OpenConnections int
	Decision        Decision
	// HeldBy names the stack member and signal that kept the stack awake.
	HeldBy string
}

// Snapshot returns what the last tick saw for name.
func (s *Scheduler) Snapshot(name string) (Snapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tr[name]
	// A stack held by a blocked or unreadable member never decides, but its reason must still show.
	if t == nil || (!t.decided && t.heldBy == "") {
		return Snapshot{}, false
	}
	return Snapshot{LastRequest: t.lastReal, LastNetwork: t.lastNet, OpenConnections: t.connections, Decision: t.decision, HeldBy: t.heldBy}, true
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) cfg() Config {
	c := s.Cfg
	if c == (Config{}) {
		return ConfigFromEnv(nil)
	}
	return c
}

func (s *Scheduler) track(name string) *appTrack {
	if s.tr == nil {
		s.tr = map[string]*appTrack{}
	}
	t := s.tr[name]
	if t == nil {
		t = &appTrack{}
		s.tr[name] = t
	}
	return t
}

// observe starts or restarts the observation window after a long gap between
// ticks (control plane down, host suspended), since nothing was seen then.
func (s *Scheduler) observe(now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ObservedFrom.IsZero() || (!s.lastTick.IsZero() && now.Sub(s.lastTick) > 3*DefaultInterval) {
		s.ObservedFrom = now
	}
	s.lastTick = now
	return s.ObservedFrom
}

// Tick sleeps every opted-in app idle past its threshold and clears the
// sleeping flag of any app someone started by hand.
func (s *Scheduler) Tick(ctx context.Context) error {
	settings, err := s.Sleep.ListAppSleep(ctx)
	if err != nil {
		return fmt.Errorf("appsleep: list settings: %w", err)
	}
	samples, err := s.Traffic.LatestByMetric(ctx, telemetry.MetricHTTPRequests)
	if err != nil {
		return fmt.Errorf("appsleep: read request metrics: %w", err)
	}
	latest := make(map[string]time.Time, len(samples))
	for _, smp := range samples {
		latest[smp.ResourceID] = smp.Timestamp
	}
	now := s.now()
	observed := s.observe(now)
	var fleet *Fleet
	if s.Fleet != nil {
		if fleet, err = Load(ctx, s.Fleet); err != nil {
			return err
		}
	}
	ops := map[string]bool{}
	if s.Ops != nil {
		if ops, err = s.Ops.ServicesWithActiveDeploy(ctx); err != nil {
			return fmt.Errorf("appsleep: read active deploys: %w", err)
		}
	}
	cfg := s.cfg()
	stacks, all := s.stackPlan(ctx, settings)
	net := s.networkActivity(ctx, all, now)
	rows := make(map[string]store.AppSleep, len(settings))
	for _, a := range settings {
		rows[a.ServiceName] = a
	}
	led := map[string]bool{}
	var errs []error
	for _, a := range settings {
		// Checked before the read: a falling app is marked asleep but not yet stopped.
		if Routes.Falling(a.ServiceName) {
			continue
		}
		svc, err := s.Apps.GetDesiredService(ctx, a.ServiceName)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("app %q: %w", a.ServiceName, err))
			continue
		}
		retained := s.retained(ctx, a.ServiceName)
		if a.Sleeping {
			if !svc.Suspended && retained {
				// A project or bulk start must not boot a sleeping deploy copy; only Wake may.
				if err := s.Apps.UpdateServiceSuspended(ctx, a.ServiceName, true); err != nil {
					errs = append(errs, fmt.Errorf("app %q: %w", a.ServiceName, err))
				} else if s.Nudger != nil {
					s.Nudger.Nudge()
				}
				continue
			}
			if !svc.Suspended {
				if err := s.Sleep.SetAppSleeping(ctx, a.ServiceName, false, now); err != nil {
					errs = append(errs, err)
					continue
				}
				e := WokeEvent(a.ServiceName, store.SleepReasonAPI, "system", a.Since, now)
				e.Detail = "started outside sleep when idle"
				Record(ctx, s.Events, s.Logger, e)
			}
			continue
		}
		if svc.Suspended {
			if retained {
				// A Wake that died between its two writes leaves suspended without the mark.
				if err := s.Sleep.SetAppSleeping(ctx, a.ServiceName, true, a.Since); err != nil {
					errs = append(errs, fmt.Errorf("app %q: %w", a.ServiceName, err))
				}
			}
			continue
		}
		facts := Facts{App: a.ServiceName, PinnedPorts: PinnedPorts(svc), PortWakeEnabled: a.PortWake}
		if fleet != nil {
			facts = fleet.Facts(svc, a, s.PortWake)
		}
		if bl := Evaluate(facts).Blockers; len(bl) > 0 {
			s.Logger.Debug("appsleep: app cannot sleep", slog.String("app", a.ServiceName), slog.String("reason", bl[0].Code))
			continue
		}
		// A stack sleeps as one; otherwise a service stays up while anything that calls it is up.
		if len(stacks[a.ServiceName]) < 2 && fleet != nil {
			if up := fleet.AwakeDependents(a.ServiceName); len(up) > 0 {
				s.holdBy(a.ServiceName, up[0]+": depends on this service")
				continue
			}
		}
		since := a.Since
		var sig Signals
		var held string
		if members := stacks[a.ServiceName]; len(members) > 1 {
			// One idle clock per stack: the first opted-in member decides for all.
			key := strings.Join(members, ",")
			if led[key] {
				continue
			}
			led[key] = true
			var ok bool
			if sig, since, held, ok = s.stackSignals(ctx, members, rows, a, latest, net, ops, now, fleet); !ok {
				s.Logger.Debug("appsleep: stack cannot sleep", slog.String("app", a.ServiceName), slog.String("held_by", held))
				s.holdBy(a.ServiceName, held)
				continue
			}
		} else {
			sig = s.signals(ctx, svc, a, latest[resourceID(a.ServiceName)], now, net[a.ServiceName])
			sig.OperationInFlight = ops[a.ServiceName]
		}
		d := Decide(DecideInput{Now: now, IdleMinutes: a.IdleMinutes, Since: since, ObservedFrom: observed, Cooldown: cfg.WakeCooldown, Signals: sig})
		s.record(a.ServiceName, sig, d)
		s.holdBy(a.ServiceName, held)
		if !d.Sleep {
			if held != "" {
				s.Logger.Debug("appsleep: stack kept awake", slog.String("app", a.ServiceName), slog.String("held_by", held), slog.String("reason", d.Reason))
			}
			continue
		}
		if !s.policyAllows(ctx, a, d, now) {
			continue
		}
		targets := stacks[a.ServiceName]
		if len(targets) < 2 {
			targets = []string{a.ServiceName}
		}
		// Asleep it could not wake again until someone approves its saved changes.
		if held := sleepHeld(ctx, targets); held != "" {
			s.holdBy(a.ServiceName, held)
			continue
		}
		if err := s.sleep(ctx, svc, a.IdleMinutes, now); err != nil {
			errs = append(errs, fmt.Errorf("app %q: %w", a.ServiceName, err))
		}
	}
	if s.PortSync != nil {
		s.PortSync.Sync(ctx)
	}
	return errors.Join(errs...)
}

// policyAllows asks the sleep policy once the idle rule and every hold agree.
// A stay verdict shows its reason as the hold.
func (s *Scheduler) policyAllows(ctx context.Context, a store.AppSleep, d Decision, now time.Time) bool {
	if s.Judge == nil {
		return true
	}
	window := time.Duration(a.IdleMinutes) * time.Minute
	f := api.SleepFacts{App: a.ServiceName, IdleSecs: int64(d.IdleFor / time.Second), WindowSecs: int64(window / time.Second),
		Hour: now.UTC().Hour(), Weekday: int(now.UTC().Weekday())}
	if s.Metrics != nil {
		if rows, err := s.Metrics.QueryMany(ctx, []string{resourceID(a.ServiceName)}, []string{telemetry.MetricHTTPRequests}, now.Add(-window), now); err == nil {
			for _, r := range rows {
				f.RequestsLastWindow += uint64(max(r.Value, 0))
			}
		}
	}
	if s.Stats != nil {
		if st, err := s.Stats.GetSleepStats(ctx, a.ServiceName, now); err == nil {
			f.WakeCount7d = st.WakeCount7d
			if st.P95WakeLatencyMs != nil {
				f.WakeP95Ms = *st.P95WakeLatencyMs
			}
		}
	}
	v := s.Judge(ctx, f)
	if !v.Sleep {
		s.holdBy(a.ServiceName, "sleep policy: "+v.Reason)
	}
	return v.Sleep
}

// retained reports whether name is a deploy-URL copy, the same predicate the
// reconciler guard uses to keep a sleeping copy down.
func (s *Scheduler) retained(ctx context.Context, name string) bool {
	r, ok := s.Apps.(interface {
		DeployURLApp(ctx context.Context, serviceName string) (string, bool, error)
	})
	if !ok {
		return false
	}
	_, is, err := r.DeployURLApp(ctx, name)
	return err == nil && is
}

// holdBy remembers which stack member's signal last kept name awake.
func (s *Scheduler) holdBy(name, held string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.track(name).heldBy = held
}

func (s *Scheduler) record(name string, sig Signals, d Decision) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.track(name)
	t.connections, t.decision, t.decided = sig.OpenConnections, d, true
}

// signals gathers the request and connection evidence for one app.
func (s *Scheduler) signals(ctx context.Context, svc *store.DesiredService, a store.AppSleep, reqTS, now time.Time, lastNet time.Time) Signals {
	s.mu.Lock()
	t := s.track(a.ServiceName)
	seen, lastReal := t.reqSeen, t.lastReal
	s.mu.Unlock()
	if reqTS.After(seen) {
		from := seen
		if floor := now.Add(-time.Duration(a.IdleMinutes) * time.Minute); from.Before(floor) {
			from = floor
		}
		if s.hasRealRequests(ctx, svc, a, from.Add(time.Second), now) {
			lastReal = reqTS
		}
		s.mu.Lock()
		t.reqSeen, t.lastReal = reqTS, lastReal
		s.mu.Unlock()
	}
	if reqTS.After(now) && !lastReal.IsZero() {
		lastReal = now
	}
	sig := Signals{LastRequest: lastReal, LastNetwork: lastNet}
	if s.Conns != nil {
		sig.OpenConnections = s.Conns.Open(ctx, a.ServiceName, PinnedPorts(svc))
	}
	return sig
}

// hasRealRequests is true when requests in [from, to] include any outside the
// ignored routes. When it cannot tell, it says true: waking costs less than a
// wrong sleep.
func (s *Scheduler) hasRealRequests(ctx context.Context, svc *store.DesiredService, a store.AppSleep, from, to time.Time) bool {
	if s.Metrics == nil || s.Breakdowns == nil {
		return true
	}
	id := resourceID(a.ServiceName)
	rows, err := s.Metrics.QueryMany(ctx, []string{id}, []string{telemetry.MetricHTTPRequests}, from, to)
	if err != nil {
		return true
	}
	var total float64
	for _, r := range rows {
		total += r.Value
	}
	if total == 0 {
		return false
	}
	bd, err := s.Breakdowns.QueryBreakdown(ctx, id, from, to)
	if err != nil {
		return true
	}
	return RealRequests(total, bd.Routes, EffectiveIgnorePaths(svc, a.IgnorePaths)) > 0
}

// networkActivity updates and returns each awake app's newest above-floor
// network moment, reading only the samples since the last check.
func (s *Scheduler) networkActivity(ctx context.Context, settings []store.AppSleep, now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	if s.Metrics == nil {
		return out
	}
	var ids []string
	var widest time.Duration
	for _, a := range settings {
		if a.Sleeping {
			continue
		}
		ids = append(ids, resourceID(a.ServiceName))
		if w := time.Duration(a.IdleMinutes) * time.Minute; w > widest {
			widest = w
		}
	}
	if len(ids) == 0 {
		return out
	}
	s.mu.Lock()
	from := now.Add(-widest)
	for _, a := range settings {
		if t := s.tr[a.ServiceName]; t != nil && !t.netChecked.IsZero() && t.netChecked.Add(-time.Minute).After(from) {
			from = t.netChecked.Add(-time.Minute)
		}
	}
	s.mu.Unlock()
	rows, err := s.Metrics.QueryMany(ctx, ids, []string{"network_rx_bytes", "network_tx_bytes"}, from, now)
	if err != nil {
		s.Logger.Warn("appsleep: read network metrics failed", slog.String("error", err.Error()))
		return out
	}
	rx, tx := map[string][]telemetry.Sample{}, map[string][]telemetry.Sample{}
	for _, r := range rows {
		if r.Metric == "network_rx_bytes" {
			rx[r.ResourceID] = append(rx[r.ResourceID], r)
		} else {
			tx[r.ResourceID] = append(tx[r.ResourceID], r)
		}
	}
	floor := s.cfg().NetworkFloorBytesPerMin
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range settings {
		id := resourceID(a.ServiceName)
		t := s.track(a.ServiceName)
		if at := NetworkActivity(MergeNetwork(rx[id], tx[id]), floor, 5*time.Minute); at.After(t.lastNet) {
			t.lastNet = at
		}
		t.netChecked = now
		out[a.ServiceName] = t.lastNet
	}
	return out
}

func (s *Scheduler) sleep(ctx context.Context, svc *store.DesiredService, idleMinutes int, now time.Time) error {
	name := svc.Name
	base := store.SleepEvent{At: now, Reason: store.SleepReasonIdleTimeout, IdleMinutes: idleMinutes, Actor: "system"}
	measure := func(ctx context.Context, m *store.DesiredService) Usage {
		return s.measure(ctx, m.Name, m.Replicas, now)
	}
	if err := SleepRecorded(ctx, s.Sleep, s.Apps, s.Nudger, s.Events, s.Logger, name, base, measure); err != nil {
		return err
	}
	s.Logger.Info("appsleep: app idle, stopped", slog.String("app", name))
	return nil
}

// Sleep stops name now and marks it asleep, rolling the flag back if the stop fails.
// The wake route goes live before any container is stopped.
func Sleep(ctx context.Context, sleep interface {
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
}, apps Apps, nudger Nudger, name string, now time.Time) error {
	targets := []string{name}
	if StackEnabled(ctx) {
		targets = stackMembers(ctx, apps, name)
	}
	// A request that arrives while falling waits here in Wake, then starts the app again.
	defer lockWakes(targets)()
	defer Routes.fall(targets)()
	// A caller that goes away must not leave the app half asleep.
	ctx = context.WithoutCancel(ctx)
	// Only what is running now is stopped and recorded: a hand stop or a spend cap stays as it was.
	var stopped []string
	if len(targets) > 1 {
		for _, m := range targets {
			if svc, err := apps.GetDesiredService(ctx, m); m == name || (err == nil && !svc.Suspended) {
				stopped = append(stopped, m)
			}
		}
	}
	marked := []string{name}
	for _, m := range stopped {
		if _, ok := hasSleepRow(ctx, sleep, m); ok && m != name {
			marked = append(marked, m)
		}
	}
	unmark := func() {
		for _, m := range marked {
			if svc, err := apps.GetDesiredService(ctx, m); m == name || (err == nil && !svc.Suspended) {
				_ = sleep.SetAppSleeping(ctx, m, false, now)
			}
		}
	}
	// Recorded before the mark, so every reader of a sleeping row sees what it stopped.
	if rec, ok := sleep.(stackRecorder); ok {
		for _, m := range marked {
			if err := rec.SetAppSleepStack(ctx, m, stopped); err != nil {
				return err
			}
		}
	}
	for _, m := range marked {
		if err := sleep.SetAppSleeping(ctx, m, true, now); err != nil {
			unmark()
			return err
		}
	}
	publishWakeRoutes(ctx, nudger, name)
	suspend := suspendFunc(ctx, sleep, apps, name)
	stop := func() error { return suspend(name) }
	if len(stopped) > 1 {
		stop = func() error { return stackStop(stopped, suspend) }
	}
	if err := stop(); err != nil {
		unmark()
		return fmt.Errorf("stop idle app: %w", err)
	}
	if nudger != nil {
		nudger.Nudge()
	}
	return nil
}

// Run ticks on interval until ctx is done.
func (s *Scheduler) Run(ctx context.Context, interval time.Duration) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := s.Tick(ctx); err != nil {
				s.Logger.Warn("appsleep: tick had errors", slog.String("error", err.Error()))
			}
		}
	}
}

// Wake starts a sleeping app and resets its idle clock. It reports whether the
// app was actually asleep, so repeated wake requests are harmless.
func Wake(ctx context.Context, sleep interface {
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
	GetAppSleep(ctx context.Context, serviceName string) (store.AppSleep, error)
}, apps Apps, nudger Nudger, name string, now time.Time) (bool, error) {
	// Serialize per app so a burst of requests starts it once, not once each.
	mu := wakeLock(name)
	mu.Lock()
	defer mu.Unlock()
	if c, ok := sleep.(interface {
		SpendCapped(ctx context.Context, name string) (bool, error)
	}); ok {
		capped, err := c.SpendCapped(ctx, name)
		if err != nil {
			return false, err
		}
		if capped {
			return false, ErrCapped
		}
	}
	a, err := sleep.GetAppSleep(ctx, name)
	if err != nil {
		return false, err
	}
	if !a.Sleeping {
		return false, nil
	}
	if err := backup.CheckNoImport(name); err != nil {
		return false, err
	}
	if err := stoppedStartHeld(ctx, apps, name); err != nil {
		return false, err
	}
	// Before any store write, so no ingress pass sees the app neither asleep nor waking.
	markWaking(name)
	// Clear the sleeping mark first: the reconciler keeps a sleeping deploy copy down.
	if err := sleep.SetAppSleeping(ctx, name, false, now); err != nil {
		return false, err
	}
	start := func() error {
		deps, err := wakeDependencies(ctx, sleep, apps, name, now)
		if err == nil {
			err = apps.UpdateServiceSuspended(ctx, name, false)
		}
		if err != nil {
			restoreDependencies(ctx, sleep, apps, deps)
			return err
		}
		for _, d := range deps {
			recordCompanionWake(ctx, sleep, d.name, d.since, now)
		}
		return nil
	}
	// What the sleep recorded decides, not today's stack setting, so no member is left stopped.
	if members := recordedStack(ctx, sleep, apps, name, a); len(members) > 1 {
		start = func() error { return stackStart(ctx, sleep, apps, name, members, a.Since, now) }
	}
	if err := start(); err != nil {
		at := now
		// An unrecorded stack is recognised by members sharing one sleep time.
		if a.StackUnrecorded {
			at = a.Since
		}
		if rerr := sleep.SetAppSleeping(ctx, name, true, at); rerr != nil {
			slog.Warn("appsleep: wake rollback failed", slog.String("app", name), slog.String("error", rerr.Error()))
		}
		return false, fmt.Errorf("start sleeping app: %w", err)
	}
	if nudger != nil {
		nudger.Nudge()
	}
	return true, nil
}

// ErrCapped means a spend cap holds the app stopped, so nothing may wake it.
var ErrCapped = errors.New("app is stopped by its spend cap")

func resourceID(app string) string { return "service:" + app }

// naps reports whether member asks for nap by its own setting, or by lead's
// when it has none of its own.
func naps(ctx context.Context, sleep any, lead, member string) bool {
	a, ok := hasSleepRow(ctx, sleep, member)
	if !ok {
		a, ok = hasSleepRow(ctx, sleep, lead)
	}
	return ok && a.Mode == store.SleepModeNap
}

// suspendFunc stops a service of lead's sleep, arming a nap when asked; the
// reconciler decides whether the node can honour it.
func suspendFunc(ctx context.Context, sleep any, apps Apps, lead string) func(string) error {
	return func(name string) error {
		if n, ok := apps.(interface {
			SuspendServiceForNap(ctx context.Context, name string) error
		}); ok && naps(ctx, sleep, lead, name) {
			return n.SuspendServiceForNap(ctx, name)
		}
		return apps.UpdateServiceSuspended(ctx, name, true)
	}
}
