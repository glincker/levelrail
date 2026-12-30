package monitor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store is the persistence the engine needs.
type Store interface {
	ResultSink
	ListMonitors(ctx context.Context) ([]Monitor, error)
	GetMonitor(ctx context.Context, id string) (Monitor, error)
	CountMonitors(ctx context.Context) (int, error)
	SaveMonitor(ctx context.Context, m Monitor) error
	DeleteMonitor(ctx context.Context, id string) error
	ListResults(ctx context.Context, id string, since int64, limit int) ([]Result, error)
	ListRollups(ctx context.Context, id string, sinceBucket int64, limit int) ([]Rollup, error)
	PruneResults(ctx context.Context, id string, before int64, limit int) (int, error)
	PruneRollups(ctx context.Context, id string, before int64, limit int) (int, error)
}

// Secrets keeps header values envelope-encrypted.
type Secrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteValue(ctx context.Context, serviceName, envKey string) error
	DeleteAll(ctx context.Context, serviceName string) error
}

// Service owns the scheduler, workers, batcher and pruner.
type Service struct {
	cfg            Config
	rawRetentionFn func() time.Duration
	store          Store
	secrets        Secrets
	checker        *Checker
	sched          *Scheduler
	batcher        *Batcher
	tracker        *Tracker
	logger         *slog.Logger
	now            func() time.Time
	onDel          func(id string)
	hb             HeartbeatStore
	started        time.Time
	remote         RemoteProber
	unknownMu      sync.Mutex
	unknown        map[string]unknownRun
	onUnknown      UnknownNotifier
	localNode      string

	unknownRoundsFn func() int
	skipFn          SkipFunc
	skipped         map[string]string // guarded by unknownMu
	locks           idLocks
}

// idLocks is one mutex per monitor id, dropped once nobody holds or waits for it.
type idLocks struct {
	mu sync.Mutex
	m  map[string]*idLock
}

type idLock struct {
	mu   sync.Mutex
	refs int
}

// lock blocks until id is free and returns its unlock.
func (l *idLocks) lock(id string) func() {
	l.mu.Lock()
	if l.m == nil {
		l.m = map[string]*idLock{}
	}
	e := l.m[id]
	if e == nil {
		e = &idLock{}
		l.m[id] = e
	}
	e.refs++
	l.mu.Unlock()
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		l.mu.Lock()
		defer l.mu.Unlock()
		if e.refs--; e.refs == 0 {
			delete(l.m, id)
		}
	}
}

// UnknownNotifier hears that a monitor could not be judged for the threshold of rounds (unknown true)
// and that it can be judged again (unknown false). It must not block the probe worker.
type UnknownNotifier func(m Monitor, rounds int, unknown bool)

// Options configures a Service. Secrets may be nil, which rejects monitors that carry headers.
type Options struct {
	Config  Config
	Store   Store
	Secrets Secrets
	Logger  *slog.Logger
	// Notify receives confirmed down and recovered transitions; nil drops them.
	Notify Notifier
	// OnDelete runs after a monitor is removed so alert state tied to it can clear.
	OnDelete func(id string)
	// Heartbeats stores heartbeat tokens and pings; nil rejects heartbeat monitors.
	Heartbeats HeartbeatStore
	// Remote probes from nodes; nil leaves every node location unanswered.
	Remote RemoteProber
	// NotifyUnknown receives long unknown runs; nil drops them.
	NotifyUnknown UnknownNotifier
	// LocalNodeID is the control plane's own node, probed as "cp".
	LocalNodeID string
	// Skip names why a target is down on purpose; nil probes everything.
	Skip SkipFunc
}

// New builds a Service.
func New(o Options) *Service {
	logger := o.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{skipFn: o.Skip, onUnknown: o.NotifyUnknown, localNode: o.LocalNodeID, remote: o.Remote, onDel: o.OnDelete, hb: o.Heartbeats, started: time.Now(), cfg: o.Config, store: o.Store, secrets: o.Secrets, logger: logger, now: time.Now,
		checker: NewChecker(o.Config), sched: NewScheduler(o.Config, nil), batcher: NewBatcher(o.Store, o.Config.BufferMax),
		tracker: NewTracker(o.Config.ConfirmFailures, o.Config.RecoveryOKs, o.Notify)}
}

