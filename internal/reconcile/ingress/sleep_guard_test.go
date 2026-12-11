package ingress

import (
	"context"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

type sleepGuardStore struct {
	*policyFakeStore
	gates []store.DomainAuthGate
	abuse []store.AppAbusePolicy
}

func (s *sleepGuardStore) ListDomainAuthGates(context.Context) ([]store.DomainAuthGate, error) {
	return s.gates, nil
}

func (s *sleepGuardStore) ListAppAbusePolicies(context.Context) ([]store.AppAbusePolicy, error) {
	return s.abuse, nil
}

func TestSleepingHostsKeepTheirAccessControls(t *testing.T) {
	cache := []byte(`{"enabled":true,"rules":[{"match":{"kind":"prefix","path":"/"},"ttl_seconds":60}]}`)
	st := &sleepGuardStore{
		policyFakeStore: &policyFakeStore{fakeStore: &fakeStore{}, rows: []store.DomainTrafficPolicy{{Domain: "gate.example.com", Kind: "cache", Spec: cache}}},
		gates:           []store.DomainAuthGate{{Domain: "gate.example.com", Enabled: true, AuthURL: "http://auth.internal:80"}},
		abuse:           []store.AppAbusePolicy{{App: "web", Spec: []byte(`{"mode":"enforce","rps":5}`)}},
	}
	c := New(st, newFakeRuntime(), &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)),
		WithDomainBasicAuthSecrets(fixedPassword("pw")))
	c.wakeDial, c.wakeToken = "127.0.0.1:1", "t"
	ctx := context.Background()
	auth := map[string]store.DomainBasicAuth{"basic.example.com": {Domain: "basic.example.com", Username: "u"}}
	waf := map[string]store.DomainWAF{"waf.example.com": {RateLimitRPS: 3}}

	wake := c.guardedWakeRoutes(ctx, "web", []string{"basic.example.com", "waf.example.com", "gate.example.com"}, auth, waf, nil)
	wake, err := c.applyAuthGatesToWake(ctx, wake, nil)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]ingress.WakeRoute{}
	for _, r := range c.applyAsleepPolicies(ctx, wake, asleepAccess{basicAuth: auth, waf: waf}, store.IngressSettings{}, nil) {
		for _, h := range r.Hosts {
			by[h] = r
		}
	}
	if by["basic.example.com"].BasicAuth == nil || by["waf.example.com"].WAF == nil || by["gate.example.com"].AuthGate == nil {
		t.Fatalf("wake routes lost their access controls: %+v", by)
	}
	if by["gate.example.com"].CachePolicy != nil {
		t.Fatal("a gated host must not answer from the cache")
	}
	for h, r := range by {
		if r.Abuse == nil {
			t.Fatalf("%s lost the abuse defense", h)
		}
	}

	locked := New(st, newFakeRuntime(), &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)))
	if got := locked.guardedWakeRoutes(ctx, "web", []string{"basic.example.com"}, auth, nil, nil); len(got) != 0 {
		t.Fatalf("unresolvable basic auth must leave the host unrouted, got %+v", got)
	}
}

type fixedPassword string

func (p fixedPassword) Resolve(context.Context, string, string) (string, error) {
	return string(p), nil
}
