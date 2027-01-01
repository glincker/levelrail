package statuspage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// Store is what Service reads and writes. *store.DB satisfies it.
type Store interface {
	GetStatusPageSettings(ctx context.Context) (store.StatusPageSettings, error)
	ListStatusComponents(ctx context.Context) ([]store.StatusComponent, error)
	ListStatusGroups(ctx context.Context) ([]store.StatusGroup, error)
	AddStatusSamples(ctx context.Context, componentID, day string, ok, degraded, down int) error
	ListStatusDaily(ctx context.Context, sinceDay string) ([]store.StatusDaily, error)
	PruneStatusDaily(ctx context.Context, beforeDay string) error
	ListPublicStatusIncidents(ctx context.Context, limit int) ([]store.StatusIncident, error)
	ListPublicStatusIncidentUpdates(ctx context.Context) ([]store.StatusIncidentUpdate, error)
	ListStatusPages(ctx context.Context) ([]store.StatusSubPage, error)
	StatusComponentPages(ctx context.Context) (map[string]string, error)
}

// AppSource reports an app's current status as one of the status constants.
type AppSource interface {
	AppStatus(ctx context.Context, name string) (string, error)
}

// SleepSource tells whether a check host belongs to an app asleep by design.
type SleepSource interface {
	SleepingHost(ctx context.Context, host string) (asleep, wakeFailed bool)
}

// DomainSource is the existing DNS domain check.
type DomainSource interface {
	CheckDomainStatus(ctx context.Context, domain string) (string, error)
}

// MonitorSource reports a monitor's confirmed state: up, suspect, down, recovering, or "" when unknown.
type MonitorSource interface {
	MonitorState(ctx context.Context, id string) string
}

// Config tunes sampling and caching; zero values take the defaults.
type Config struct {
	SampleInterval time.Duration
	CacheTTL       time.Duration
	CheckTimeout   time.Duration
	Parallelism    int
}

// Defaults for Config, overridable via environment in cmd/levelrail.
const (
	DefaultSampleInterval = time.Minute
	DefaultCacheTTL       = 30 * time.Second
	DefaultCheckTimeout   = 8 * time.Second
	defaultParallelism    = 8
)

// Service samples component health and builds the public View.
type Service struct {
	store       Store
	apps        AppSource
	domains     DomainSource
	client      *http.Client
	cfg         Config
	logger      *slog.Logger
	now         func() time.Time
	windows     WindowSource
	monitors    MonitorSource
	sleep       SleepSource
	historyDays func(context.Context) int

	mu        sync.Mutex
	current   map[string]string
	cached    *View
	cachedAt  time.Time
	hist      *View
	histAt    time.Time
	enabled   bool
	enabledAt time.Time
	enabledOK bool
	pages     map[pageCacheKey]pageCacheEntry
	// gen bumps on Invalidate so a read that started before it never caches its stale result.
	gen uint64
}

// New builds a Service. apps and domains may be nil, in which case
// components of that kind report unknown.
func New(st Store, apps AppSource, domains DomainSource, cfg Config, logger *slog.Logger) *Service {
	if cfg.SampleInterval <= 0 {
		cfg.SampleInterval = DefaultSampleInterval
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = DefaultCacheTTL
	}
	if cfg.CheckTimeout <= 0 {
		cfg.CheckTimeout = DefaultCheckTimeout
	}
	if cfg.Parallelism <= 0 {
		cfg.Parallelism = defaultParallelism
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: st, apps: apps, domains: domains, client: netguard.NewClient(), cfg: cfg, logger: logger,
		now: time.Now, current: map[string]string{}}
}

// Invalidate drops the cached view so the next read reflects a management change.
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.cached, s.hist, s.pages = nil, nil, nil
	s.enabledOK = false
	s.gen++
	s.mu.Unlock()
}

// Run samples every component on the configured interval until ctx ends. It schedules ticks on a timer and returns at once.
func (s *Service) Run(ctx context.Context) error {
	footprint.After(ctx, s.cfg.SampleInterval, s.cfg.SampleInterval, func(ctx context.Context) {
		if err := s.Sample(ctx); err != nil {
			s.logger.Warn("statuspage: sample failed", slog.String("error", err.Error()))
		}
	})
	return nil
}