// State returns the confirmed state of a monitor, or "" before its first probe.
func (s *Service) State(id string) string {
	if st := s.skipState(id); st != "" {
		return st
	}
	if s.isUnknown(id) {
		return StateUnknown
	}
	if s.tracker.Degraded(id) {
		return StateDegraded
	}
	return s.tracker.State(id)
}

// Status returns the confirmed state with its consecutive failure and success counts.
func (s *Service) Status(id string) Status {
	if st := s.skipState(id); st != "" {
		return Status{State: st}
	}
	st := s.tracker.Status(id)
	if s.isUnknown(id) {
		st.State = StateUnknown
	}
	return st
}

// Config returns the engine settings.
func (s *Service) Config() Config { return s.cfg }

// SetRawRetentionSource makes raw result retention follow fn on each prune and history read. Call before Run.
func (s *Service) SetRawRetentionSource(fn func() time.Duration) { s.rawRetentionFn = fn }

func (s *Service) rawRetention() time.Duration {
	if s.rawRetentionFn != nil {
		if d := s.rawRetentionFn(); d > 0 {
			return d
		}
	}
	return s.cfg.RawRetention
}

// The _cp/ prefix keeps monitor header secrets out of app namespaces (secrets.ControlPlanePrefix; no import, it would cycle).
func secretService(id string) string { return "_cp/monitor-" + id }
func headerKey(name string) string   { return "hdr:" + name }

// Restore marks monitors down again whose stored results ended in a confirmed outage, so a restart
// neither reports a recovery nobody saw nor resolves alerts and incidents. Call before Run.
func (s *Service) Restore(ctx context.Context) {
	list, err := s.store.ListMonitors(ctx)
	if err != nil {
		s.logger.Error("monitors: restore failed", slog.String("error", err.Error()))
		return
	}
	for _, m := range list {
		if !m.Enabled || (s.skipFn != nil && s.skipFn(ctx, m) != "") {
			continue
		}
		last, err := s.store.ListResults(ctx, m.ID, 0, max(s.cfg.ConfirmFailures, 1))
		if err != nil {
			s.logger.Warn("monitors: restore state failed", slog.String("monitor", m.ID), slog.String("error", err.Error()))
			continue
		}
		if reason, down := confirmedDown(m, last, s.cfg.ConfirmFailures); down {
			s.tracker.Force(m, true, reason, false)
		}
	}
}

// confirmedDown reads newest-first results by the same rule the live tracker confirms with.
func confirmedDown(m Monitor, last []Result, confirm int) (string, bool) {
	if len(last) == 0 || last[0].OK {
		return "", false
	}
	// Heartbeat and certificate verdicts are forced down on one result.
	if m.Kind == KindHeartbeat || (m.Kind == KindTLS && certVerdict(last[0].Reason)) {
		return last[0].Reason, true
	}
	if len(last) < confirm {
		return "", false
	}
	for _, r := range last[:max(confirm, 1)] {
		if r.OK {
			return "", false
		}
	}
	return last[0].Reason, true
}

// Run schedules every stored monitor and blocks until ctx ends.
func (s *Service) Run(ctx context.Context) {
	list, err := s.store.ListMonitors(ctx)
	if err != nil {
		s.logger.Error("monitors: load failed", slog.String("error", err.Error()))
	}
	for _, m := range list {
		s.sched.Add(m, s.now())
	}
	jobs := make(chan Monitor, s.cfg.Workers*2)
	var wg sync.WaitGroup
	for i := 0; i < s.cfg.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for m := range jobs {
				s.probe(ctx, m)
			}
		}()
	}
	var bg sync.WaitGroup
	bg.Add(2)
	go func() { defer bg.Done(); s.flushLoop(ctx) }()
	go func() { defer bg.Done(); s.pruneLoop(ctx) }()

	tick := time.NewTicker(s.cfg.TickInterval)
	defer tick.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-tick.C:
			for _, m := range s.sched.Due(s.now()) {
				select {
				case jobs <- m:
				default:
					s.sched.Done(m.ID)
				}
			}
		}
	}
	close(jobs)
	wg.Wait()
	bg.Wait()
	flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cfg.FlushInterval)
	defer cancel()
	if err := s.batcher.Flush(flushCtx); err != nil {
		s.logger.Warn("monitors: final flush failed", slog.String("error", err.Error()))
	}
}

