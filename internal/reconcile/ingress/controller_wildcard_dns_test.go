package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// fakeDNSTokenResolver is a hand-written fake for
// CloudflareDNSTokenResolver, mirroring fakeApplier's "record what was
// asked for, return a scripted result" shape.
type fakeDNSTokenResolver struct {
	token       string
	err         error
	resolveArgs []string // serviceName, envKey from the last Resolve call
}

func (f *fakeDNSTokenResolver) Resolve(_ context.Context, serviceName, envKey string) (string, error) {
	f.resolveArgs = []string{serviceName, envKey}
	if f.err != nil {
		return "", f.err
	}
	return f.token, nil
}

// TestController_Reconcile_CloudflareDNSDisabledByDefault_RegressionUnchanged
// is this feature's own regression test: WithCloudflareDNSTokens never
// set, or set but store.CloudflareDNSSettings.Enabled false, must produce
// the exact same single-policy config as if the feature didn't exist,
// even for a wildcard domain.
func TestController_Reconcile_CloudflareDNSDisabledByDefault_RegressionUnchanged(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"*.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{
		services: []store.DesiredService{desired},
		settings: store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com"},
		// dnsSettings left at zero value: Enabled false.
	}
	resolver := &fakeDNSTokenResolver{token: "should-not-be-used"}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithCloudflareDNSTokens(resolver))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	policies := applier.lastCfg.Apps.TLS.Automation.Policies
	if len(policies) != 1 {
		t.Fatalf("policies = %+v, want exactly one (DNS-01 must not activate while disabled)", policies)
	}
	raw, err := json.Marshal(policies[0].Issuers[0])
	if err != nil {
		t.Fatalf("marshal issuer: %v", err)
	}
	if strings.Contains(string(raw), "api_token") {
		t.Errorf("issuer JSON = %s, must not contain a cloudflare api_token while disabled", raw)
	}
}

