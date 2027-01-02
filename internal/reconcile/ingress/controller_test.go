package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// fakeStore is a hand-written fake, the same pattern
// internal/reconcile/application's tests already established: stateful
// enough for realistic multi-service scenarios, not just a call counter.
type fakeStore struct {
	clientCerts        []store.DomainClientCert
	services           []store.DesiredService
	err                error
	staticSites        []store.StaticSite
	staticSitesErr     error
	settings           store.IngressSettings
	settingsErr        error
	dnsSettings        store.CloudflareDNSSettings
	dnsSettingsErr     error
	route53Settings    store.Route53DNSSettings
	route53SettingsErr error
	gcdSettings        store.GoogleCloudDNSSettings
	basicAuth          []store.DomainBasicAuth
	basicAuthErr       error
	maintenance        []string
	maintenanceErr     error
	tlsCerts           []store.DomainTLSCert
	tlsCertsErr        error
	registry           store.RegistrySettings
	registryErr        error
	waf                []store.DomainWAF
	wafErr             error
	redirects          []store.DomainRedirect
	redirectsErr       error
	errorPages         []store.DomainErrorPage
	errorPagesErr      error
	notReadyServices   map[string]bool
	conditionsErr      error
	streams            []store.AppStream
	streamsErr         error
	statusPage         store.StatusPageSettings
	statusPageErr      error
	attempts           map[string][]store.DeployAttempt
	// readyAt stamps a service's Ready condition, zero when unset.
	readyAt map[string]time.Time
}

func (f *fakeStore) ListDeployAttempts(_ context.Context, name string) ([]store.DeployAttempt, error) {
	return f.attempts[name], nil
}

// GetConditionsForControllers defaults every requested controller to
// Ready=true, opt out per service via notReadyServices.
func (f *fakeStore) GetConditionsForControllers(_ context.Context, names []string) (map[string][]reconcile.Condition, error) {
	if f.conditionsErr != nil {
		return nil, f.conditionsErr
	}
	out := make(map[string][]reconcile.Condition, len(names))
	for _, name := range names {
		if f.notReadyServices[strings.TrimPrefix(name, "application/")] {
			continue
		}
		at := f.readyAt[strings.TrimPrefix(name, "application/")]
		out[name] = []reconcile.Condition{{Type: "Ready", Status: reconcile.ConditionTrue, LastTransitionTime: at}}
	}
	return out, nil
}

func (f *fakeStore) ListDesiredServices(_ context.Context) ([]store.DesiredService, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.services, nil
}

// ListAllAppStreams mirrors ListStaticSites' own "empty unless a test
// opts in" convention: no streams unless f.streams is set, so tests
// written before this method existed are unaffected.
func (f *fakeStore) ListAllAppStreams(_ context.Context) ([]store.AppStream, error) {
	if f.streamsErr != nil {
		return nil, f.streamsErr
	}
	return f.streams, nil
}

func (f *fakeStore) ListStaticSites(_ context.Context) ([]store.StaticSite, error) {
	if f.staticSitesErr != nil {
		return nil, f.staticSitesErr
	}
	return f.staticSites, nil
}

// GetIngressSettings returns the zero value (ACME disabled, no primary
// domain) unless a test explicitly sets f.settings or f.settingsErr:
// this matches every real, never-configured control plane's actual
// state (migrations/0023's own seeded row), so existing tests written
// before this method existed keep exercising the exact same
// internal-issuer-only, no-dashboard-route path they always have.
func (f *fakeStore) GetIngressSettings(_ context.Context) (store.IngressSettings, error) {
	if f.settingsErr != nil {
		return store.IngressSettings{}, f.settingsErr
	}
	return f.settings, nil
}

// GetCloudflareDNSSettings mirrors GetIngressSettings' own "zero value
// unless a test opts in" convention: Enabled defaults to false, matching
// a fresh migration's seeded row, so tests written before this method
// existed are unaffected.
func (f *fakeStore) GetCloudflareDNSSettings(_ context.Context) (store.CloudflareDNSSettings, error) {
	if f.dnsSettingsErr != nil {
		return store.CloudflareDNSSettings{}, f.dnsSettingsErr
	}
	return f.dnsSettings, nil
}

func (f *fakeStore) GetGoogleCloudDNSSettings(_ context.Context) (store.GoogleCloudDNSSettings, error) {
	return f.gcdSettings, nil
}