func (s *Service) probe(ctx context.Context, m Monitor) {
	defer s.sched.Done(m.ID)
	if m.Kind == KindHeartbeat {
		s.probeHeartbeat(ctx, m)
		return
	}
	if s.skipProbe(ctx, m) {
		return
	}
	m, headers, err := s.probeTarget(ctx, m)
	if errors.Is(err, errNoProbe) {
		return
	}
	if err != nil {
		r := Result{MonitorID: m.ID, At: s.now().Unix(), Reason: ReasonSecretMissing}
		s.batcher.Add(r)
		s.tracker.Observe(m, r)
		return
	}
	if locations := s.canonicalLocations(m.Locations()); usesNodes(locations) {
		s.probeLocations(ctx, m, locations, headers)
		return
	}
	r := s.checker.Check(ctx, m, headers)
	s.batcher.Add(r)
	if m.Kind == KindTLS && certVerdict(r.Reason) {
		// A certificate verdict is already a settled fact, so it skips sample confirmation.
		s.tracker.Force(m, !r.OK, r.Reason, r.Degraded)
		return
	}
	s.tracker.Observe(m, r)
}

// errNoProbe means the monitor was removed or paused after its round was queued.
var errNoProbe = errors.New("monitors: nothing to probe")

// probeTarget returns the definition and header values to probe with. A queued copy can be older than
// the stored values, so a monitor with headers is read again together with them.
func (s *Service) probeTarget(ctx context.Context, queued Monitor) (Monitor, map[string]string, error) {
	if len(secretNames(queued)) == 0 {
		return queued, nil, nil
	}
	defer s.locks.lock(queued.ID)()
	m, err := s.store.GetMonitor(ctx, queued.ID)
	if errors.Is(err, ErrNotFound) || err == nil && !m.Enabled {
		return queued, nil, errNoProbe
	}
	if err != nil {
		return queued, nil, err
	}
	headers, err := s.resolveHeaders(ctx, m)
	return m, headers, err
}

func (s *Service) resolveHeaders(ctx context.Context, m Monitor) (map[string]string, error) {
	names := secretNames(m)
	if len(names) == 0 {
		return nil, nil
	}
	if s.secrets == nil {
		return nil, errors.New("secrets unavailable")
	}
	out := make(map[string]string, len(names))
	for _, n := range names {
		v, err := s.secrets.Resolve(ctx, secretService(m.ID), storeKey(n))
		if err != nil {
			return nil, err
		}
		out[n] = v
	}
	return out, nil
}

func (s *Service) flushLoop(ctx context.Context) {
	t := time.NewTicker(s.cfg.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.batcher.Flush(ctx); err != nil && ctx.Err() == nil {
				s.logger.Warn("monitors: flush failed", slog.String("error", err.Error()), slog.Uint64("dropped", s.batcher.Dropped()))
			}
		}
	}
}

func (s *Service) pruneLoop(ctx context.Context) {
	t := time.NewTicker(s.cfg.PruneInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Prune(ctx); err != nil && ctx.Err() == nil {
				s.logger.Warn("monitors: prune failed", slog.String("error", err.Error()))
			}
		}
	}
}

// Prune deletes expired raw results and hourly rollups in bounded batches.
func (s *Service) Prune(ctx context.Context) error {
	list, err := s.store.ListMonitors(ctx)
	if err != nil {
		return fmt.Errorf("monitors: list for prune: %w", err)
	}
	now := s.now()
	rawBefore := now.Add(-s.rawRetention()).Unix()
	hourBefore := HourBucket(now.Add(-s.cfg.HourRetention).Unix())
	for _, m := range list {
		for {
			n, err := s.store.PruneResults(ctx, m.ID, rawBefore, s.cfg.PruneBatch)
			if err != nil {
				return err
			}
			if n < s.cfg.PruneBatch {
				break
			}
		}
		if ls, ok := s.store.(LocationStore); ok {
			for {
				n, err := ls.PruneLocationResults(ctx, m.ID, rawBefore, s.cfg.PruneBatch)
				if err != nil {
					return err
				}
				if n < s.cfg.PruneBatch {
					break
				}
			}
		}
		for {
			n, err := s.store.PruneRollups(ctx, m.ID, hourBefore, s.cfg.PruneBatch)
			if err != nil {
				return err
			}
			if n < s.cfg.PruneBatch {
				break
			}
		}
	}
	return nil
}