// TestController_Reconcile_CloudflareDNSEnabled_ThreadsTokenIntoConfig
// proves the token actually reaches ingress.BuildRoutesConfig, split into
// its own DNS-01 policy, once both store.CloudflareDNSSettings.Enabled
// and WithCloudflareDNSTokens are set.
func TestController_Reconcile_CloudflareDNSEnabled_ThreadsTokenIntoConfig(t *testing.T) {
	wildcard := store.DesiredService{Name: "wild", Image: "img:v1", Port: 80, Domains: []string{"*.example.com"}}
	plain := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}

	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(wildcard.Name, wildcard.Image, ""), 34567)
	rt.seedRunning(application.ContainerName(plain.Name, plain.Image, ""), 34568)

	st := &fakeStore{
		services:    []store.DesiredService{wildcard, plain},
		settings:    store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com"},
		dnsSettings: store.CloudflareDNSSettings{Enabled: true},
	}
	resolver := &fakeDNSTokenResolver{token: "cf-test-token"}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithCloudflareDNSTokens(resolver))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	wantArgs := []string{store.CloudflareDNSSecretsKey(), store.CloudflareDNSTokenEnvKey}
	if len(resolver.resolveArgs) != 2 || resolver.resolveArgs[0] != wantArgs[0] || resolver.resolveArgs[1] != wantArgs[1] {
		t.Errorf("Resolve() called with %v, want %v", resolver.resolveArgs, wantArgs)
	}

	policies := applier.lastCfg.Apps.TLS.Automation.Policies
	if len(policies) != 2 {
		t.Fatalf("policies = %+v, want exactly two (one DNS-01 for the wildcard, one plain ACME for the rest)", policies)
	}

	raw, err := json.Marshal(policies)
	if err != nil {
		t.Fatalf("marshal policies: %v", err)
	}
	for _, want := range []string{`"cf-test-token"`, `"*.example.com"`, `"web.example.com"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("policies JSON = %s, want to contain %s", raw, want)
		}
	}
}

// TestController_Reconcile_CloudflareDNSResolveError_FailsOpen proves a
// token-resolve failure never blocks the whole ingress reconcile: it
// just falls back to no DNS-01 for this pass.
func TestController_Reconcile_CloudflareDNSResolveError_FailsOpen(t *testing.T) {
	desired := store.DesiredService{Name: "wild", Image: "img:v1", Port: 80, Domains: []string{"*.example.com"}}
	target := application.ContainerName(desired.Name, desired.Image, "")

	rt := newFakeRuntime()
	rt.seedRunning(target, 34567)

	st := &fakeStore{
		services:    []store.DesiredService{desired},
		settings:    store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com"},
		dnsSettings: store.CloudflareDNSSettings{Enabled: true},
	}
	resolver := &fakeDNSTokenResolver{err: errors.New("secrets: master key not set")}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithCloudflareDNSTokens(resolver))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: a token-resolve failure must not fail the whole reconcile", err)
	}

	policies := applier.lastCfg.Apps.TLS.Automation.Policies
	if len(policies) != 1 {
		t.Fatalf("policies = %+v, want exactly one (fell back to plain ACME)", policies)
	}
}

func TestController_Reconcile_HubDNSToken(t *testing.T) {
	const hubToken = "hub-test-token"
	route53 := &fakeRoute53CredentialResolver{values: map[string]string{
		store.Route53DNSAccessKeyIDEnvKey: "r53-id", store.Route53DNSSecretAccessKeyEnvKey: "r53-secret",
	}}
	for _, tc := range []struct {
		name    string
		token   string
		err     error
		route53 bool
		cfToken string
		// cfBroken enables the pasted token although it cannot be read.
		cfBroken bool
		zone     domainreach.Zone
		want     string // credential expected in the policies, "" for no DNS-01
	}{
		{name: "hub only", token: hubToken, zone: domainreach.ZoneManaged, want: hubToken},
		{name: "zone not in the hub account", token: hubToken, zone: domainreach.ZoneNotManaged},
		{name: "zone unknown", token: hubToken, zone: domainreach.ZoneUnknown},
		{name: "enabled token unreadable", token: hubToken, zone: domainreach.ZoneManaged, cfBroken: true},
		{name: "route53 wins over hub", token: hubToken, route53: true, want: "r53-id"},
		{name: "own cloudflare token wins over hub", token: hubToken, cfToken: "own-token", want: "own-token"},
		{name: "hub without dns rights"},
		{name: "failed lookup", token: hubToken, err: errors.New("lookup failed for " + hubToken)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desired := store.DesiredService{Name: "wild", Image: "img:v1", Port: 80, Domains: []string{"*.example.com"}}
			rt := newFakeRuntime()
			rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
			st := &fakeStore{
				services:        []store.DesiredService{desired},
				settings:        store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com"},
				dnsSettings:     store.CloudflareDNSSettings{Enabled: tc.cfToken != "" || tc.cfBroken},
				route53Settings: store.Route53DNSSettings{Enabled: tc.route53},
			}
			var logs strings.Builder
			applier := &fakeApplier{}
			opts := []Option{
				WithLogger(slog.New(slog.NewTextHandler(&logs, nil))),
				WithCloudflareDNSTokens(&fakeDNSTokenResolver{token: tc.cfToken}),
				WithRoute53DNSCredentials(route53),
				WithHubDNSToken(func(context.Context) (string, error) { return tc.token, tc.err }),
				WithAutoDNS01(nil, func(context.Context, string, string) domainreach.Zone { return tc.zone }),
			}
			if _, err := New(st, rt, applier, opts...).Reconcile(t.Context()); err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			raw, err := json.Marshal(applier.lastCfg.Apps.TLS.Automation.Policies)
			if err != nil {
				t.Fatalf("marshal policies: %v", err)
			}
			for _, cred := range []string{hubToken, "own-token", "r53-id"} {
				if got := strings.Contains(string(raw), cred); got != (cred == tc.want) {
					t.Errorf("policies contain %q = %v, want %v", cred, got, cred == tc.want)
				}
			}
			if got := DNS01Covers(t.Context(), st, "*.example.com", opts...); got != (tc.want != "") {
				t.Errorf("DNS01Covers() = %v, want %v", got, tc.want != "")
			}
			if strings.Contains(logs.String(), hubToken) {
				t.Error("the hub token reached the log")
			}
		})
	}
}

func TestController_Reconcile_HubDNSAllHostsOnlyManagedZones(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"a.mine.dev", "b.other.dev", "*.other.dev"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
	st := &fakeStore{services: []store.DesiredService{desired}, settings: store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com"}}
	applier := &fakeApplier{}
	c := New(st, rt, applier,
		WithHubDNSToken(func(context.Context) (string, error) { return "hub-test-token", nil }),
		WithDNS01AllHosts(func(context.Context) bool { return true }),
		WithAutoDNS01(nil, func(_ context.Context, _, host string) domainreach.Zone {
			if strings.HasSuffix(host, "mine.dev") {
				return domainreach.ZoneManaged
			}
			return domainreach.ZoneNotManaged
		}))
	if _, err := c.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	var viaDNS, viaHTTP []string
	for _, p := range applier.lastCfg.Apps.TLS.Automation.Policies {
		if iss, ok := p.Issuers[0].(ingress.ACMEIssuer); ok && iss.Challenges != nil && iss.Challenges.DNS != nil {
			viaDNS = append(viaDNS, p.Subjects...)
		} else {
			viaHTTP = append(viaHTTP, p.Subjects...)
		}
	}
	slices.Sort(viaHTTP)
	if !slices.Equal(viaDNS, []string{"a.mine.dev"}) || !slices.Equal(viaHTTP, []string{"*.other.dev", "b.other.dev"}) {
		t.Fatalf("dns = %v, http = %v", viaDNS, viaHTTP)
	}
}

func TestController_Reconcile_ProviderPerZone(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"*.one.dev", "*.two.dev"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
	st := &fakeStore{
		services:        []store.DesiredService{desired},
		settings:        store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com"},
		dnsSettings:     store.CloudflareDNSSettings{Enabled: true},
		route53Settings: store.Route53DNSSettings{Enabled: true},
	}
	stubNameServers(t, "two.dev", func() ([]string, error) { return nil, errors.New("timeout") })
	var logs strings.Builder
	applier := &fakeApplier{}
	c := New(st, rt, applier,
		WithLogger(slog.New(slog.NewTextHandler(&logs, nil))),
		WithCloudflareDNSTokens(&fakeDNSTokenResolver{token: "cf-token"}),
		WithRoute53DNSCredentials(&fakeRoute53CredentialResolver{values: map[string]string{
			store.Route53DNSAccessKeyIDEnvKey: "r53-id", store.Route53DNSSecretAccessKeyEnvKey: "r53-secret",
		}}),
		WithHubDNSToken(func(context.Context) (string, error) {
			t.Error("the hub token was read although other providers are enabled")
			return "hub-token", nil
		}),
		WithAutoDNS01(nil, func(_ context.Context, provider, host string) domainreach.Zone {
			if (provider == "route53") == (host == "two.dev") {
				return domainreach.ZoneManaged
			}
			return domainreach.ZoneNotManaged
		}))
	if _, err := c.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	creds := map[string]string{"*.one.dev": "cf-token", "*.two.dev": "r53-id"}
	seen := 0
	for _, p := range applier.lastCfg.Apps.TLS.Automation.Policies {
		raw, err := json.Marshal(p.Issuers)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range p.Subjects {
			seen++
			for host, cred := range creds {
				if strings.Contains(string(raw), cred) != (host == h) {
					t.Errorf("%s: policy uses %q = %v", h, cred, host != h)
				}
			}
		}
	}
	if seen != len(creds) {
		t.Errorf("hosts in policies = %d, want %d", seen, len(creds))
	}
	for _, cred := range []string{"cf-token", "r53-id", "r53-secret"} {
		if strings.Contains(logs.String(), cred) {
			t.Errorf("%q reached the log", cred)
		}
	}
}

func TestController_Reconcile_HubDNSUsesTheAccountOfEachZone(t *testing.T) {
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"*.one.dev", "*.two.dev", "*.broken.dev"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
	st := &fakeStore{services: []store.DesiredService{desired}, settings: store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com"}}
	applier := &fakeApplier{}
	opts := []Option{
		WithHubDNSToken(func(context.Context) (string, error) { return "hub-test-one", nil }),
		WithHubDNSTokenFor(func(_ context.Context, host string) (string, error) {
			switch host {
			case "one.dev":
				return "hub-test-one", nil
			case "two.dev":
				return "hub-test-two", nil
			}
			return "", errors.New("lookup failed")
		}),
		WithAutoDNS01(nil, func(context.Context, string, string) domainreach.Zone { return domainreach.ZoneManaged }),
	}
	if _, err := New(st, rt, applier, opts...).Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range applier.lastCfg.Apps.TLS.Automation.Policies {
		iss, ok := p.Issuers[0].(ingress.ACMEIssuer)
		if !ok || iss.Challenges == nil || iss.Challenges.DNS == nil {
			continue
		}
		cf, _ := iss.Challenges.DNS.Provider.(ingress.CloudflareDNSProvider)
		for _, h := range p.Subjects {
			got[h] = cf.APIToken
		}
	}
	if len(got) != 2 || got["*.one.dev"] != "hub-test-one" || got["*.two.dev"] != "hub-test-two" {
		t.Fatalf("DNS-01 accounts per host = %v", got)
	}
	if !DNS01Covers(t.Context(), st, "*.two.dev", opts...) || DNS01Covers(t.Context(), st, "*.broken.dev", opts...) {
		t.Error("DNS01Covers must follow the account lookup")
	}
}