// GetRoute53DNSSettings mirrors GetCloudflareDNSSettings' own "zero
// value unless a test opts in" convention: Enabled defaults to false,
// matching a fresh migration's seeded row.
func (f *fakeStore) GetRoute53DNSSettings(_ context.Context) (store.Route53DNSSettings, error) {
	if f.route53SettingsErr != nil {
		return store.Route53DNSSettings{}, f.route53SettingsErr
	}
	return f.route53Settings, nil
}

// ListDomainBasicAuth mirrors GetCloudflareDNSSettings' own "empty
// unless a test opts in" convention: no rows unless f.basicAuth is set,
// so tests written before this method existed are unaffected.
func (f *fakeStore) ListDomainBasicAuth(_ context.Context) ([]store.DomainBasicAuth, error) {
	if f.basicAuthErr != nil {
		return nil, f.basicAuthErr
	}
	return f.basicAuth, nil
}

// ListDomainMaintenance mirrors ListDomainBasicAuth's own "empty unless
// a test opts in" convention: no domains in maintenance mode unless
// f.maintenance is set, so tests written before this method existed are
// unaffected.
func (f *fakeStore) ListDomainMaintenance(_ context.Context) ([]string, error) {
	if f.maintenanceErr != nil {
		return nil, f.maintenanceErr
	}
	return f.maintenance, nil
}

// ListDomainTLSCerts mirrors ListDomainMaintenance's own "empty unless a
// test opts in" convention: no BYO certificates unless f.tlsCerts is
// set, so tests written before this method existed are unaffected.
func (f *fakeStore) ListDomainTLSCerts(_ context.Context) ([]store.DomainTLSCert, error) {
	if f.tlsCertsErr != nil {
		return nil, f.tlsCertsErr
	}
	return f.tlsCerts, nil
}

// GetRegistrySettings mirrors GetIngressSettings' own "zero value unless
// a test opts in" convention: disabled, no host, matching a fresh
// migration's seeded row, so tests written before this method existed
// are unaffected.
func (f *fakeStore) GetRegistrySettings(_ context.Context) (store.RegistrySettings, error) {
	if f.registryErr != nil {
		return store.RegistrySettings{}, f.registryErr
	}
	return f.registry, nil
}

func (f *fakeStore) GetStatusPageSettings(_ context.Context) (store.StatusPageSettings, error) {
	if f.statusPageErr != nil {
		return store.StatusPageSettings{}, f.statusPageErr
	}
	return f.statusPage, nil
}

// ListDomainWAF mirrors ListDomainMaintenance's own "empty unless a test
// opts in" convention: no domains with WAF/rate-limit configured unless
// f.waf is set, so tests written before this method existed are
// unaffected.
func (f *fakeStore) ListDomainWAF(_ context.Context) ([]store.DomainWAF, error) {
	if f.wafErr != nil {
		return nil, f.wafErr
	}
	return f.waf, nil
}

func (f *fakeStore) ListDomainClientCerts(_ context.Context) ([]store.DomainClientCert, error) {
	return f.clientCerts, nil
}

// ListDomainRedirects mirrors ListDomainMaintenance's own "empty unless
// a test opts in" convention: no domains with a redirect configured
// unless f.redirects is set, so tests written before this method
// existed are unaffected.
func (f *fakeStore) ListDomainRedirects(_ context.Context) ([]store.DomainRedirect, error) {
	if f.redirectsErr != nil {
		return nil, f.redirectsErr
	}
	return f.redirects, nil
}

func (f *fakeStore) ListHiddenDomains(_ context.Context) ([]string, error) { return nil, nil }

func (f *fakeStore) ListAllDomainErrorPages(_ context.Context) ([]store.DomainErrorPage, error) {
	if f.errorPagesErr != nil {
		return nil, f.errorPagesErr
	}
	return f.errorPages, nil
}

// fakeRuntime implements docker.Runtime with an in-memory container set,
// mirroring application's controller_test.go fakeRuntime. This
// controller only ever calls InspectByName, but the field type is the
// full docker.Runtime interface (matching application.Controller's own
// choice), so the fake must satisfy every method.
type fakeRuntime struct {
	mu         sync.Mutex
	containers map[string]*docker.ContainerState
	inspectErr map[string]error
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{
		containers: map[string]*docker.ContainerState{},
		inspectErr: map[string]error{},
	}
}

func (f *fakeRuntime) seedRunning(name string, hostPort int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers[name] = &docker.ContainerState{
		ID: name, Name: name, Running: true,
		Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: hostPort}},
	}
}

func (f *fakeRuntime) seedRunningNoPorts(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers[name] = &docker.ContainerState{ID: name, Name: name, Running: true}
}