// Sample probes every component once and records the result. It does
// nothing while the page is disabled.
func (s *Service) Sample(ctx context.Context) error {
	settings, err := s.store.GetStatusPageSettings(ctx)
	if err != nil {
		return fmt.Errorf("statuspage: load settings: %w", err)
	}
	if !settings.Enabled {
		on, err := s.anyPageEnabled(ctx)
		if err != nil || !on {
			return err
		}
	}
	comps, err := s.store.ListStatusComponents(ctx)
	if err != nil {
		return fmt.Errorf("statuspage: list components: %w", err)
	}

	results := make([]string, len(comps))
	sem := make(chan struct{}, s.cfg.Parallelism)
	var wg sync.WaitGroup
	for i, c := range comps {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = s.probe(ctx, c)
		}()
	}
	wg.Wait()

	day := s.now().UTC().Format("2006-01-02")
	current := make(map[string]string, len(comps))
	var errs []error
	for i, c := range comps {
		current[c.ID] = results[i]
		ok, deg, down := 0, 0, 0
		switch results[i] {
		case Operational:
			ok = 1
		case Degraded:
			deg = 1
		case Outage:
			down = 1
		default:
			continue
		}
		if err := s.store.AddStatusSamples(ctx, c.ID, day, ok, deg, down); err != nil {
			errs = append(errs, err)
		}
	}
	s.mu.Lock()
	s.current = current
	s.mu.Unlock()

	cutoff := s.now().UTC().AddDate(0, 0, -UptimeDays).Format("2006-01-02")
	if err := s.store.PruneStatusDaily(ctx, cutoff); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Service) probe(ctx context.Context, c store.StatusComponent) string {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.CheckTimeout)
	defer cancel()
	switch c.Kind {
	case KindApp:
		if s.apps == nil {
			return Unknown
		}
		st, err := s.apps.AppStatus(ctx, c.Target)
		if err != nil {
			return Unknown
		}
		return normalize(st)
	case KindDomain:
		if s.domains == nil {
			return Unknown
		}
		st, err := s.domains.CheckDomainStatus(ctx, c.Target)
		if err != nil {
			return Unknown
		}
		switch st {
		case "connected":
			return Operational
		case "unconfigured":
			return Unknown
		default:
			return Outage
		}
	case KindCheck:
		return s.httpCheck(ctx, c.Target)
	case KindMonitor:
		return s.monitorState(ctx, c.Target)
	default:
		return Unknown
	}
}

// SetMonitors lets monitor components follow the uptime monitor engine.
func (s *Service) SetMonitors(m MonitorSource) { s.monitors = m }

// monitorState maps a confirmed state; one failed sample (suspect) stays operational so a blip never shows red.
func (s *Service) monitorState(ctx context.Context, id string) string {
	if s.monitors == nil {
		return Unknown
	}
	switch s.monitors.MonitorState(ctx, id) {
	case "up", "suspect", "app_asleep":
		return Operational
	case "app_stopped":
		return Maintenance
	case "recovering", "degraded":
		return Degraded
	case "down":
		return Outage
	default:
		return Unknown
	}
}

func normalize(st string) string {
	switch st {
	case Operational, Degraded, Outage, Maintenance:
		return st
	default:
		return Unknown
	}
}

// SetSleep keeps HTTP checks from waking apps that sleep by design.
func (s *Service) SetSleep(src SleepSource) { s.sleep = src }

// SetHistoryDays reads the archive depth live, so a saved setting applies to the next build.
func (s *Service) SetHistoryDays(f func(context.Context) int) { s.historyDays = f }

func (s *Service) archiveDays(ctx context.Context) int {
	if s.historyDays != nil {
		if n := s.historyDays(ctx); n > 0 {
			return n
		}
	}
	return UptimeDays
}

func (s *Service) httpCheck(ctx context.Context, target string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Unknown
	}
	// A probe would wake the app and a sleeping app is not down, so it is not sent.
	if s.sleep != nil {
		if asleep, failed := s.sleep.SleepingHost(ctx, req.URL.Hostname()); failed {
			return Outage
		} else if asleep {
			return Operational
		}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, netguard.ErrBlockedAddress) {
			return Unknown
		}
		return Outage
	}
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode >= 500:
		return Outage
	case resp.StatusCode >= 400:
		return Degraded
	default:
		return Operational
	}
}

// View returns the public view, cached for the configured TTL.
func (s *Service) View(ctx context.Context) (View, error) {
	s.mu.Lock()
	if s.cached != nil && s.now().Sub(s.cachedAt) < s.cfg.CacheTTL {
		v := *s.cached
		s.mu.Unlock()
		return v, nil
	}
	gen := s.gen
	s.mu.Unlock()

	v, err := s.build(ctx, recentWindow)
	if err != nil {
		return View{}, err
	}
	s.mu.Lock()
	if gen == s.gen {
		s.cached, s.cachedAt = &v, s.now()
	}
	s.mu.Unlock()
	return v, nil
}

// History returns the view with the full archive window of incidents and
// maintenance, cached like View.
func (s *Service) History(ctx context.Context) (View, error) {
	s.mu.Lock()
	if s.hist != nil && s.now().Sub(s.histAt) < s.cfg.CacheTTL {
		v := *s.hist
		s.mu.Unlock()
		return v, nil
	}
	gen := s.gen
	s.mu.Unlock()
	v, err := s.build(ctx, time.Duration(s.archiveDays(ctx))*24*time.Hour)
	if err != nil {
		return View{}, err
	}
	s.mu.Lock()
	if gen == s.gen {
		s.hist, s.histAt = &v, s.now()
	}
	s.mu.Unlock()
	return v, nil
}

