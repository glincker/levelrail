package ingress

import (
	"encoding/json"
	"strings"
	"testing"
)

func dns01SingleOpts(all bool, withProvider bool, routes ...ProxyRoute) RoutesOptions {
	o := RoutesOptions{ServerName: "ingress", ListenAddr: ":443", TLS: true, ACMEEnabled: true, DNS01AllHosts: all, Routes: routes}
	if withProvider {
		o.DNSProvider = CloudflareDNSProvider{Name: "cloudflare", APIToken: "test-token"}
	}
	return o
}

func dns01SingleJSON(t *testing.T, o RoutesOptions) (string, error) {
	t.Helper()
	cfg, err := BuildRoutesConfig(o)
	if err != nil {
		return "", err
	}
	b, merr := json.Marshal(cfg.Apps.TLS)
	if merr != nil {
		t.Fatal(merr)
	}
	return string(b), nil
}

func TestDNS01SingleHosts(t *testing.T) {
	single := ProxyRoute{Hosts: []string{"app.example.com"}, BackendDial: "127.0.0.1:9002"}
	wild := ProxyRoute{Hosts: []string{"*.example.com"}, BackendDial: "127.0.0.1:9001"}

	t.Run("off keeps HTTP-01 for single hosts", func(t *testing.T) {
		out, err := dns01SingleJSON(t, dns01SingleOpts(false, true, single))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "dns") && strings.Contains(out, "challenges") {
			t.Fatalf("unexpected DNS-01 challenge: %s", out)
		}
	})
	t.Run("on selects DNS-01 for single hosts", func(t *testing.T) {
		out, err := dns01SingleJSON(t, dns01SingleOpts(true, true, single))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "dns") || !strings.Contains(out, "app.example.com") {
			t.Fatalf("want DNS-01 policy for single host: %s", out)
		}
	})
	t.Run("on without credentials skips DNS-01 and still builds", func(t *testing.T) {
		out, err := dns01SingleJSON(t, dns01SingleOpts(true, false, single, wild))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, `"dns":`) || !strings.Contains(out, "app.example.com") {
			t.Fatalf("want non DNS-01 policies for every host: %s", out)
		}
	})
	t.Run("off wildcard path unchanged", func(t *testing.T) {
		cfg, err := BuildRoutesConfig(dns01SingleOpts(false, true, wild, single))
		if err != nil {
			t.Fatal(err)
		}
		if n := len(cfg.Apps.TLS.Automation.Policies); n != 2 {
			t.Fatalf("want 2 policies, got %d", n)
		}
	})
}

func TestDNS01SingleHostPolicyOnly(t *testing.T) {
	a := ProxyRoute{Hosts: []string{"a.example.com"}, BackendDial: "127.0.0.1:9001"}
	b := ProxyRoute{Hosts: []string{"b.example.com"}, BackendDial: "127.0.0.1:9002"}
	o := dns01SingleOpts(false, true, a, b)
	o.DNS01Hosts = []string{"A.example.com"}
	cfg, err := BuildRoutesConfig(o)
	if err != nil {
		t.Fatal(err)
	}
	pols := cfg.Apps.TLS.Automation.Policies
	if len(pols) != 2 || len(pols[0].Subjects) != 1 || pols[0].Subjects[0] != "a.example.com" || len(pols[1].Subjects) != 1 || pols[1].Subjects[0] != "b.example.com" {
		t.Fatalf("policies = %+v", pols)
	}
	first, _ := json.Marshal(pols[0])
	rest, _ := json.Marshal(pols[1])
	if !strings.Contains(string(first), "dns") || strings.Contains(string(rest), `"dns"`) {
		t.Fatalf("only the listed host may use DNS-01: %s / %s", first, rest)
	}
	t.Run("no provider ignores the list", func(t *testing.T) {
		o := dns01SingleOpts(false, false, a, b)
		o.DNS01Hosts = []string{"a.example.com"}
		cfg, err := BuildRoutesConfig(o)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(cfg.Apps.TLS.Automation.Policies); n != 1 {
			t.Fatalf("policies = %d, want the single HTTP-01 policy", n)
		}
	})
	t.Run("only listed host", func(t *testing.T) {
		o := dns01SingleOpts(false, true, a)
		o.DNS01Hosts = []string{"a.example.com"}
		cfg, err := BuildRoutesConfig(o)
		if err != nil || len(cfg.Apps.TLS.Automation.Policies) != 1 {
			t.Fatalf("err=%v cfg=%+v", err, cfg.Apps.TLS)
		}
	})
}

func TestDNS01ProviderPerZone(t *testing.T) {
	cf := CloudflareDNSProvider{Name: "cloudflare", APIToken: "cf-token"}
	r53 := Route53DNSProvider{Name: "route53", AccessKeyID: "r53-id", SecretAccessKey: "r53-secret"}
	route := ProxyRoute{Hosts: []string{"*.one.dev", "x.one.dev", "a.two.dev", "*.two.dev", "lost.dev"}, BackendDial: "127.0.0.1:9001"}
	build := func(all bool, pick func(string) DNS01Provider) []AutomationPolicy {
		t.Helper()
		o := dns01SingleOpts(all, false, route)
		o.DNSProvider, o.DNSProviderFor = cf, pick
		cfg, err := BuildRoutesConfig(o)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Apps.TLS.Automation.Policies
	}
	bySuffix := func(host string) DNS01Provider {
		switch {
		case strings.HasSuffix(host, "two.dev"):
			return r53
		case strings.HasSuffix(host, "one.dev"):
			return cf
		}
		return nil
	}
	for _, tc := range []struct {
		name string
		all  bool
		pick func(string) DNS01Provider
		want string
	}{
		{"default for every host changes nothing", true, func(string) DNS01Provider { return cf }, "cloudflare:*.one.dev,*.two.dev,x.one.dev,a.two.dev,lost.dev"},
		{"exact hosts come before wildcards", true, bySuffix, "cloudflare:x.one.dev,lost.dev route53:a.two.dev cloudflare:*.one.dev route53:*.two.dev"},
		{"http-01 hosts are left alone", false, bySuffix, "cloudflare:*.one.dev route53:*.two.dev http:x.one.dev,a.two.dev,lost.dev"},
		{"one provider that is not the default", true, func(string) DNS01Provider { return r53 }, "route53:x.one.dev,a.two.dev,lost.dev route53:*.one.dev,*.two.dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, p := range build(tc.all, tc.pick) {
				label := "http"
				if usesDNS01(p) {
					switch p.Issuers[0].(ACMEIssuer).Challenges.DNS.Provider {
					case cf:
						label = cf.Name
					case r53:
						label = r53.Name
					}
				}
				if len(p.Issuers) != 2 {
					t.Errorf("%v lost its fallback issuer", p.Subjects)
				}
				got = append(got, label+":"+strings.Join(p.Subjects, ","))
			}
			if s := strings.Join(got, " "); s != tc.want {
				t.Errorf("policies = %s\nwant       %s", s, tc.want)
			}
		})
	}
}