func (f *fakeRuntime) seedStopped(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers[name] = &docker.ContainerState{ID: name, Name: name, Running: false}
}

func (f *fakeRuntime) seedInspectErr(name string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspectErr[name] = err
}

func (f *fakeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.inspectErr[name]; ok {
		return nil, err
	}
	cs, ok := f.containers[name]
	if !ok {
		return nil, nil
	}
	cp := *cs
	return &cp, nil
}

func (f *fakeRuntime) Create(_ context.Context, _ docker.ContainerSpec) (string, error) {
	return "", nil
}
func (f *fakeRuntime) Start(_ context.Context, _ string) error { return nil }
func (f *fakeRuntime) Events(_ context.Context) (<-chan docker.Event, <-chan error) {
	return nil, nil
}
func (f *fakeRuntime) ListImages(_ context.Context, _ string) ([]docker.ImageInfo, error) {
	return nil, nil
}
func (f *fakeRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.ContainerState
	for name, cs := range f.containers {
		if strings.HasPrefix(name, prefix) {
			out = append(out, *cs)
		}
	}
	return out, nil
}
func (f *fakeRuntime) Stop(_ context.Context, _ string, _ time.Duration) error { return nil }
func (f *fakeRuntime) Remove(_ context.Context, _ string, _ bool) error        { return nil }
func (f *fakeRuntime) UpdateResources(_ context.Context, _ string, _ docker.Resources) error {
	return nil
}
func (f *fakeRuntime) EnsureVolume(_ context.Context, _ string) error { return nil }

func (f *fakeRuntime) EnsureNetwork(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (f *fakeRuntime) RemoveNetwork(_ context.Context, _ string) error     { return nil }
func (f *fakeRuntime) NetworkConnect(_ context.Context, _, _ string) error { return nil }
func (f *fakeRuntime) NetworkDisconnect(_ context.Context, _, _ string, _ bool) error {
	return nil
}
func (f *fakeRuntime) ListNetworksByPrefix(_ context.Context, _ string) ([]docker.NetworkInfo, error) {
	return nil, nil
}

// Exec is unused by this package's tests: the ingress controller never
// runs a command inside a container, only manages container lifecycle
// and reads observed state. Stubbed to satisfy docker.Runtime.
func (f *fakeRuntime) Exec(_ context.Context, _ string, _ []string) (io.ReadCloser, error) {
	return nil, errors.New("fakeRuntime: Exec not implemented")
}

// ExecWithInput is unused for the same reason Exec above is. Stubbed to
// satisfy docker.Runtime.
func (f *fakeRuntime) ExecWithInput(_ context.Context, _ string, _ []string, _ io.Reader) (io.ReadCloser, error) {
	return nil, errors.New("fakeRuntime: ExecWithInput not implemented")
}

// fakeApplier is a hand-written fake for internal/ingress.Driver: it
// records the last Config it was handed so tests can assert on exactly
// what would have been sent to Caddy, without starting a real instance.
type fakeApplier struct {
	mu       sync.Mutex
	applyErr error
	lastCfg  *ingress.Config
	calls    int
}

func (f *fakeApplier) Apply(_ context.Context, cfg *ingress.Config) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastCfg = cfg
	return f.applyErr
}

// routes returns the routes from the last applied Config's default-named
// server. Every test in this file uses New without WithServerName, so
// defaultServerName is always the right key; a parameter here would be
// unparam-flagged dead flexibility.
func (f *fakeApplier) routes(t *testing.T) []ingress.Route {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lastCfg == nil || f.lastCfg.Apps.HTTP == nil {
		return nil
	}
	server, ok := f.lastCfg.Apps.HTTP.Servers[defaultServerName]
	if !ok {
		return nil
	}
	return server.Routes
}

func conditionOf(t *testing.T, result reconcile.Result) reconcile.Condition {
	t.Helper()
	if len(result.Conditions) == 0 {
		t.Fatal("expected at least one condition, got none")
	}
	return result.Conditions[0]
}

func TestController_Reconcile_NoServicesWithDomains(t *testing.T) {
	st := &fakeStore{services: []store.DesiredService{
		{Name: "worker", Image: "img:v1", Port: 0}, // no domains at all
	}}
	rt := newFakeRuntime()
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil (empty config applies cleanly)", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Routed0Services" {
		t.Errorf("condition = %+v, want Status=True Reason=Routed0Services", cond)
	}
	if applier.calls != 1 {
		t.Fatalf("Apply calls = %d, want 1", applier.calls)
	}
	if routes := applier.routes(t); len(routes) != 0 {
		t.Errorf("applied routes = %v, want none", routes)
	}
}