// Enabled reports whether the public page is switched on. The flag is held
// for the view TTL and dropped by Invalidate, so a settings save is seen at once.
func (s *Service) Enabled(ctx context.Context) (bool, error) {
	s.mu.Lock()
	if s.enabledOK && s.now().Sub(s.enabledAt) < s.cfg.CacheTTL {
		on := s.enabled
		s.mu.Unlock()
		return on, nil
	}
	gen := s.gen
	s.mu.Unlock()
	settings, err := s.store.GetStatusPageSettings(ctx)
	if err != nil {
		return false, fmt.Errorf("statuspage: load settings: %w", err)
	}
	s.mu.Lock()
	if gen == s.gen {
		s.enabled, s.enabledAt, s.enabledOK = settings.Enabled, s.now(), true
	}
	s.mu.Unlock()
	return settings.Enabled, nil
}

// PreviewView builds an uncached view regardless of the enabled flag, for the management UI.
func (s *Service) PreviewView(ctx context.Context) (View, error) { return s.build(ctx, recentWindow) }

func (s *Service) build(ctx context.Context, window time.Duration) (View, error) {
	settings, err := s.store.GetStatusPageSettings(ctx)
	if err != nil {
		return View{}, fmt.Errorf("statuspage: load settings: %w", err)
	}
	return s.buildPage(ctx, DefaultPageID, settings, window)
}

func (s *Service) buildPage(ctx context.Context, pageID string, settings store.StatusPageSettings, window time.Duration) (View, error) {
	comps, err := s.store.ListStatusComponents(ctx)
	if err != nil {
		return View{}, fmt.Errorf("statuspage: list components: %w", err)
	}
	groups, err := s.store.ListStatusGroups(ctx)
	if err != nil {
		return View{}, fmt.Errorf("statuspage: list groups: %w", err)
	}
	now := s.now().UTC()
	daily, err := s.store.ListStatusDaily(ctx, now.AddDate(0, 0, -UptimeDays).Format("2006-01-02"))
	if err != nil {
		return View{}, fmt.Errorf("statuspage: list daily: %w", err)
	}
	incidents, err := s.store.ListPublicStatusIncidents(ctx, 500)
	if err != nil {
		return View{}, fmt.Errorf("statuspage: list incidents: %w", err)
	}
	updates, err := s.store.ListPublicStatusIncidentUpdates(ctx)
	if err != nil {
		return View{}, fmt.Errorf("statuspage: list incident updates: %w", err)
	}

	owner, err := s.store.StatusComponentPages(ctx)
	if err != nil {
		return View{}, fmt.Errorf("statuspage: list page components: %w", err)
	}
	comps, incidents = scopeToPage(pageID, owner, comps, incidents)

	s.mu.Lock()
	current := make(map[string]string, len(s.current))
	for k, v := range s.current {
		current[k] = v
	}
	s.mu.Unlock()

	v := assembleWith(settings, groups, comps, daily, incidents, updates, current, now, window)
	// App and project windows are not tied to a component, so extra pages show only instance wide ones.
	return s.withWindows(ctx, v, now, window, pageID != DefaultPageID), nil
}

// assemble is the pure core of build: it maps stored data to the
// whitelisted View, dropping every internal identifier and target.
func assemble(settings store.StatusPageSettings, comps []store.StatusComponent, daily []store.StatusDaily,
	incidents []store.StatusIncident, updates []store.StatusIncidentUpdate, current map[string]string, now time.Time) View {
	return assembleWith(settings, nil, comps, daily, incidents, updates, current, now, recentWindow)
}

