package ingress

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

type gateGuardStore struct {
	*standaloneFakeStore
	rows []store.DomainTrafficPolicy
}

func (s *gateGuardStore) ListDomainTrafficPolicies(context.Context) ([]store.DomainTrafficPolicy, error) {
	return s.rows, nil
}

func (s *gateGuardStore) OwnersOfApps(context.Context) (map[string]*store.ResourceOwner, error) {
	return map[string]*store.ResourceOwner{"web": {ProjectID: "p1"}, "other": {ProjectID: "p1"}}, nil
}

func (s *gateGuardStore) ListLoginGatedApps(context.Context) (map[string]store.AppLoginGate, error) {
	return map[string]store.AppLoginGate{"web": {App: "web", Enabled: true}}, nil
}

func TestLoginGate_NoSideDoor(t *testing.T) {
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	other := store.DesiredService{Name: "other", Image: "img:v1", Port: 80, Domains: []string{"other.example.com"}}
	webContainer := application.ContainerName(web.Name, web.Image, "")
	rt := newFakeRuntime()
	rt.seedRunning(webContainer, 34567)
	rt.seedRunning(application.ContainerName(other.Name, other.Image, ""), 34568)

	forward := json.RawMessage(`{"rules":[{"match":{"kind":"prefix","path":"/x"},"action":"app","app":"web"}]}`)
	st := &gateGuardStore{
		standaloneFakeStore: &standaloneFakeStore{
			fakeStore: &fakeStore{services: []store.DesiredService{web, other}, streams: []store.AppStream{
				{ID: "s1", ServiceName: "web", ContainerPort: 80, HostPort: 7001},
				{ID: "s2", ServiceName: "other", ContainerPort: 80, HostPort: 7002},
			}},
			standalone: []store.StandaloneDomain{
				{Domain: "port.example.com", Target: "127.0.0.1:34567", WebSocket: true},
				{Domain: "ctr.example.com", Target: "container:" + webContainer + ":80", WebSocket: true},
				{Domain: "free.example.com", Target: "127.0.0.1:34568", WebSocket: true},
			},
		},
		rows: []store.DomainTrafficPolicy{{Domain: "other.example.com", Kind: "forwarders", Spec: forward}},
	}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	hosts := routeHosts(applier.routes(t))
	for _, host := range []string{"port.example.com", "ctr.example.com"} {
		if _, ok := hosts[host]; ok {
			t.Errorf("%s reaches the gated app", host)
		}
	}
	if _, ok := hosts["free.example.com"]; !ok {
		t.Error("a target on an ungated app must stay routed")
	}
	if got := hosts["other.example.com"]; got == "" || strings.Contains(got, "127.0.0.1:34567") {
		t.Errorf("forwarder dials the gated app: %s", got)
	}
	cfg, err := json.Marshal(applier.lastCfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfg), ":7001") || !strings.Contains(string(cfg), ":7002") {
		t.Errorf("want only the ungated stream, got %s", cfg)
	}
}
