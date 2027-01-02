// build: ebe7e3971cc8

package proxyroutes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Route targets.
const (
	TargetApp        = "app"
	TargetDashboard  = "dashboard"
	TargetStandalone = "standalone"
)

// StandaloneLister is optional on SyncStore: standalone domains reach the
// ingress through the managing proxy like app domains do.
type StandaloneLister interface {
	ListStandaloneDomains(ctx context.Context) ([]store.StandaloneDomain, error)
}

// PreviousDashboardLister is optional on SyncStore: hosts the dashboard moved
// away from stay reachable through the managing proxy too.
type PreviousDashboardLister interface {
	PreviousDashboardHosts(ctx context.Context) ([]string, error)
}

// RedirectLister is optional on SyncStore: domains with a redirect skip the
// http to https hop so the visitor gets a single redirect.
type RedirectLister interface {
	ListDomainRedirects(ctx context.Context) ([]store.DomainRedirect, error)
}

// WithStandalone appends standalone domains not already listed, sorted.
func WithStandalone(targets []Target, domains []store.StandaloneDomain) []Target {
	seen := make(map[string]bool, len(targets))
	for _, t := range targets {
		seen[strings.ToLower(t.Domain)] = true
	}
	for _, d := range domains {
		if d.Domain == "" || seen[strings.ToLower(d.Domain)] {
			continue
		}
		seen[strings.ToLower(d.Domain)] = true
		targets = append(targets, Target{Domain: d.Domain, Kind: TargetStandalone})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Domain < targets[j].Domain })
	return targets
}

// Per-domain file states.
const (
	StateMissing = "missing"
	StateWritten = "written"
	StateStale   = "stale"
	StateError   = "error"
)

// Audit row fields for files written into an external proxy's directory.
const (
	auditActorType  = "system"
	auditActorID    = "proxy-routes"
	auditActorName  = "Managed proxy routes"
	auditClientKind = "system"
	auditMethod     = "EVENT"
	auditPathPrefix = "/api/v1/system/proxy-integration/domains/"
)