// CreateInput is a monitor definition plus its header values, which are stored encrypted and never returned.
type CreateInput struct {
	Monitor Monitor
	Headers map[string]string
	// Steps parallels Monitor.Spec.Steps for api monitors. Nil on update leaves the steps as stored.
	Steps []StepValues
}

// canonicalHeaders returns the header values by canonical name, plus the sorted names.
func (s *Service) canonicalHeaders(in map[string]string) (map[string]string, []string, error) {
	if len(in) > 0 && s.secrets == nil {
		return nil, nil, errInvalidf("the secrets store is not available, headers cannot be stored")
	}
	headers := make(map[string]string, len(in))
	for k, v := range in {
		if len(v) > s.cfg.HeaderMaxBytes {
			return nil, nil, errInvalidf("header value too long (APP_MONITOR_HEADER_MAX_BYTES)")
		}
		headers[http.CanonicalHeaderKey(k)] = v
	}
	var names []string
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	return headers, names, nil
}

// admit normalizes m and applies every check a definition must pass, including the target address guard.
func (s *Service) admit(ctx context.Context, m Monitor) (Monitor, error) {
	m = Normalize(m)
	m.Spec.Locations = s.canonicalLocations(m.Spec.Locations)
	if err := Validate(m, s.cfg); err != nil {
		return Monitor{}, err
	}
	if err := ValidateTarget(ctx, m); err != nil {
		return Monitor{}, err
	}
	return m, nil
}

// Create validates, stores and schedules a monitor.
func (s *Service) Create(ctx context.Context, in CreateInput) (Monitor, error) {
	m := in.Monitor
	headers, names, err := s.canonicalHeaders(in.Headers)
	if err != nil {
		return Monitor{}, err
	}
	m.Spec.HeaderNames = names
	if m.Kind == KindAPI {
		if len(in.Headers) > 0 {
			return Monitor{}, errInvalidf("an api monitor takes headers on its steps")
		}
		m.Spec.Steps = append([]Step(nil), m.Spec.Steps...)
		if headers, err = s.stepValues(ctx, m.Spec.Steps, in.Steps, Monitor{}); err != nil {
			return Monitor{}, err
		}
	}
	if m, err = s.admit(ctx, m); err != nil {
		return Monitor{}, err
	}
	if err := checkStepRefs(m.Spec.Steps, headers); err != nil {
		return Monitor{}, err
	}
	if m.Kind == KindHeartbeat && s.hb == nil {
		return Monitor{}, fmt.Errorf("%w: heartbeat monitors are not available on this server", ErrInvalid)
	}
	n, err := s.store.CountMonitors(ctx)
	if err != nil {
		return Monitor{}, err
	}
	if n >= s.cfg.MaxCount {
		return Monitor{}, fmt.Errorf("%w: at most %d monitors (APP_MONITOR_MAX_COUNT)", ErrLimit, s.cfg.MaxCount)
	}
	id, err := newID()
	if err != nil {
		return Monitor{}, err
	}
	m.ID, m.CreatedAt = id, s.now().UTC()
	for name, v := range headers {
		if err := s.secrets.SetValue(ctx, secretService(id), storeKey(name), v); err != nil {
			_ = s.secrets.DeleteAll(ctx, secretService(id))
			return Monitor{}, fmt.Errorf("monitors: store header: %w", err)
		}
	}
	if err := s.store.SaveMonitor(ctx, m); err != nil {
		if s.secrets != nil {
			_ = s.secrets.DeleteAll(ctx, secretService(id))
		}
		return Monitor{}, err
	}
	if m.Kind == KindHeartbeat {
		token, err := newPingToken()
		if err == nil {
			err = s.hb.SaveHeartbeatToken(ctx, id, HashPingToken(token), s.now().Unix())
		}
		if err != nil {
			_ = s.store.DeleteMonitor(ctx, id)
			return Monitor{}, err
		}
		m.PingToken = token
	}
	s.sched.Add(m, s.now())
	return m, nil
}