// TestController_Reconcile_NoDomains_NoPublicHost_StillNoRoute proves
// WithPublicHost's absence (the default, unchanged from before the
// fallback-domain feature existed) never synthesizes anything: a
// service with no domains and no configured APP_PUBLIC_HOST gets no
// route at all, same as TestController_Reconcile_NoServicesWithDomains.
func TestController_Reconcile_NoDomains_NoPublicHost_StillNoRoute(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80} // no Domains
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler))) // no WithPublicHost

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Routed0Services" {
		t.Errorf("condition = %+v, want Reason=Routed0Services", cond)
	}
	if routes := applier.routes(t); len(routes) != 0 {
		t.Errorf("applied routes = %v, want none", routes)
	}
}

// TestController_Reconcile_NoDomains_PublicHostSet_FallbackRouteAppears
// is the actual zero-config feature: a service with no domains, a
// running container, and a real public-IP APP_PUBLIC_HOST gets routed
// under its sslip.io fallback host, with no operator action beyond
// having configured APP_PUBLIC_HOST at all.
func TestController_Reconcile_NoDomains_PublicHostSet_FallbackRouteAppears(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80} // no Domains
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Routed1Services" {
		t.Errorf("condition = %+v, want Reason=Routed1Services", cond)
	}

	routes := applier.routes(t)
	if len(routes) != 1 {
		t.Fatalf("applied routes = %v, want exactly 1", routes)
	}
	wantHost := "web.203-0-113-5.sslip.io"
	if len(routes[0].Match) != 1 || len(routes[0].Match[0].Host) != 1 || routes[0].Match[0].Host[0] != wantHost {
		t.Errorf("route match = %+v, want host %s", routes[0].Match, wantHost)
	}
}

// TestController_Reconcile_NoDomains_PublicHostPrivate_NoRoute proves a
// non-publicly-routable APP_PUBLIC_HOST (a private IP, a bare hostname,
// unset) degrades to no route rather than synthesizing a fallback host
// nobody could ever actually reach or get a trusted certificate for.
func TestController_Reconcile_NoDomains_PublicHostPrivate_NoRoute(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("10.0.0.5"))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Routed0Services" {
		t.Errorf("condition = %+v, want Reason=Routed0Services", cond)
	}
	if routes := applier.routes(t); len(routes) != 0 {
		t.Errorf("applied routes = %v, want none", routes)
	}
}

// TestController_Reconcile_NoDomains_PublicHostSet_ContainerNotRunning_NoRoute
// proves the fallback host still goes through the same dial-required
// path every real domain already does: no running container means no
// route, fallback or not.
func TestController_Reconcile_NoDomains_PublicHostSet_ContainerNotRunning_NoRoute(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80}

	rt := newFakeRuntime() // nothing seeded: no container at all

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Routed0Services" {
		t.Errorf("condition = %+v, want Reason=Routed0Services", cond)
	}
	if routes := applier.routes(t); len(routes) != 0 {
		t.Errorf("applied routes = %v, want none", routes)
	}
}

func TestController_Reconcile_OneServiceRunning_RouteAppears(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Routed1Services" {
		t.Errorf("condition = %+v, want Status=True Reason=Routed1Services", cond)
	}

	routes := applier.routes(t)
	if len(routes) != 1 {
		t.Fatalf("applied routes = %v, want exactly 1", routes)
	}
	if len(routes[0].Match) != 1 || len(routes[0].Match[0].Host) != 1 || routes[0].Match[0].Host[0] != "web.example.com" {
		t.Errorf("route match = %+v, want host web.example.com", routes[0].Match)
	}
	handler, ok := routes[0].Handle[0].(ingress.ReverseProxyHandler)
	if !ok {
		t.Fatalf("route handler is %T, want ingress.ReverseProxyHandler", routes[0].Handle[0])
	}
	if len(handler.Upstreams) != 1 || handler.Upstreams[0].Dial != "127.0.0.1:34567" {
		t.Errorf("upstream = %+v, want dial 127.0.0.1:34567", handler.Upstreams)
	}
}

func TestController_Reconcile_ContainerNotRunning_SkippedNotFailed(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedStopped(target) // container exists but crashed / not started

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil (a service mid-deploy is not a reconcile failure)", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Routed0Services" {
		t.Errorf("condition = %+v, want Status=True Reason=Routed0Services", cond)
	}
	if routes := applier.routes(t); len(routes) != 0 {
		t.Errorf("applied routes = %v, want none (container not running yet)", routes)
	}
}

