package ingress

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type besideSrc struct {
	hub             []string
	optOut, off     map[string]bool
	previews        []store.PreviewEnvironment
	branches        []store.BranchDeploy
	hubErr, optErr  error
	offErr, prevErr error
	branchErr       error
	firewall        []store.EdgeFirewallRule
	reach           []store.DomainReach
	fwErr, reachErr error
}

func (s besideSrc) ListEdgeFirewallRules(context.Context) ([]store.EdgeFirewallRule, error) {
	return s.firewall, s.fwErr
}

func (s besideSrc) ListDomainReach(context.Context) ([]store.DomainReach, error) {
	return s.reach, s.reachErr
}

func (s besideSrc) ActiveHubProtectedHosts(context.Context) ([]string, error) {
	return s.hub, s.hubErr
}

func (s besideSrc) ListAppAutoHostOptOuts(context.Context) (map[string]bool, error) {
	return s.optOut, s.optErr
}

func (s besideSrc) ListAppAutoHostBesideOff(context.Context) (map[string]bool, error) {
	return s.off, s.offErr
}

func (s besideSrc) ListPreviewEnvironments(context.Context) ([]store.PreviewEnvironment, error) {
	return s.previews, s.prevErr
}

func (s besideSrc) ListBranchDeploys(context.Context) ([]store.BranchDeploy, error) {
	return s.branches, s.branchErr
}

func TestAutoBesideRulesServesBeside(t *testing.T) {
	src := besideSrc{
		hub:      []string{"Guarded.example.com"},
		optOut:   map[string]bool{"quiet": true, "shop-api": true},
		off:      map[string]bool{"old": true},
		previews: []store.PreviewEnvironment{{AppName: "old", PreviewAppID: "old-pr-4"}, {AppName: "shop", PreviewAppID: "shop-pr-1"}},
		branches: []store.BranchDeploy{{AppName: "quiet", DeployAppID: "quiet-dev"}},
	}
	rules, err := LoadAutoBesideRules(t.Context(), src, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	open := []string{"open.example.com"}
	cases := []struct {
		name     string
		svc      store.DesiredService
		hosts    []string
		settings store.IngressSettings
		gated    bool
		want     bool
	}{
		{"plain app", store.DesiredService{Name: "web", Port: 80}, open, store.IngressSettings{}, false, true},
		{"no domain", store.DesiredService{Name: "web", Port: 80}, nil, store.IngressSettings{}, false, false},
		{"turned off everywhere", store.DesiredService{Name: "web", Port: 80}, open, store.IngressSettings{FallbackDomainsDisabled: true}, false, false},
		{"gated preview", store.DesiredService{Name: "web", Port: 80}, open, store.IngressSettings{}, true, false},
		{"canary", store.DesiredService{Name: "web" + store.CanaryServiceSuffix, Port: 80}, open, store.IngressSettings{}, false, false},
		{"provider protected domain", store.DesiredService{Name: "web", Port: 80}, []string{"guarded.example.com"}, store.IngressSettings{}, false, false},
		{"provider protected default domain", store.DesiredService{Name: "web", Port: 80, Domains: []string{"guarded.example.com"}}, open, store.IngressSettings{}, false, false},
		{"opted out", store.DesiredService{Name: "quiet", Port: 80}, open, store.IngressSettings{}, false, false},
		{"had a domain before", store.DesiredService{Name: "old", Port: 80}, open, store.IngressSettings{}, false, false},
		{"preview of such an app", store.DesiredService{Name: "old-pr-4", Port: 80}, open, store.IngressSettings{}, false, false},
		{"branch deploy of an opted out app", store.DesiredService{Name: "quiet-dev", Port: 80}, open, store.IngressSettings{}, false, false},
		{"preview service of an opted out service", store.DesiredService{Name: "shop-pr-1-api", AppID: "shop-pr-1", Port: 80}, open, store.IngressSettings{}, false, false},
		{"its sibling service", store.DesiredService{Name: "shop-pr-1-web", AppID: "shop-pr-1", Port: 80}, open, store.IngressSettings{}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rules.ServesBeside(tc.svc, tc.hosts, tc.settings, tc.gated); got != tc.want {
				t.Errorf("ServesBeside() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAutoBesideFollowsFirewallAndReach(t *testing.T) {
	const host = "app.example.com"
	rule := func(scope string, enabled, dryRun bool) besideSrc {
		return besideSrc{firewall: []store.EdgeFirewallRule{{ID: "r1", Scope: scope, Enabled: enabled, DryRun: dryRun, Action: "deny"}}}
	}
	reach := func(override, detected string) besideSrc {
		return besideSrc{reach: []store.DomainReach{{Domain: "App.example.com", Override: override, Detected: detected}}}
	}
	for name, tc := range map[string]struct {
		src  besideSrc
		want bool
	}{
		"rule for this host":          {rule(host, true, false), false},
		"rule turned off":             {rule(host, false, false), true},
		"rule only being tried":       {rule(host, true, true), true},
		"rule for another host":       {rule("other.example.com", true, false), true},
		"rule for every host":         {rule("", true, false), true},
		"rule for the app":            {rule("app:web", true, false), true},
		"detected tailnet":            {reach("", "tailnet"), false},
		"detected tunnel":             {reach("", "tunnel"), false},
		"chosen tailnet":              {reach("tailnet", "direct"), false},
		"chosen direct over a tunnel": {reach("direct", "tunnel"), true},
		"automatic keeps detection":   {reach("auto", "tunnel"), false},
		"dns-01 stays public":         {reach("", "dns01"), true},
	} {
		t.Run(name, func(t *testing.T) {
			rules, err := LoadAutoBesideRules(t.Context(), tc.src, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if got := rules.ServesBeside(store.DesiredService{Name: "web", Port: 80}, []string{host}, store.IngressSettings{}, false); got != tc.want {
				t.Errorf("ServesBeside() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLoadAutoBesideRulesReturnsFailedReads(t *testing.T) {
	down := errors.New("db down")
	for name, src := range map[string]besideSrc{
		"provider protection": {hubErr: down},
		"opt-outs":            {optErr: down},
		"earlier domains":     {offErr: down},
		"previews":            {prevErr: down},
		"branch deploys":      {branchErr: down},
		"firewall rules":      {fwErr: down},
		"domain reach":        {reachErr: down},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadAutoBesideRules(t.Context(), src, time.Now()); !errors.Is(err, down) {
				t.Errorf("error = %v, want the failed read", err)
			}
		})
	}
}