// SyncStore is the persistence the syncer reads and writes.
type SyncStore interface {
	GetProxyIntegrationSettings(ctx context.Context) (store.ProxyIntegrationSettings, error)
	GetIngressSettings(ctx context.Context) (store.IngressSettings, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	ListStaticSites(ctx context.Context) ([]store.StaticSite, error)
	ListProxyRouteStatus(ctx context.Context) ([]store.ProxyRouteStatus, error)
	MarkProxyRouteWritten(ctx context.Context, domain, target, fileName string, at time.Time, changed bool) error
	MarkProxyRouteFailed(ctx context.Context, domain, target, lastError string) error
	DeleteProxyRouteStatus(ctx context.Context, domain string) error
	SaveAuditEntry(ctx context.Context, e store.AuditEntry) error
	// ProxyReloadPending names the container whose files changed on disk and
	// have not been loaded yet, or "".
	ProxyReloadPending(ctx context.Context) (string, error)
	SetProxyReloadPending(ctx context.Context, container string) error
}

// Target is one domain this instance serves and where it goes.
type Target struct {
	Domain string
	Kind   string
	App    string
	// Redirect is set from the domain's redirect state on every plan.
	Redirect bool
}

// Key is the target column stored per domain ("app:web" or "dashboard").
func (t Target) Key() string {
	if t.Kind == TargetApp {
		return TargetApp + ":" + t.App
	}
	return t.Kind
}

// Syncer converges the proxy's directory on the domains this instance serves.
type Syncer struct {
	Store     SyncStore
	NS        Namespace
	Ingress   Listener
	Dashboard Listener
	// Unit is the systemd unit named in upstream drop-in fixes.
	Unit string
	// RouterPriority 0 means DefaultRouterPriority.
	RouterPriority int
	// Unrouted reports whether the opt in catch-all file is wanted; nil is off.
	Unrouted         func(context.Context) bool
	UnroutedPriority int
	Logger           *slog.Logger
	// Exec validates and reloads a managed proxy that needs it (nginx); nil
	// makes such a provider refuse to write anything.
	Exec Exec
	// RetryGap is how long Retry leaves the nudged file in place before
	// restoring it, so the proxy sees two distinct configurations.
	RetryGap time.Duration

	// mu serialises passes from the reconciler and the API on one directory.
	mu sync.Mutex
	// held is the last change set the proxy rejected; guarded by mu.
	held *heldChange
}

// Item is one planned route.
type Item struct {
	Target
	File     string
	Upstream string
	Content  []byte
	Err      error
}

// Plan is what the directory should hold under the current settings.
type Plan struct {
	Settings store.ProxyIntegrationSettings
	Provider Provider
	Dir      *Dir
	DirErr   error
	Items    []Item
}

// Targets lists every domain routed by this instance: app and static site
// domains, then the primary domain to the dashboard. First claim wins.
func Targets(services []store.DesiredService, sites []store.StaticSite, primary string) []Target {
	seen := map[string]bool{}
	var out []Target
	add := func(t Target) {
		key := strings.ToLower(t.Domain)
		if t.Domain == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, t)
	}
	for _, s := range services {
		if store.IsCanaryService(s.Name) {
			continue
		}
		for _, d := range s.Domains {
			add(Target{Domain: d, Kind: TargetApp, App: s.Name})
		}
	}
	for _, s := range sites {
		for _, d := range s.Domains {
			add(Target{Domain: d, Kind: TargetApp, App: s.Name})
		}
	}
	add(Target{Domain: primary, Kind: TargetDashboard})
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

// PathFromSettings is the upstream path implied by a saved upstream host.
func PathFromSettings(host, unit string) UpstreamPath {
	p := UpstreamPath{Host: host, Unit: unit}
	if ip := net.ParseIP(host); ip != nil {
		p.IP = host
		p.HostNetwork = ip.IsLoopback()
	}
	return p
}

// Plan reads the settings and the routed domains and renders every file.
func (s *Syncer) Plan(ctx context.Context) (Plan, error) {
	settings, err := s.Store.GetProxyIntegrationSettings(ctx)
	if err != nil {
		return Plan{}, err
	}
	return s.PlanFor(ctx, settings, providerOfSettings(settings))
}

// providerOfSettings is the provider a saved mode selects; Traefik while off.
func providerOfSettings(settings store.ProxyIntegrationSettings) Provider {
	if p, ok := ProviderForMode(settings.Mode); ok {
		return p
	}
	return traefikProvider{}
}

// PlanFor renders every routed domain with prov under settings, without
// saving anything.
func (s *Syncer) PlanFor(ctx context.Context, settings store.ProxyIntegrationSettings, prov Provider) (Plan, error) {
	ingress, err := s.Store.GetIngressSettings(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("proxyroutes: ingress settings: %w", err)
	}
	services, err := s.Store.ListDesiredServices(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("proxyroutes: services: %w", err)
	}
	sites, err := s.Store.ListStaticSites(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("proxyroutes: static sites: %w", err)
	}
	p := Plan{Settings: settings, Provider: prov}
	if settings.DynamicDir != "" {
		p.Dir, p.DirErr = OpenDirExt(s.NS, settings.DynamicDir, prov.Ext())
	} else {
		p.DirErr = errors.New("no dynamic configuration directory is set")
	}
	path := PathFromSettings(settings.UpstreamHost, s.Unit)
	targets := Targets(services, sites, ingress.PrimaryDomain)
	if sl, ok := s.Store.(StandaloneLister); ok {
		extra, err := sl.ListStandaloneDomains(ctx)
		if err != nil {
			return Plan{}, fmt.Errorf("proxyroutes: standalone domains: %w", err)
		}
		targets = WithStandalone(targets, extra)
	}
	// Last, so a host an app or standalone domain names keeps its own target.
	if pl, ok := s.Store.(PreviousDashboardLister); ok {
		previous, err := pl.PreviousDashboardHosts(ctx)
		if err != nil {
			return Plan{}, fmt.Errorf("proxyroutes: previous dashboard hosts: %w", err)
		}
		for _, h := range previous {
			if !slices.ContainsFunc(targets, func(t Target) bool { return strings.EqualFold(t.Domain, h) }) {
				targets = append(targets, Target{Domain: h, Kind: TargetDashboard})
			}
		}
	}
	redirected := map[string]bool{}
	if rl, ok := s.Store.(RedirectLister); ok {
		rows, err := rl.ListDomainRedirects(ctx)
		if err != nil {
			return Plan{}, fmt.Errorf("proxyroutes: domain redirects: %w", err)
		}
		for _, r := range rows {
			redirected[strings.ToLower(r.Domain)] = true
		}
	}
	for _, t := range targets {
		t.Redirect = redirected[strings.ToLower(t.Domain)]
		p.Items = append(p.Items, s.render(prov, settings, path, t))
	}
	return p, nil
}

func (s *Syncer) render(prov Provider, settings store.ProxyIntegrationSettings, path UpstreamPath, t Target) Item {
	return s.renderPrio(prov, settings, path, t, s.RouterPriority)
}

func (s *Syncer) renderPrio(prov Provider, settings store.ProxyIntegrationSettings, path UpstreamPath, t Target, prio int) Item {
	it := Item{Target: t}
	name, err := s.NS.FileNameExt(t.Domain, prov.Ext())
	if err != nil {
		it.Err = err
		return it
	}
	it.File = name
	l := s.Ingress
	if t.Kind == TargetDashboard {
		l = s.Dashboard
	}
	if it.Upstream, it.Err = path.Resolve(l); it.Err != nil {
		return it
	}
	it.Content, it.Err = prov.Render(s.NS, Route{
		Domain: t.Domain, EntrypointHTTP: settings.EntrypointHTTP, EntrypointHTTPS: settings.EntrypointHTTPS,
		CertResolver: settings.CertResolver, Upstream: it.Upstream, Priority: prio,
		CertDir: settings.CertDir, Webroot: settings.Webroot, Redirect: t.Redirect,
	})
	return it
}

// State compares an item with what is on disk.
func (p Plan) State(it Item) (string, string) {
	if it.Err != nil {
		return StateError, it.Err.Error()
	}
	if p.Dir == nil {
		return StateError, p.DirErr.Error()
	}
	path, err := p.Dir.target(it.File)
	if err != nil {
		return StateError, err.Error()
	}
	body, err := p.Dir.read(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return StateMissing, ""
	case errors.Is(err, ErrForeignFile):
		return StateError, it.File + " exists but was not written by this instance, so it is left alone"
	case err != nil:
		return StateError, err.Error()
	case !bytes.Equal(body, it.Content):
		return StateStale, ""
	}
	return StateWritten, ""
}

// Report summarises one Sync pass.
type Report struct {
	Enabled bool
	Written []string
	Removed []string
	Failed  map[string]string
}

// Sync converges the directory: writes missing or different files, keeps
// files whose route cannot be rendered right now, and removes files no
// longer routed. With the integration off it only removes its own files.
func (s *Syncer) Sync(ctx context.Context) (Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.Plan(ctx)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Enabled: p.Settings.Enabled(), Failed: map[string]string{}}
	if !rep.Enabled {
		return rep, s.disable(ctx, p, &rep)
	}
	rows := s.statusRows(ctx)
	if p.Dir == nil {
		for _, it := range p.Items {
			s.markFailed(ctx, rows, it.Target, p.DirErr.Error())
			rep.Failed[it.Domain] = p.DirErr.Error()
		}
		return rep, p.DirErr
	}
	var want []File
	keep := map[string]bool{}
	byName := map[string]Item{}
	for _, it := range p.Items {
		if it.Err != nil {
			rep.Failed[it.Domain] = it.Err.Error()
			s.markFailed(ctx, rows, it.Target, it.Err.Error())
			if it.File != "" {
				keep[it.File] = true
			}
			continue
		}
		byName[it.File] = it
		want = append(want, File{Domain: it.Domain, Name: it.File, Content: it.Content})
	}
	extra, hasExtra := s.unroutedFile(ctx, p)
	if hasExtra {
		want = append(want, extra)
	} else if extra.Name != "" {
		keep[extra.Name] = true
	}
	if p.Provider.Mode() != "" && p.Provider.Kind() != KindTraefik && s.Exec == nil {
		msg := "cannot reach the proxy container: Docker is not available to this process"
		for _, it := range p.Items {
			s.markFailed(ctx, rows, it.Target, msg)
			rep.Failed[it.Domain] = msg
		}
		return rep, errors.New(msg)
	}
	reloads := p.Provider.Kind() != KindTraefik && p.Provider.Mode() != ""
	recovered := false
	if reloads {
		if recovered, err = s.recoverInterrupted(ctx, p); err != nil {
			return rep, err
		}
	}
	stored, err := s.Store.ProxyReloadPending(ctx)
	if err != nil {
		return rep, err
	}
	others := owedReloads(stored)
	owed := recovered
	if i := slices.Index(others, p.Settings.Container); reloads && i >= 0 {
		owed = true
		others = slices.Delete(others, i, i+1)
	}
	// The proxy used before still serves its old routes until it reloads.
	others, err = s.settleReloads(ctx, others)
	if err != nil {
		s.warn(ctx, "reload the previous proxy", "", err)
	}
	withCurrent := append(slices.Clone(others), p.Settings.Container)
	record := others
	if owed {
		record = withCurrent
	}
	if err := s.setOwed(ctx, record); err != nil {
		return rep, err
	}
	have, foreign, err := p.Dir.Managed()
	if err != nil {
		return rep, err
	}
	hash := changeHash(p.Settings.Container, want, keep)
	held := s.heldRejection(hash)
	if held != nil {
		// Leave the directory as it is until the change or the interval does.
		same := want[:0]
		for _, f := range want {
			if !differs(have, f) {
				same = append(same, f)
				continue
			}
			rep.Failed[f.Domain] = held.Error()
			if it, ok := byName[f.Name]; ok {
				s.markFailed(ctx, rows, it.Target, held.Error())
				delete(byName, f.Name)
			}
		}
		want = same
		for name := range have {
			keep[name] = true
		}
	}
	// Recorded before writing, so a crash before the reload is retried.
	if changed := changes(have, foreign, want, keep); reloads && len(changed) > 0 {
		if err := p.Dir.keepPrevious(changed, have); err != nil {
			for _, it := range byName {
				s.markFailed(ctx, rows, it.Target, err.Error())
				rep.Failed[it.Domain] = err.Error()
			}
			return rep, err
		}
		if err := s.setOwed(ctx, withCurrent); err != nil {
			return rep, err
		}
	}
	res := applyTo(p.Dir, have, foreign, want, keep)
	rejected := s.checkAndReload(ctx, p, have, &res, owed)
	if reloads {
		if rejected == nil || !rejected.keepCopies {
			if err := p.Dir.dropPrevious(); err != nil {
				s.warn(ctx, "drop previous copies", "", err)
			}
		}
		if rejected == nil || (!owed && !rejected.unsettled) {
			if err := s.setOwed(ctx, others); err != nil {
				s.warn(ctx, "clear pending reload", "", err)
			}
		}
		if rejected != nil && res.changedAny() {
			s.hold(hash, rejected)
		}
	}
	if rejected != nil {
		for _, o := range res.Files {
			if o.Changed {
				rep.Failed[o.Domain] = rejected.Error()
				if _, ok := byName[o.Name]; ok {
					s.markFailed(ctx, rows, byName[o.Name].Target, rejected.Error())
				}
			}
		}
		for _, r := range res.Removed {
			rep.Failed[r.Domain] = rejected.Error()
		}
		res.Removed = nil
	}
	now := time.Now()
	for _, o := range res.Files {
		it, tracked := byName[o.Name]
		if !tracked {
			if hasExtra && o.Name == extra.Name && o.Changed && o.Err == nil && rejected == nil {
				s.audit(ctx, store.AuditActionProxyRouteWrite, o.Domain)
			}
			continue
		}
		if rejected != nil && o.Changed {
			continue
		}
		if o.Err != nil {
			rep.Failed[o.Domain] = o.Err.Error()
			s.markFailed(ctx, rows, it.Target, o.Err.Error())
			continue
		}
		if o.Changed {
			rep.Written = append(rep.Written, o.Domain)
			s.audit(ctx, store.AuditActionProxyRouteWrite, o.Domain)
		}
		if r, ok := rows[o.Domain]; ok && !o.Changed && r.Written && r.Target == it.Key() && r.FileName == o.Name {
			continue
		}
		if err := s.Store.MarkProxyRouteWritten(ctx, o.Domain, it.Key(), o.Name, now, o.Changed); err != nil {
			s.warn(ctx, "mark written", o.Domain, err)
		}
	}
	s.recordRemovals(ctx, res.Removed, &rep)
	s.forgetUnrouted(ctx, rows, p.Items)
	if rejected == nil {
		rejected = held
	}
	if rejected != nil {
		return rep, rejected
	}
	if len(rep.Failed) > 0 {
		return rep, fmt.Errorf("%d of %d managed routes could not be written", len(rep.Failed), len(p.Items))
	}
	return rep, nil
}