func TestController_Reconcile_ContainerMissing_SkippedNotFailed(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	// No container seeded at all: InspectByName returns (nil, nil).

	rt := newFakeRuntime()
	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Routed0Services" {
		t.Errorf("condition = %+v, want Status=True Reason=Routed0Services", cond)
	}
}

func TestController_Reconcile_RunningNoPorts_SkippedNotFailed(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunningNoPorts(target)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Routed0Services" {
		t.Errorf("condition.Reason = %q, want Routed0Services", cond.Reason)
	}
}

// build.type: static (static sites served by the embedded ingress
// directly, no container) coverage for Controller lives in
// controller_static_test.go, not here, purely to keep this file's line
// count down; it shares every fake and helper defined in this file.

func TestController_Reconcile_InspectError_SkippedNotFailed(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedInspectErr(target, errors.New("docker socket hiccup"))

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: a single inspect failure must not fail the whole ingress reconcile", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Routed0Services" {
		t.Errorf("condition.Reason = %q, want Routed0Services", cond.Reason)
	}
}

func TestController_Reconcile_TwoServicesDistinctDomains_BothRouted(t *testing.T) {
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	api := store.DesiredService{Name: "api", Image: "img:v2", Port: 80, Domains: []string{"api.example.com"}}

	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(web.Name, web.Image, ""), 11111)
	rt.seedRunning(application.ContainerName(api.Name, api.Image, ""), 22222)

	st := &fakeStore{services: []store.DesiredService{web, api}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Routed2Services" {
		t.Errorf("condition = %+v, want Status=True Reason=Routed2Services", cond)
	}

	routes := applier.routes(t)
	if len(routes) != 2 {
		t.Fatalf("applied routes = %v, want exactly 2", routes)
	}
	gotHosts := map[string]bool{}
	for _, r := range routes {
		gotHosts[r.Match[0].Host[0]] = true
	}
	if !gotHosts["web.example.com"] || !gotHosts["api.example.com"] {
		t.Errorf("routed hosts = %v, want both web.example.com and api.example.com", gotHosts)
	}
}

func TestController_Reconcile_MixedRoutableAndNot(t *testing.T) {
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	stillDeploying := store.DesiredService{Name: "api", Image: "img:v2", Port: 8080, Domains: []string{"api.example.com"}}
	noDomains := store.DesiredService{Name: "worker", Image: "img:v3", Port: 0}

	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(web.Name, web.Image, ""), 11111)
	// api's container deliberately not seeded: mid-deploy.

	st := &fakeStore{services: []store.DesiredService{web, stillDeploying, noDomains}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Routed1Services" {
		t.Errorf("condition.Reason = %q, want Routed1Services", cond.Reason)
	}
}

func TestController_Reconcile_StoreError(t *testing.T) {
	st := &fakeStore{err: errors.New("db unreachable")}
	rt := newFakeRuntime()
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StoreError" {
		t.Errorf("condition = %+v, want Status=False Reason=StoreError", cond)
	}
	if applier.calls != 0 {
		t.Errorf("Apply calls = %d, want 0: never reached with no desired state", applier.calls)
	}
}

func TestController_Reconcile_ApplyFailed(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{applyErr: errors.New("caddy rejected config")}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the Caddy apply failure to surface as a real error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "ApplyFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=ApplyFailed", cond)
	}
}

func TestController_Name(t *testing.T) {
	c := New(&fakeStore{}, newFakeRuntime(), &fakeApplier{})
	if got, want := c.Name(), "ingress"; got != want {
		t.Errorf("Name() = %q, want %q", got, want)
	}
}

func TestOptions(t *testing.T) {
	custom := slog.Default()
	c := New(&fakeStore{}, newFakeRuntime(), &fakeApplier{},
		WithServerName("custom-server"),
		WithListenAddr(":8443"),
		WithHTTPListenAddr(":8080"),
		WithAdminListen("localhost:9999"),
		WithStorageDir("/data/caddy"),
		WithLogger(custom),
	)
	if c.serverName != "custom-server" {
		t.Errorf("serverName = %q, want custom-server", c.serverName)
	}
	if c.listenAddr != ":8443" {
		t.Errorf("listenAddr = %q, want :8443", c.listenAddr)
	}
	if c.httpListenAddr != ":8080" {
		t.Errorf("httpListenAddr = %q, want :8080", c.httpListenAddr)
	}
	if c.adminListen != "localhost:9999" {
		t.Errorf("adminListen = %q, want localhost:9999", c.adminListen)
	}
	if c.storageDir != "/data/caddy" {
		t.Errorf("storageDir = %q, want /data/caddy", c.storageDir)
	}
	if c.logger != custom {
		t.Error("WithLogger did not override the default logger")
	}
}