// Update replaces the definition of a stored monitor and reschedules it. edit builds the new definition
// from the stored one under the monitor's lock, so concurrent changes never mix. History, kind and the
// heartbeat token stay. Nil Headers keeps the stored values; a non-nil map replaces them all.
func (s *Service) Update(ctx context.Context, id string, edit func(cur Monitor) (CreateInput, error)) (Monitor, error) {
	defer s.locks.lock(id)()
	cur, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		return Monitor{}, err
	}
	in, err := edit(cur)
	if err != nil {
		return Monitor{}, err
	}
	m := in.Monitor
	if m.Kind != cur.Kind {
		return Monitor{}, errInvalidf("kind cannot be changed, create a new monitor")
	}
	m.ID, m.CreatedAt, m.PingToken, m.Spec.HeaderNames = cur.ID, cur.CreatedAt, "", cur.Spec.HeaderNames
	var headers map[string]string
	newSteps := m.Kind == KindAPI && in.Steps != nil
	replace := in.Headers != nil || newSteps
	if m.Kind == KindAPI && len(in.Headers) > 0 {
		return Monitor{}, errInvalidf("an api monitor takes headers on its steps")
	}
	if newSteps {
		m.Spec.Steps = append([]Step(nil), m.Spec.Steps...)
		if headers, err = s.stepValues(ctx, m.Spec.Steps, in.Steps, cur); err != nil {
			return Monitor{}, err
		}
	} else if m.Kind == KindAPI {
		m.Spec.Steps = cur.Spec.Steps
	} else if in.Headers != nil {
		if headers, m.Spec.HeaderNames, err = s.canonicalHeaders(in.Headers); err != nil {
			return Monitor{}, err
		}
	} else if len(cur.Spec.HeaderNames) > 0 && !sameOrigin(cur.Spec.URL, m.Spec.URL) {
		// Values are write only, so an edit must not send them to a host they were not entered for.
		return Monitor{}, errInvalidf("the url points at another origin, send the headers again or clear them")
	}
	if m, err = s.admit(ctx, m); err != nil {
		return Monitor{}, err
	}
	if newSteps {
		if err := checkStepRefs(m.Spec.Steps, headers); err != nil {
			return Monitor{}, err
		}
	}
	// A client that goes away must not leave the change half stored.
	ctx = context.WithoutCancel(ctx)
	if !replace {
		err = s.store.SaveMonitor(ctx, m)
	} else {
		err = s.saveWithHeaders(ctx, cur, m, headers)
	}
	if err != nil {
		return Monitor{}, err
	}
	s.reschedule(m)
	return m, nil
}

// saveWithHeaders swaps the definition and its header values. The old values go first and the new ones
// come last, so a crash at any step leaves a value missing, never one paired with the wrong url.
func (s *Service) saveWithHeaders(ctx context.Context, cur, next Monitor, headers map[string]string) error {
	old := map[string]string{}
	if s.secrets != nil {
		for _, name := range secretNames(cur) {
			// An unreadable value cannot be put back, but must not block replacing it.
			if v, err := s.secrets.Resolve(ctx, secretService(cur.ID), storeKey(name)); err == nil {
				old[name] = v
			}
		}
	}
	err := s.deleteHeaders(ctx, cur)
	if err == nil {
		err = s.store.SaveMonitor(ctx, next)
	}
	if err == nil {
		err = s.setHeaders(ctx, next.ID, headers)
	}
	if err == nil {
		return nil
	}
	undo := s.deleteHeaders(ctx, next)
	if undo == nil {
		undo = s.store.SaveMonitor(ctx, cur)
	}
	if undo == nil {
		undo = s.setHeaders(ctx, cur.ID, old)
	}
	if undo != nil {
		s.logger.Error("monitors: undo a failed edit failed, send the headers again", slog.String("monitor", cur.ID), slog.String("error", undo.Error()))
	}
	return err
}

func (s *Service) setHeaders(ctx context.Context, id string, headers map[string]string) error {
	for name, v := range headers {
		if err := s.secrets.SetValue(ctx, secretService(id), storeKey(name), v); err != nil {
			return fmt.Errorf("monitors: store header: %w", err)
		}
	}
	return nil
}

func (s *Service) deleteHeaders(ctx context.Context, m Monitor) error {
	if s.secrets == nil {
		return nil
	}
	for _, name := range secretNames(m) {
		if err := s.secrets.DeleteValue(ctx, secretService(m.ID), storeKey(name)); err != nil {
			return fmt.Errorf("monitors: delete header: %w", err)
		}
	}
	return nil
}