// RejectedError is a proxy refusing the files that were written; they have
// been rolled back. Its message is the proxy's own.
type RejectedError struct {
	Err error
	// unsettled means the proxy may not match the restored files, so another
	// reload is owed.
	unsettled bool
	// keepCopies means the rollback failed, so a later pass has to finish it.
	keepCopies bool
}

func (e *RejectedError) Error() string { return e.Err.Error() }
func (e *RejectedError) Unwrap() error { return e.Err }

// checkAndReload validates what Apply wrote and reloads the proxy. When the
// proxy rejects it, every change is undone and the proxy's own error is
// returned, so the files match what it keeps serving. owed forces the pass
// when an earlier change was never loaded.
func (s *Syncer) checkAndReload(ctx context.Context, p Plan, have map[string][]byte, res *ApplyResult, owed bool) *RejectedError {
	if p.Provider.Kind() == KindTraefik || p.Provider.Mode() == "" || (!owed && !res.changedAny()) {
		return nil
	}
	container := p.Settings.Container
	unsettled, keepCopies := false, false
	err := p.Provider.Validate(ctx, s.Exec, container)
	if err == nil {
		err = p.Provider.Reload(ctx, s.Exec, container)
		unsettled = err != nil
	}
	if err == nil {
		return nil
	}
	if rbErr := rollback(p.Dir, have, *res); rbErr != nil {
		err = fmt.Errorf("%w (rolling back also failed: %w)", err, rbErr)
		unsettled, keepCopies = true, true
	}
	s.warn(ctx, "proxy rejected routes", "", err)
	return &RejectedError{Err: err, unsettled: unsettled, keepCopies: keepCopies}
}