func TestNew_Defaults(t *testing.T) {
	c := New(&fakeStore{}, newFakeRuntime(), &fakeApplier{})
	if c.serverName != defaultServerName {
		t.Errorf("serverName = %q, want default %q", c.serverName, defaultServerName)
	}
	if c.listenAddr != defaultListenAddr {
		t.Errorf("listenAddr = %q, want default %q", c.listenAddr, defaultListenAddr)
	}
	if c.httpListenAddr != defaultHTTPListenAddr {
		t.Errorf("httpListenAddr = %q, want default %q", c.httpListenAddr, defaultHTTPListenAddr)
	}
	if c.adminListen != defaultAdminListen {
		t.Errorf("adminListen = %q, want default %q", c.adminListen, defaultAdminListen)
	}
}

// TestController_Reconcile_CustomListenAddrs_AppliedToConfig proves
// WithListenAddr/WithHTTPListenAddr actually change what Reconcile
// applies to Caddy, not just the Controller's own fields: the exact
// scenario two control-plane instances sharing one host depend on to
// avoid fighting over :443/:80. Listen is the real bound address
// (WithListenAddr); Apps.HTTP.HTTPPort is only ever consulted by
// Caddy's own automatic-HTTPS/ACME HTTP-01 machinery, never bound as a
// listener itself here (see WithHTTPListenAddr's own doc comment).
func TestController_Reconcile_CustomListenAddrs_AppliedToConfig(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier,
		WithLogger(slog.New(slog.DiscardHandler)),
		WithListenAddr(":8443"),
		WithHTTPListenAddr(":8080"),
	)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	server, ok := applier.lastCfg.Apps.HTTP.Servers[defaultServerName]
	if !ok {
		t.Fatal("applied config has no default-named server")
	}
	if len(server.Listen) != 1 || server.Listen[0] != ":8443" {
		t.Errorf("Listen = %v, want [:8443]", server.Listen)
	}
	if applier.lastCfg.Apps.HTTP.HTTPPort != 8080 {
		t.Errorf("Apps.HTTP.HTTPPort = %d, want 8080", applier.lastCfg.Apps.HTTP.HTTPPort)
	}
}

// A TCP-only app (a game server) has no web port, so it gets no sslip.io
// host and therefore no route or certificate request.
func TestController_Reconcile_NoDomains_TCPOnlyApp_NoFallbackRoute(t *testing.T) {
	desired := store.DesiredService{
		Name: "mc", Image: "img:v1",
		PublishedPorts: []store.PublishedPort{{ContainerPort: 25565, HostPort: 25565, Protocol: "tcp"}},
	}
	target := application.ContainerName(desired.Name, desired.Image, "")
	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if routes := applier.routes(t); len(routes) != 0 {
		t.Errorf("applied routes = %v, want none for a TCP-only app", routes)
	}
}

