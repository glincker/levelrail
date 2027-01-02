package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

type policyFakeStore struct {
	*fakeStore
	rows []store.DomainTrafficPolicy
	err  error
	// foreign moves an app into another project.
	foreign string
	ownIPv6 string
}

func (p *policyFakeStore) OwnersOfApps(context.Context) (map[string]*store.ResourceOwner, error) {
	owners := map[string]*store.ResourceOwner{"web": {TeamID: "t1", ProjectID: "p1"}, "api": {TeamID: "t1", ProjectID: "p1"}}
	if p.foreign != "" {
		owners[p.foreign] = &store.ResourceOwner{TeamID: "t1", ProjectID: "p2"}
	}
	return owners, nil
}

func (p *policyFakeStore) ListDomainTrafficPolicies(context.Context) ([]store.DomainTrafficPolicy, error) {
	return p.rows, p.err
}

func policyFixture(t *testing.T, rows []store.DomainTrafficPolicy, listErr error) (*Controller, *fakeApplier) {
	t.Helper()
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"a.example.com", "b.example.com"}}
	api := store.DesiredService{Name: "api", Image: "api:v1", Port: 80, Domains: []string{"api.example.com"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(web.Name, web.Image, ""), 34001)
	rt.seedRunning(application.ContainerName(api.Name, api.Image, ""), 34002)
	st := &policyFakeStore{fakeStore: &fakeStore{services: []store.DesiredService{web, api}}, rows: rows, err: listErr}
	applier := &fakeApplier{}
	return New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler))), applier
}

func routeJSON(t *testing.T, applier *fakeApplier, host string) string {
	t.Helper()
	for _, r := range applier.routes(t) {
		if len(r.Match) > 0 && len(r.Match[0].Host) > 0 && r.Match[0].Host[0] == host {
			raw, _ := json.Marshal(r.Handle)
			return string(raw)
		}
	}
	t.Fatalf("no route for %s", host)
	return ""
}

func TestController_TrafficPolicies(t *testing.T) {
	rows := []store.DomainTrafficPolicy{
		{Domain: "a.example.com", Kind: "forwarders", Spec: []byte(`{"rules":[
			{"match":{"kind":"prefix","path":"/api"},"action":"app","app":"api","strip_prefix":true},
			{"match":{"kind":"prefix","path":"/meta"},"action":"url","url":"http://169.254.169.254/latest"}]}`)},
		{Domain: "a.example.com", Kind: "headers", Spec: []byte(`{"rules":[{"side":"response","op":"set","name":"X-Policy","value":"on"}]}`)},
		{Domain: "b.example.com", Kind: "cache", Spec: []byte(`{not json`)},
	}
	c, applier := policyFixture(t, rows, nil)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	a := routeJSON(t, applier, "a.example.com")
	for _, want := range []string{`"X-Policy":["on"]`, `"strip_path_prefix":"/api"`, `"dial":"127.0.0.1:34002"`, `"status_code":502`} {
		if !strings.Contains(a, want) {
			t.Errorf("a.example.com handlers missing %s:\n%s", want, a)
		}
	}
	if strings.Contains(a, "169.254.169.254") {
		t.Errorf("metadata address reached the config: %s", a)
	}
	if b := routeJSON(t, applier, "b.example.com"); strings.Contains(b, "levelrail_cache") || strings.Contains(b, "subroute") {
		t.Errorf("undecodable row must leave b.example.com on defaults, got %s", b)
	}
	if api := routeJSON(t, applier, "api.example.com"); strings.Contains(api, "X-Policy") {
		t.Errorf("policy leaked onto another domain: %s", api)
	}

	before := a
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("second Reconcile() error = %v", err)
	}
	if after := routeJSON(t, applier, "a.example.com"); after != before {
		t.Errorf("reconcile is not idempotent:\n%s\n%s", before, after)
	}
}

func TestController_TrafficPolicies_CrossProjectRuleIsNotServed(t *testing.T) {
	rows := []store.DomainTrafficPolicy{{Domain: "a.example.com", Kind: "forwarders", Spec: []byte(`{"rules":[
		{"match":{"kind":"prefix","path":"/api"},"action":"app","app":"api"},
		{"match":{"kind":"prefix","path":"/self"},"action":"app","app":"web"}]}`)}}
	c, applier := policyFixture(t, rows, nil)
	c.store.(*policyFakeStore).foreign = "api"
	rec := &fakeDomainConds{}
	WithDomainConditionsRecorder(rec)(c)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	a := routeJSON(t, applier, "a.example.com")
	if strings.Contains(a, "127.0.0.1:34002") || !strings.Contains(a, `"status_code":502`) || !strings.Contains(a, "127.0.0.1:34001") {
		t.Fatalf("cross project rule: %s", a)
	}
	got, ok := rec.find("a.example.com", store.DomainCondPathRuleRefused)
	if !ok || got.Severity != store.DomainConditionDegraded || !strings.Contains(got.Message, "path /api goes to app api") || strings.Contains(got.Message, "/self") {
		t.Fatalf("conditions = %+v, want only the refused /api rule", rec.got)
	}
	c.store.(*policyFakeStore).foreign = ""
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("second Reconcile() error = %v", err)
	}
	if _, ok := rec.find("a.example.com", store.DomainCondPathRuleRefused); ok {
		t.Fatalf("conditions = %+v, want the item cleared once both apps share a project", rec.got)
	}
}

func (p *policyFakeStore) GetServerAddressOverride(context.Context) (store.ServerAddressOverride, error) {
	return store.ServerAddressOverride{IPv6: p.ownIPv6}, nil
}

func TestController_TrafficPolicies_OwnAddressIsNotServed(t *testing.T) {
	rows := []store.DomainTrafficPolicy{{Domain: "a.example.com", Kind: "forwarders", Spec: []byte(`{"rules":[
		{"match":{"kind":"prefix","path":"/own"},"action":"url","url":"http://203.0.113.5:9100"},
		{"match":{"kind":"prefix","path":"/own6"},"action":"url","url":"http://[2606:4700::5]:9100"},
		{"match":{"kind":"prefix","path":"/other"},"action":"url","url":"http://203.0.113.6:9100"}]}`)}}
	c, applier := policyFixture(t, rows, nil)
	c.publicHost = "203.0.113.5"
	c.store.(*policyFakeStore).ownIPv6 = "2606:4700::5"
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	a := routeJSON(t, applier, "a.example.com")
	if strings.Contains(a, "203.0.113.5:9100") || strings.Contains(a, "2606:4700::5") || !strings.Contains(a, "203.0.113.6:9100") {
		t.Fatalf("own addresses must answer 502 and the other one stay served: %s", a)
	}
}

func TestController_TrafficPolicies_StoreErrorFailsPass(t *testing.T) {
	c, applier := policyFixture(t, nil, errors.New("disk on fire"))
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() succeeded although policies could not be read; geo and header rules would silently disappear")
	}
	if applier.calls != 0 {
		t.Fatal("config applied without the domain policies")
	}
}

func TestController_TrafficPolicies_StoreWithoutSupport(t *testing.T) {
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"a.example.com"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(web.Name, web.Image, ""), 34001)
	applier := &fakeApplier{}
	c := New(&fakeStore{services: []store.DesiredService{web}}, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
}