func (r ApplyResult) changedAny() bool {
	for _, o := range r.Files {
		if o.Changed {
			return true
		}
	}
	for _, rm := range r.Removed {
		if rm.Err == nil {
			return true
		}
	}
	return false
}

// rollback puts every file Apply changed back to what have recorded.
func rollback(d *Dir, have map[string][]byte, res ApplyResult) error {
	var errs []error
	for _, o := range res.Files {
		if !o.Changed {
			continue
		}
		if prev, ok := have[o.Name]; ok {
			errs = append(errs, d.Write(o.Name, prev))
		} else {
			errs = append(errs, d.Remove(o.Name))
		}
	}
	for _, r := range res.Removed {
		if r.Err == nil {
			errs = append(errs, d.Write(r.Name, have[r.Name]))
		}
	}
	return errors.Join(errs...)
}

func (s *Syncer) disable(ctx context.Context, p Plan, rep *Report) error {
	rows := s.statusRows(ctx)
	stored, err := s.Store.ProxyReloadPending(ctx)
	if err != nil {
		return err
	}
	owed := owedReloads(stored)
	if p.Settings.DynamicDir != "" {
		for _, prov := range Providers() {
			if !Managed(prov) {
				continue
			}
			dir, err := OpenDirExt(s.NS, p.Settings.DynamicDir, prov.Ext())
			if err != nil {
				continue
			}
			have, foreign, err := dir.Managed()
			if err != nil {
				return err
			}
			if c := p.Settings.Container; prov.Kind() != KindTraefik && len(have) > 0 && c != "" && !slices.Contains(owed, c) {
				owed = append(owed, c)
				if err := s.setOwed(ctx, owed); err != nil {
					return err
				}
			}
			res := applyTo(dir, have, foreign, nil, nil)
			s.recordRemovals(ctx, res.Removed, rep)
			if err := dir.dropPrevious(); err != nil {
				s.warn(ctx, "drop previous copies", "", err)
			}
		}
	}
	s.forgetUnrouted(ctx, rows, nil)
	return s.reloadRemoved(ctx, owed)
}

