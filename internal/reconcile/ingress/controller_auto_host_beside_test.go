package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spendcap"
	"github.com/glincker/levelrail/internal/store"
)

func TestReconcile_AutoHostBesideCustomDomain(t *testing.T) {
	const custom, auto = "web.example.com", "web.203-0-113-5.sslip.io"
	cases := []struct {
		name  string
		setup func(*fakeStore)
		want  bool
	}{
		{"unprotected domain keeps the automatic address", func(*fakeStore) {}, true},
		{"automatic addresses disabled", func(f *fakeStore) { f.settings.FallbackDomainsDisabled = true }, false},
		{"basic auth", func(f *fakeStore) { f.basicAuth = []store.DomainBasicAuth{{Domain: custom}} }, false},
		{"waf", func(f *fakeStore) { f.waf = []store.DomainWAF{{Domain: custom}} }, false},
		{"maintenance", func(f *fakeStore) { f.maintenance = []string{custom} }, false},
		{"redirect", func(f *fakeStore) {
			f.redirects = []store.DomainRedirect{{Domain: custom, TargetURL: "https://other.example.com", StatusCode: 302}}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{custom}}
			rt := newFakeRuntime()
			rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
			st := &fakeStore{services: []store.DesiredService{desired}}
			tc.setup(st)
			applier := &fakeApplier{}
			c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5"))

			for pass := 0; pass < 2; pass++ {
				if _, err := c.Reconcile(context.Background()); err != nil {
					t.Fatalf("Reconcile() pass %d error = %v", pass, err)
				}
				var hosts []string
				for _, r := range applier.routes(t) {
					for _, m := range r.Match {
						hosts = append(hosts, m.Host...)
					}
				}
				if got := slices.Contains(hosts, auto); got != tc.want {
					t.Errorf("pass %d: automatic host routed = %v, want %v (hosts %v)", pass, got, tc.want, hosts)
				}
			}
		})
	}
}

// besideStore adds the optional access rule lists to fakeStore.
type besideStore struct {
	*fakeStore
	policies    []store.DomainTrafficPolicy
	gates       []store.DomainAuthGate
	loginGated  map[string]store.AppLoginGate
	capped      []spendcap.Enforcement
	hub         []string
	optOut, off map[string]bool
	hubErr      error
	optOutErr   error
	limits      []store.DomainLimits
}

func (s *besideStore) ListDomainTrafficPolicies(context.Context) ([]store.DomainTrafficPolicy, error) {
	return s.policies, nil
}

func (s *besideStore) ListDomainAuthGates(context.Context) ([]store.DomainAuthGate, error) {
	return s.gates, nil
}

func (s *besideStore) ListLoginGatedApps(context.Context) (map[string]store.AppLoginGate, error) {
	return s.loginGated, nil
}

func (s *besideStore) ListSpendCapEnforcements(context.Context, string) ([]spendcap.Enforcement, error) {
	return s.capped, nil
}

func (s *besideStore) ActiveHubProtectedHosts(context.Context) ([]string, error) {
	return s.hub, s.hubErr
}

func (s *besideStore) ListAppAutoHostOptOuts(context.Context) (map[string]bool, error) {
	return s.optOut, s.optOutErr
}

func (s *besideStore) ListAppAutoHostBesideOff(context.Context) (map[string]bool, error) {
	return s.off, nil
}

func (s *besideStore) ListDomainLimits(context.Context) ([]store.DomainLimits, error) {
	return s.limits, nil
}

// reconcileBeside runs one pass for an app on web.example.com and returns its error and routed hosts.
func reconcileBeside(t *testing.T, setup func(*besideStore)) (*fakeApplier, []string, error) {
	t.Helper()
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
	st := &besideStore{fakeStore: &fakeStore{services: []store.DesiredService{desired}}}
	setup(st)
	applier := &fakeApplier{}
	_, err := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithPublicHost("203.0.113.5")).Reconcile(context.Background())
	var hosts []string
	for _, r := range applier.routes(t) {
		for _, m := range r.Match {
			hosts = append(hosts, m.Host...)
		}
	}
	return applier, hosts, err
}

func TestReconcile_AutoHostBesideOptionalRules(t *testing.T) {
	const custom, auto = "web.example.com", "web.203-0-113-5.sslip.io"
	down := errors.New("db down")
	cases := []struct {
		name    string
		setup   func(*besideStore)
		want    bool
		wantErr error
	}{
		{"no rule", func(*besideStore) {}, true, nil},
		{"traffic policy", func(s *besideStore) {
			s.policies = []store.DomainTrafficPolicy{{Domain: custom, Kind: "cache", Spec: json.RawMessage(`{"enabled":true,"rules":[{"match":{"kind":"prefix","path":"/"},"ttl_seconds":60}]}`)}}
		}, false, nil},
		{"sign-in gate", func(s *besideStore) {
			s.gates = []store.DomainAuthGate{{Domain: custom, Enabled: true, AuthURL: "http://auth.internal:80"}}
		}, false, nil},
		{"disabled sign-in gate", func(s *besideStore) { s.gates = []store.DomainAuthGate{{Domain: custom}} }, true, nil},
		{"login gate", func(s *besideStore) {
			s.loginGated = map[string]store.AppLoginGate{"web": {App: "web", Enabled: true}}
		}, false, nil},
		{"spend cap", func(s *besideStore) {
			s.capped = []spendcap.Enforcement{{App: "web"}}
		}, false, nil},
		{"provider protection", func(s *besideStore) { s.hub = []string{custom} }, false, nil},
		{"provider protection of another host", func(s *besideStore) { s.hub = []string{"other.example.com"} }, true, nil},
		{"opted out", func(s *besideStore) { s.optOut = map[string]bool{"web": true} }, false, nil},
		{"had a domain before", func(s *besideStore) { s.off = map[string]bool{"web": true} }, false, nil},
		{"failed provider protection read", func(s *besideStore) { s.hubErr = down }, false, down},
		{"failed opt-out read", func(s *besideStore) { s.optOutErr = down }, false, down},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, hosts, err := reconcileBeside(t, tc.setup)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Reconcile() error = %v, want %v", err, tc.wantErr)
			}
			if got := slices.Contains(hosts, auto); got != tc.want {
				t.Errorf("automatic host routed = %v, want %v (hosts %v)", got, tc.want, hosts)
			}
		})
	}
}

func TestReconcile_AutoHostTakesDomainLimits(t *testing.T) {
	const custom, auto = "web.example.com", "web.203-0-113-5.sslip.io"
	applier, _, err := reconcileBeside(t, func(s *besideStore) {
		s.limits = []store.DomainLimits{{Domain: custom, MaxBodyBytes: 3 << 20, UpdatedAt: time.Now()}}
	})
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	capped := map[string]bool{}
	for _, r := range applier.routes(t) {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range r.Match {
			for _, h := range m.Host {
				capped[h] = capped[h] || strings.Contains(string(raw), "3145728")
			}
		}
	}
	if !capped[custom] || !capped[auto] {
		t.Errorf("body limit by host = %v, want it on %s and %s", capped, custom, auto)
	}
}
