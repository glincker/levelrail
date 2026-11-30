package ingress

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func previewOpts(hosts ...string) RoutesOptions {
	routes := make([]ProxyRoute, 0, len(hosts))
	for i, h := range hosts {
		routes = append(routes, ProxyRoute{Hosts: []string{h}, BackendDial: "127.0.0.1:" + string(rune('1'+i)) + "000"})
	}
	return RoutesOptions{
		ServerName: "ingress", ListenAddr: ":443", TLS: true, ACMEEnabled: true,
		DNSProvider: CloudflareDNSProvider{Name: "cloudflare", APIToken: "test-token"},
		Routes:      routes,
	}
}

func TestPreviewDomainWildcardSubjectOnly(t *testing.T) {
	pw := PreviewWildcard{Domain: "previews.example.com", Keep: []string{"www.previews.example.com"},
		Hosts: []string{"a.previews.example.com", "b.previews.example.com", "www.previews.example.com", "x.a.previews.example.com"}}
	tests := []struct {
		name  string
		hosts []string
		pw    PreviewWildcard
		dns   bool
		want  []string
	}{
		{"previews ride the wildcard", []string{"app.example.com", "a.previews.example.com", "b.previews.example.com"}, pw, true,
			[]string{"app.example.com", "*.previews.example.com"}},
		{"reserved label keeps its own subject", []string{"www.previews.example.com", "a.previews.example.com"}, pw, true,
			[]string{"www.previews.example.com", "*.previews.example.com"}},
		{"nested label is not covered by one wildcard", []string{"x.a.previews.example.com"}, pw, true,
			[]string{"x.a.previews.example.com", "*.previews.example.com"}},
		{"explicit wildcard is not duplicated", []string{"*.previews.example.com", "a.previews.example.com"}, pw, true,
			[]string{"*.previews.example.com"}},
		{"preview domain equal to base wildcard is one subject", []string{"*.example.com", "a.example.com"}, PreviewWildcard{Domain: "example.com", Hosts: []string{"a.example.com"}}, true,
			[]string{"*.example.com"}},
		{"preview equal to base keeps every non-preview app host", []string{"shop.example.com", "api.example.com", "a.example.com"}, PreviewWildcard{Domain: "example.com", Hosts: []string{"a.example.com"}}, true,
			[]string{"shop.example.com", "api.example.com", "*.example.com"}},
		{"explicit app host under the preview domain keeps its own subject", []string{"x.previews.example.com", "a.previews.example.com"}, pw, true,
			[]string{"x.previews.example.com", "*.previews.example.com"}},
		{"explicit host of another app stays", []string{"api.example.com", "a.previews.example.com"}, pw, true,
			[]string{"api.example.com", "*.previews.example.com"}},
		{"no provider: unchanged", []string{"a.previews.example.com"}, pw, false, []string{"a.previews.example.com"}},
		{"off: unchanged", []string{"a.previews.example.com"}, PreviewWildcard{}, true, []string{"a.previews.example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.pw.certSubjects(tt.hosts, tt.dns)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("subjects = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPreviewDomainWildcardConfig(t *testing.T) {
	for _, dns01All := range []bool{false, true} {
		opts := previewOpts("app.example.com", "a.previews.example.com", "b.previews.example.com")
		opts.DNS01AllHosts = dns01All
		opts.PreviewWildcard = PreviewWildcard{Domain: "previews.example.com", Hosts: []string{"a.previews.example.com", "b.previews.example.com"}}
		cfg, err := BuildRoutesConfig(opts)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(cfg.Apps.TLS.Automation)
		s := string(raw)
		if !strings.Contains(s, `"*.previews.example.com"`) {
			t.Fatalf("dns01_all=%v: wildcard subject missing: %s", dns01All, s)
		}
		if strings.Contains(s, `"a.previews.example.com"`) || strings.Contains(s, `"b.previews.example.com"`) {
			t.Fatalf("dns01_all=%v: preview hosts must not be per-host subjects: %s", dns01All, s)
		}
		// Routes keep exact hosts: no wildcard route shadows an app.
		routes, _ := json.Marshal(cfg.Apps.HTTP)
		if strings.Contains(string(routes), `"*.previews.example.com"`) {
			t.Fatalf("wildcard must not become a route host: %s", routes)
		}
	}
}

func TestPreviewDomainOffKeepsConfigIdentical(t *testing.T) {
	configs := []RoutesOptions{
		previewOpts("app.example.com"),
		previewOpts("app.example.com", "*.example.com"),
		previewOpts("a.previews.example.com", "b.previews.example.com"),
	}
	noDNS := previewOpts("a.previews.example.com")
	noDNS.DNSProvider = nil
	configs = append(configs, noDNS)
	for i, base := range configs {
		want, err := BuildRoutesConfig(base)
		if err != nil {
			t.Fatal(err)
		}
		// A preview domain with no provider must also leave the config untouched.
		// Off (empty domain) with a provider present, even with leftover hosts, and no provider with a domain.
		variants := []PreviewWildcard{
			{},
			{Hosts: []string{"a.previews.example.com", "b.previews.example.com"}, Keep: []string{"www.previews.example.com"}},
		}
		if base.DNSProvider == nil {
			variants = append(variants, PreviewWildcard{Domain: "previews.example.com", Hosts: []string{"a.previews.example.com"}})
		}
		for vi, pw := range variants {
			withPW := base
			withPW.PreviewWildcard = pw
			got, err := BuildRoutesConfig(withPW)
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(want)
			b, _ := json.Marshal(got)
			if string(a) != string(b) {
				t.Fatalf("config %d variant %d differs:\n%s\n%s", i, vi, a, b)
			}
		}
	}
}