// reloadRemoved loads the removal of the managed files; until it succeeds
// the proxy still serves them and the next pass tries again.
func (s *Syncer) reloadRemoved(ctx context.Context, owed []string) error {
	left, err := s.settleReloads(ctx, owed)
	if storeErr := s.setOwed(ctx, left); storeErr != nil {
		return storeErr
	}
	if err != nil {
		s.warn(ctx, "reload after removal", "", err)
		return fmt.Errorf("proxyroutes: removed routes are still served: %w", err)
	}
	return nil
}

func (s *Syncer) recordRemovals(ctx context.Context, removed []Removal, rep *Report) {
	for _, r := range removed {
		if r.Err != nil {
			rep.Failed[r.Domain] = r.Err.Error()
			continue
		}
		rep.Removed = append(rep.Removed, r.Domain)
		s.audit(ctx, store.AuditActionProxyRouteRemove, r.Domain)
	}
}

// statusRows reads the stored route states once per pass.
func (s *Syncer) statusRows(ctx context.Context) map[string]store.ProxyRouteStatus {
	rows, err := s.Store.ListProxyRouteStatus(ctx)
	if err != nil {
		s.warn(ctx, "list status", "", err)
	}
	out := make(map[string]store.ProxyRouteStatus, len(rows))
	for _, r := range rows {
		out[r.Domain] = r
	}
	return out
}

