package ingress

import (
	"context"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestApplyAsleepPoliciesLeavesGuardedHostsAlone(t *testing.T) {
	cache := []byte(`{"enabled":true,"rules":[{"match":{"kind":"prefix","path":"/"},"ttl_seconds":60}]}`)
	rows := []store.DomainTrafficPolicy{
		{Domain: "open.example.com", Kind: "cache", Spec: cache},
		{Domain: "locked.example.com", Kind: "cache", Spec: cache},
		{Domain: "waf.example.com", Kind: "cache", Spec: cache},
	}
	c := New(&policyFakeStore{fakeStore: &fakeStore{}, rows: rows}, newFakeRuntime(), &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)))
	wake := []ingress.WakeRoute{{App: "web", Dial: "127.0.0.1:1", Hosts: []string{"open.example.com", "locked.example.com", "waf.example.com", "plain.example.com"}}}
	access := asleepAccess{
		basicAuth: map[string]store.DomainBasicAuth{"locked.example.com": {}},
		waf:       map[string]store.DomainWAF{"waf.example.com": {WAFEnabled: true}},
	}
	var cached, plain []string
	for _, r := range c.applyAsleepPolicies(context.Background(), wake, access, store.IngressSettings{}, nil) {
		if r.CachePolicy != nil {
			cached = append(cached, r.Hosts...)
		} else {
			plain = append(plain, r.Hosts...)
		}
	}
	if len(cached) != 1 || cached[0] != "open.example.com" || len(plain) != 3 {
		t.Fatalf("cached = %v, plain = %v", cached, plain)
	}
}