func assembleWith(settings store.StatusPageSettings, groups []store.StatusGroup, comps []store.StatusComponent, daily []store.StatusDaily,
	incidents []store.StatusIncident, updates []store.StatusIncidentUpdate, current map[string]string, now time.Time, window time.Duration) View {
	names := make(map[string]string, len(comps))
	dailyBy := map[string][]store.StatusDaily{}
	for _, c := range comps {
		names[c.ID] = c.DisplayName
	}
	for _, d := range daily {
		dailyBy[d.ComponentID] = append(dailyBy[d.ComponentID], d)
	}
	updatesBy := map[string][]UpdateView{}
	for _, u := range updates {
		updatesBy[u.IncidentID] = append(updatesBy[u.IncidentID], UpdateView{Status: u.Status, Body: u.Body, At: u.CreatedAt.UTC()})
	}

	v := View{Title: settings.Title, Description: settings.Description, GeneratedAt: now,
		Accent: settings.Accent, LogoURL: settings.LogoURL, About: settings.About, Website: settings.Website,
		NoIndex: settings.NoIndex, PoweredBy: settings.PoweredBy,
		Components: []ComponentView{}, Incidents: []IncidentView{}, Maintenance: []IncidentView{}}
	if v.Title == "" {
		v.Title = "Service status"
	}

	impact := map[string]string{}
	inMaintenance := map[string]bool{}
	for _, inc := range incidents {
		view := incidentView(inc, names, updatesBy[inc.ID])
		inc.Status = EffectiveStatus(inc, now)
		view.Status = inc.Status
		switch inc.Kind {
		case MaintenanceKind:
			if inc.Status == StatusCompleted && now.Sub(endOrStart(inc)) > window {
				continue
			}
			v.Maintenance = append(v.Maintenance, view)
			if maintenanceActive(inc, now) {
				for _, id := range inc.ComponentIDs {
					inMaintenance[id] = true
				}
			}
		default:
			if inc.Status == StatusResolved && inc.ResolvedAt != nil && now.Sub(*inc.ResolvedAt) > window {
				continue
			}
			v.Incidents = append(v.Incidents, view)
			if inc.Status != StatusResolved {
				for _, id := range inc.ComponentIDs {
					impact[id] = maxStatus(impact[id], impactStatus(inc.Impact))
				}
			}
		}
	}

	comps = orderByGroup(comps, groups)
	groupNames := make(map[string]string, len(groups))
	for _, g := range groups {
		groupNames[g.ID] = g.Name
	}
	statuses := make([]string, 0, len(comps))
	for _, c := range comps {
		status := current[c.ID]
		if status == "" {
			status = Unknown
		}
		if o, ok := impact[c.ID]; ok {
			status = combine(status, o)
		}
		if inMaintenance[c.ID] {
			status = Maintenance
		}
		days, up := buildBars(dailyBy[c.ID], now)
		if up == nil && (status == Operational || status == Unknown) {
			status = NoData
		}
		v.Components = append(v.Components, ComponentView{ID: c.ID, Name: c.DisplayName, Description: c.Description,
			Group: groupNames[c.GroupID], Status: status, Uptime90: up, Days: days})
		statuses = append(statuses, status)
	}
	v.Status = OverallStatus(statuses)
	v.StatusText = StatusText(v.Status)
	return v
}

// EffectiveStatus is the status a reader sees: scheduled maintenance whose end passed is over, even if nobody closed it.
func EffectiveStatus(i store.StatusIncident, now time.Time) string {
	if i.Kind == MaintenanceKind && i.Status == StatusScheduled && i.EndsAt != nil && !now.Before(*i.EndsAt) {
		return StatusCompleted
	}
	return i.Status
}

// endOrStart is when maintenance finished: the recorded completion, else the planned end.
func endOrStart(i store.StatusIncident) time.Time {
	if i.ResolvedAt != nil {
		return *i.ResolvedAt
	}
	if i.EndsAt != nil {
		return *i.EndsAt
	}
	return i.StartsAt
}

func maintenanceActive(i store.StatusIncident, now time.Time) bool {
	if i.Status == StatusInProgress {
		return true
	}
	return i.Status == StatusScheduled && !now.Before(i.StartsAt) && (i.EndsAt == nil || now.Before(*i.EndsAt))
}

func maxStatus(a, b string) string {
	if severity(b) > severity(a) {
		return b
	}
	return a
}

// combine returns the worse of the probe result and the operator-declared impact.
func combine(probe, override string) string {
	if severity(override) > severity(probe) || probe == Unknown && override != Operational {
		return override
	}
	return probe
}

func incidentView(i store.StatusIncident, names map[string]string, updates []UpdateView) IncidentView {
	comps := make([]string, 0, len(i.ComponentIDs))
	for _, id := range i.ComponentIDs {
		if n, ok := names[id]; ok {
			comps = append(comps, n)
		}
	}
	if updates == nil {
		updates = []UpdateView{}
	}
	return IncidentView{ID: i.ID, Title: i.Title, Status: i.Status, Impact: i.Impact, StartsAt: i.StartsAt.UTC(),
		EndsAt: i.EndsAt, ResolvedAt: i.ResolvedAt, Components: comps, Updates: updates}
}

// orderByGroup lists ungrouped components first, then each group in its
// sort order, keeping the stored order inside every bucket.
func orderByGroup(comps []store.StatusComponent, groups []store.StatusGroup) []store.StatusComponent {
	if len(groups) == 0 {
		return comps
	}
	rank := make(map[string]int, len(groups))
	for i, g := range groups {
		rank[g.ID] = i + 1
	}
	out := append([]store.StatusComponent(nil), comps...)
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].GroupID] < rank[out[j].GroupID] })
	return out
}