func (s *Syncer) forgetUnrouted(ctx context.Context, rows map[string]store.ProxyRouteStatus, items []Item) {
	routed := map[string]bool{}
	for _, it := range items {
		routed[it.Domain] = true
	}
	for domain := range rows {
		if !routed[domain] {
			if err := s.Store.DeleteProxyRouteStatus(ctx, domain); err != nil {
				s.warn(ctx, "forget status", domain, err)
			}
		}
	}
}

func (s *Syncer) markFailed(ctx context.Context, rows map[string]store.ProxyRouteStatus, t Target, msg string) {
	if r, ok := rows[t.Domain]; ok && !r.Written && !r.Delivered && r.Target == t.Key() && r.LastError == msg {
		return
	}
	if err := s.Store.MarkProxyRouteFailed(ctx, t.Domain, t.Key(), msg); err != nil {
		s.warn(ctx, "mark failed", t.Domain, err)
	}
}

func (s *Syncer) audit(ctx context.Context, action, domain string) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		s.warn(ctx, "audit id", domain, err)
		return
	}
	e := store.AuditEntry{
		ID: id, ActorType: auditActorType, ActorID: auditActorID, ActorName: auditActorName,
		Ability: action, Method: auditMethod, Path: auditPathPrefix + domain, StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: auditClientKind, Action: action,
	}
	if err := s.Store.SaveAuditEntry(ctx, e); err != nil {
		s.warn(ctx, "audit", domain, err)
	}
}

func (s *Syncer) warn(ctx context.Context, op, domain string, err error) {
	if s.Logger != nil {
		s.Logger.WarnContext(ctx, "proxy routes: "+op+" failed", slog.String("domain", domain), slog.String("error", err.Error()))
	}
}