// sameOrigin compares scheme, host and port, with default ports filled in.
func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443"}[u.Scheme]
	}
	return ua.Scheme == ub.Scheme && strings.EqualFold(ua.Hostname(), ub.Hostname()) && port(ua) == port(ub)
}

// reschedule applies a stored change to the running schedule.
func (s *Service) reschedule(m Monitor) {
	s.sched.Add(m, s.now())
	// The edit may point elsewhere or pause it, so the next round decides again.
	s.clearSkip(m.ID)
	if !m.Enabled {
		// A paused monitor runs no rounds, so an open unknown alert would never clear.
		s.trackUnknown(m, false)
	}
}

// StatusLink is the per-monitor status page link setting.
type StatusLink struct {
	Enabled         bool
	ConfirmFailures int
	RecoverySeconds int
}

// SetStatusLink changes only the status page link settings of a stored monitor.
func (s *Service) SetStatusLink(ctx context.Context, id string, l StatusLink) (Monitor, error) {
	defer s.locks.lock(id)()
	m, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		return Monitor{}, err
	}
	m.Spec.StatusLink, m.Spec.LinkConfirmFailures, m.Spec.LinkRecoverySeconds = l.Enabled, l.ConfirmFailures, l.RecoverySeconds
	if err := Validate(m, s.cfg); err != nil {
		return Monitor{}, err
	}
	if err := s.store.SaveMonitor(ctx, m); err != nil {
		return Monitor{}, err
	}
	return m, nil
}

// SetEnabled pauses or resumes a stored monitor and updates the schedule at once.
func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) (Monitor, error) {
	defer s.locks.lock(id)()
	m, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		return Monitor{}, err
	}
	m.Enabled = enabled
	if err := s.store.SaveMonitor(ctx, m); err != nil {
		return Monitor{}, err
	}
	s.reschedule(m)
	return m, nil
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("monitors: mint id: %w", err)
	}
	return "mon_" + hex.EncodeToString(b), nil
}

// List returns every monitor.
func (s *Service) List(ctx context.Context) ([]Monitor, error) { return s.store.ListMonitors(ctx) }

// Get returns one monitor or ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Monitor, error) {
	return s.store.GetMonitor(ctx, id)
}

// Delete removes a monitor, its history and its stored header values.
func (s *Service) Delete(ctx context.Context, id string) error {
	defer s.locks.lock(id)()
	if err := s.store.DeleteMonitor(ctx, id); err != nil {
		return err
	}
	s.sched.Remove(id)
	s.tracker.Forget(id)
	s.forgetUnknown(id)
	s.clearSkip(id)
	if s.onDel != nil {
		s.onDel(id)
	}
	if s.secrets != nil {
		if err := s.secrets.DeleteAll(ctx, secretService(id)); err != nil {
			s.logger.Warn("monitors: delete header secrets failed", slog.String("monitor", id), slog.String("error", err.Error()))
		}
	}
	return nil
}

// History is the recent raw results plus hourly rollups for a window.
type History struct {
	Raw       []Result
	Rollup    []Rollup
	Locations []LocationResult
}

// Results returns history for the last window, clamped to the retention periods and the limit cap.
func (s *Service) Results(ctx context.Context, id string, window time.Duration, limit int) (History, error) {
	if _, err := s.store.GetMonitor(ctx, id); err != nil {
		return History{}, err
	}
	if limit <= 0 || limit > s.cfg.ResultsMaxLimit {
		limit = s.cfg.ResultsMaxLimit
	}
	if window <= 0 || window > s.cfg.HourRetention {
		window = s.cfg.HourRetention
	}
	now := s.now()
	rawSince := now.Add(-min(window, s.rawRetention())).Unix()
	raw, err := s.store.ListResults(ctx, id, rawSince, limit)
	if err != nil {
		return History{}, err
	}
	rows := int(window/time.Hour) + 2
	roll, err := s.store.ListRollups(ctx, id, HourBucket(now.Add(-window).Unix()), rows)
	if err != nil {
		return History{}, err
	}
	h := History{Raw: raw, Rollup: roll}
	if ls, ok := s.store.(LocationStore); ok {
		if h.Locations, err = ls.ListLocationResults(ctx, id, rawSince, limit); err != nil {
			return History{}, err
		}
	}
	return h, nil
}