// An operator-configured domain still routes even when the app also
// publishes a TCP port.
func TestController_Reconcile_TCPPublishedWithDomain_StillRouted(t *testing.T) {
	desired := store.DesiredService{
		Name: "panel", Image: "img:v1", Port: 80, Domains: []string{"panel.example.com"},
		PublishedPorts: []store.PublishedPort{{ContainerPort: 25565, HostPort: 25565, Protocol: "tcp"}},
	}
	target := application.ContainerName(desired.Name, desired.Image, "")
	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{services: []store.DesiredService{desired}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if routes := applier.routes(t); len(routes) != 1 {
		t.Errorf("applied routes = %v, want 1", routes)
	}
}

func TestController_Reconcile_FallbackCertsMode(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	target := application.ContainerName(desired.Name, desired.Image, "")
	host := "web.203-0-113-5.sslip.io"

	for _, tc := range []struct {
		name     string
		mode     func(context.Context) string
		wantLazy bool
	}{
		{"unset is eager", nil, false},
		{"eager", func(context.Context) string { return "eager" }, false},
		{"lazy", func(context.Context) string { return "lazy" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := newFakeRuntime()
			rt.seedRunning(target, 34567)
			applier := &fakeApplier{}
			c := New(&fakeStore{services: []store.DesiredService{desired}}, rt, applier,
				WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"), WithFallbackCerts(tc.mode))
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			var eager, lazy []string
			for _, p := range applier.lastCfg.Apps.TLS.Automation.Policies {
				if p.OnDemand {
					lazy = append(lazy, p.Subjects...)
				} else {
					eager = append(eager, p.Subjects...)
				}
			}
			if tc.wantLazy && (len(lazy) != 1 || lazy[0] != host || len(eager) != 0) {
				t.Errorf("lazy=%v eager=%v, want only %s on demand", lazy, eager, host)
			}
			if !tc.wantLazy && (len(lazy) != 0 || len(eager) != 1 || eager[0] != host) {
				t.Errorf("lazy=%v eager=%v, want only %s eager", lazy, eager, host)
			}
		})
	}
}

// A user domain equal to another service's fallback name keeps its eager
// certificate: only a fallback that wins its host is deferred.
func TestController_Reconcile_LazyFallback_UserDomainSameAsFallbackStaysEager(t *testing.T) {
	const host = "web.203-0-113-5.sslip.io"
	owner := store.DesiredService{Name: "owner", Image: "img:v1", Port: 80, Domains: []string{host}}
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80}

	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(owner.Name, owner.Image, ""), 34567)
	rt.seedRunning(application.ContainerName(web.Name, web.Image, ""), 34568)

	st := &fakeStore{services: []store.DesiredService{owner, web}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"),
		WithFallbackCerts(func(context.Context) string { return "lazy" }))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	applier.mu.Lock()
	defer applier.mu.Unlock()
	if applier.lastCfg == nil || applier.lastCfg.Apps.TLS == nil || applier.lastCfg.Apps.TLS.Automation == nil {
		t.Fatalf("no TLS automation applied: %+v", applier.lastCfg)
	}
	for _, p := range applier.lastCfg.Apps.TLS.Automation.Policies {
		if !p.OnDemand {
			continue
		}
		for _, s := range p.Subjects {
			if s == host {
				t.Errorf("%s is on-demand, want eager for the user domain", host)
			}
		}
	}
}

// With ingress.issue_for_wildcard_dns_hosts off, a new app's sslip.io host must not order a certificate at creation.
func TestController_Reconcile_WildcardDNSIssuanceGate(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	host := "web.203-0-113-5.sslip.io"
	for _, allow := range []bool{false, true} {
		rt := newFakeRuntime()
		rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
		applier := &fakeApplier{}
		c := New(&fakeStore{services: []store.DesiredService{desired}}, rt, applier,
			WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"),
			WithIssueForWildcardDNSHosts(func(context.Context) bool { return allow }))
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		var onDemand bool
		for _, p := range applier.lastCfg.Apps.TLS.Automation.Policies {
			for _, sub := range p.Subjects {
				if sub == host && p.OnDemand {
					onDemand = true
				}
			}
		}
		if onDemand == allow {
			t.Errorf("allow=%v: on demand = %v, want %v", allow, onDemand, !allow)
		}
	}
}

// A new server address adds the new automatic name and keeps the old URL routed without ordering
// a certificate for it; a failed lookup keeps the last names, and a host someone chose always wins.
func TestController_Reconcile_LivePublicHost(t *testing.T) {
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	api := store.DesiredService{Name: "api", Image: "img:v1", Port: 80}
	owner := store.DesiredService{Name: "owner", Image: "img:v1", Port: 80, Domains: []string{"api.203-0-113-5.sslip.io"}}
	rt := newFakeRuntime()
	for i, svc := range []store.DesiredService{web, api, owner} {
		rt.seedRunning(application.ContainerName(svc.Name, svc.Image, ""), 34567+i)
	}
	applier := &fakeApplier{}
	live, previous := "203.0.113.5", []string(nil)
	c := New(&fakeStore{services: []store.DesiredService{web, api, owner}, staticSites: []store.StaticSite{{Name: "docs", RootDir: "/data/static/docs/1"}}}, rt, applier,
		WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"),
		WithLivePublicHost(func(context.Context) (string, []string) { return live, previous }))
	pass := func() (backends map[string]string, onDemand map[string]bool) {
		t.Helper()
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		backends, onDemand = map[string]string{}, map[string]bool{}
		for _, r := range applier.routes(t) {
			raw, err := json.Marshal(r.Handle)
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range r.Match[0].Host {
				if _, dup := backends[h]; dup {
					t.Errorf("%s is routed twice", h)
				}
				backends[h] = string(raw)
			}
		}
		for _, p := range applier.lastCfg.Apps.TLS.Automation.Policies {
			for _, h := range p.Subjects {
				onDemand[h] = p.OnDemand
			}
		}
		return backends, onDemand
	}
	pass()
	live, previous = "198.51.100.7", []string{"203.0.113.5"}
	check := func(when string) {
		t.Helper()
		got, onDemand := pass()
		for host, lazy := range map[string]bool{
			"web.198-51-100-7.sslip.io": false, "web.203-0-113-5.sslip.io": true,
			"docs.198-51-100-7.sslip.io": false, "docs.203-0-113-5.sslip.io": true,
			"api.198-51-100-7.sslip.io": false, "api.203-0-113-5.sslip.io": false,
			// owner has its own domain and no access rule, so it stays on its automatic address too.
			"owner.198-51-100-7.sslip.io": false, "owner.203-0-113-5.sslip.io": true,
		} {
			if got[host] == "" || onDemand[host] != lazy {
				t.Errorf("%s: %s routed = %v on demand = %v, want on demand %v", when, host, got[host] != "", onDemand[host], lazy)
			}
		}
		if len(got) != 8 {
			t.Errorf("%s: %d hosts routed, want 8: %v", when, len(got), got)
		}
		if !strings.Contains(got["api.203-0-113-5.sslip.io"], "34569") {
			t.Errorf("%s: the chosen domain must reach its owner, got %s", when, got["api.203-0-113-5.sslip.io"])
		}
	}
	check("changed")
	live, previous = "", nil
	check("lookup failed")
}

