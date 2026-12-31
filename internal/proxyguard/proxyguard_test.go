package proxyguard

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func dom(domain, app string) store.ServiceDomain {
	return store.ServiceDomain{Domain: domain, ServiceName: app}
}

func TestHasDomain(t *testing.T) {
	f := Facts{Domains: []store.ServiceDomain{dom("a.example.com", "web"), dom("b.example.com", "api")}}
	cases := []struct {
		app  string
		want bool
	}{
		{"web", true},
		{"api", true},
		{"worker", false},
		{"", false},
		{"WEB", false},
	}
	for _, tc := range cases {
		if got := f.HasDomain(tc.app); got != tc.want {
			t.Errorf("HasDomain(%q) = %v, want %v", tc.app, got, tc.want)
		}
	}
	if (Facts{}).HasDomain("web") {
		t.Error("empty facts should have no domain")
	}
}

func TestRestricted(t *testing.T) {
	web := dom("web.example.com", "web")
	web2 := dom("web2.example.com", "web")
	other := dom("other.example.com", "other")

	policy := func(kind string) []store.DomainTrafficPolicy {
		return []store.DomainTrafficPolicy{{Domain: "web.example.com", Kind: kind}}
	}

	cases := []struct {
		name  string
		facts Facts
		app   string
		want  bool
	}{
		{"empty facts", Facts{}, "web", false},
		{"app without domains", Facts{
			Gates: []store.DomainAuthGate{{Domain: "web.example.com", Enabled: true}},
		}, "web", false},
		{"plain domain", Facts{Domains: []store.ServiceDomain{web}}, "web", false},
		{"enabled gate", Facts{
			Domains: []store.ServiceDomain{web},
			Gates:   []store.DomainAuthGate{{Domain: "web.example.com", Enabled: true}},
		}, "web", true},
		{"disabled gate", Facts{
			Domains: []store.ServiceDomain{web},
			Gates:   []store.DomainAuthGate{{Domain: "web.example.com", Enabled: false}},
		}, "web", false},
		{"enabled key gate", Facts{
			Domains:  []store.ServiceDomain{web},
			KeyGates: []store.DomainKeyGate{{Domain: "web.example.com", Enabled: true}},
		}, "web", true},
		{"disabled key gate", Facts{
			Domains:  []store.ServiceDomain{web},
			KeyGates: []store.DomainKeyGate{{Domain: "web.example.com"}},
		}, "web", false},
		{"basic auth", Facts{
			Domains: []store.ServiceDomain{web},
			Basic:   []store.DomainBasicAuth{{Domain: "web.example.com", Username: "u"}},
		}, "web", true},
		{"geo policy", Facts{Domains: []store.ServiceDomain{web}, Policies: policy(trafficpolicy.KindGeo)}, "web", true},
		{"shield policy", Facts{Domains: []store.ServiceDomain{web}, Policies: policy(trafficpolicy.KindShield)}, "web", true},
		{"forwarders policy", Facts{Domains: []store.ServiceDomain{web}, Policies: policy(trafficpolicy.KindForwarders)}, "web", true},
		{"headers policy is not restrictive", Facts{Domains: []store.ServiceDomain{web}, Policies: policy(trafficpolicy.KindHeaders)}, "web", false},
		{"cache policy is not restrictive", Facts{Domains: []store.ServiceDomain{web}, Policies: policy(trafficpolicy.KindCache)}, "web", false},
		{"redirects policy is not restrictive", Facts{Domains: []store.ServiceDomain{web}, Policies: policy(trafficpolicy.KindRedirects)}, "web", false},
		{"unknown policy kind", Facts{Domains: []store.ServiceDomain{web}, Policies: policy("mystery")}, "web", false},
		{"restriction on another app's domain", Facts{
			Domains: []store.ServiceDomain{web, other},
			Gates:   []store.DomainAuthGate{{Domain: "other.example.com", Enabled: true}},
			Basic:   []store.DomainBasicAuth{{Domain: "other.example.com"}},
		}, "web", false},
		{"any one of several domains restricted", Facts{
			Domains: []store.ServiceDomain{web, web2},
			Basic:   []store.DomainBasicAuth{{Domain: "web2.example.com"}},
		}, "web", true},
		{"restriction on unmapped domain", Facts{
			Domains: []store.ServiceDomain{web},
			Gates:   []store.DomainAuthGate{{Domain: "ghost.example.com", Enabled: true}},
		}, "web", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.facts.Restricted(tc.app); got != tc.want {
				t.Errorf("Restricted(%q) = %v, want %v", tc.app, got, tc.want)
			}
		})
	}
}