// An earlier name of a preview that needs a password is routed only with its own gate row.
func TestAutoHostnames_PreviousNameNeedsItsGate(t *testing.T) {
	a := autoHostnames{
		live:     ingress.NewFallbackResolver("198.51.100.7", ingress.ProviderChoice{}, nil),
		previous: []ingress.FallbackResolver{ingress.NewFallbackResolver("203.0.113.5", ingress.ProviderChoice{}, nil)},
	}
	const now, old = "pr.198-51-100-7.sslip.io", "pr.203-0-113-5.sslip.io"
	if live, prev := a.routable("pr", nil, true, map[string]store.DomainBasicAuth{now: {}}); live != now || len(prev) != 0 {
		t.Errorf("ungated old name: got %q %v, want only %s", live, prev, now)
	}
	if live, prev := a.routable("pr", nil, true, map[string]store.DomainBasicAuth{old: {}}); live != "" || !slices.Equal(prev, []string{old}) {
		t.Errorf("ungated live name: got %q %v, want only %s", live, prev, old)
	}
}

// Without any address change, a live automatic name still never takes a host someone chose.
func TestAutoHostnames_LiveNameNeverTakesAChosenHost(t *testing.T) {
	const taken, free = "web.203-0-113-5.sslip.io", "api.203-0-113-5.sslip.io"
	services := []store.DesiredService{
		{Name: "web", Image: "img:v1", Port: 80},
		{Name: "api", Image: "img:v1", Port: 80},
		{Name: "zed", Image: "img:v1", Port: 80, Domains: []string{taken}},
	}
	c := New(&fakeStore{services: services}, newFakeRuntime(), &fakeApplier{}, WithPublicHost("203.0.113.5"))
	a := c.loadAutoHostnames(t.Context(), services, nil, nil)
	if live, _ := a.hosts("web", nil); live != "" {
		t.Errorf("web took %s, which zed chose", live)
	}
	if got := a.capped("web", nil); len(got) != 0 {
		t.Errorf("a cap on web must not reach %v", got)
	}
	if got := a.capped("api", nil); !slices.Equal(got, []string{free}) {
		t.Errorf("capped hosts of api = %v, want %s", got, free)
	}
	if got := a.capped("api", map[string]string{free: dashboardRouteOwner}); len(got) != 0 {
		t.Errorf("a cap must not reach the dashboard host, got %v", got)
	}
}

type lightOnlyStore struct{ *fakeStore }

func (lightOnlyStore) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return nil, errors.New("full history read")
}

func (l lightOnlyStore) ListDeployAttemptsLightByService(_ context.Context, names []string) (map[string][]store.DeployAttempt, error) {
	return map[string][]store.DeployAttempt{names[0]: l.attempts[names[0]]}, nil
}

func TestDeployAttemptsReadWithoutSnapshots(t *testing.T) {
	st := lightOnlyStore{&fakeStore{attempts: map[string][]store.DeployAttempt{"web": {{ID: "d1"}}}}}
	c := &Controller{store: st, logger: slog.Default()}
	if got, ok := c.deployAttempts(context.Background(), "web"); !ok || len(got) != 1 {
		t.Fatalf("deployAttempts = %v, %v, want the light row", got, ok)
	}
}
