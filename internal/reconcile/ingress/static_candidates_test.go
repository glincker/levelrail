package ingress

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

type candidateFakeStore struct {
	*fakeStore
	list []store.DeployCandidate
}

func (s *candidateFakeStore) ListDeployCandidates(context.Context) ([]store.DeployCandidate, error) {
	return s.list, nil
}

func TestStaticCandidateIsNeverServedWithoutSignIn(t *testing.T) {
	const host = "try-1.apps.example.com"
	running := store.DeployCandidate{AppName: "site", ServiceName: "site--try-1", Host: host, Status: store.DeployCandidateRunning, StaticDir: t.TempDir()}
	removing := running
	removing.Status = store.DeployCandidateRemoving
	for name, tc := range map[string]struct {
		candidate store.DeployCandidate
		dial      string
		claimed   map[string]string
		routed    bool
	}{
		"behind the sign-in":   {running, "127.0.0.1:8080", map[string]string{}, true},
		"no sign-in endpoint":  {running, "", map[string]string{}, false},
		"being removed":        {removing, "127.0.0.1:8080", map[string]string{}, false},
		"host taken by an app": {running, "127.0.0.1:8080", map[string]string{host: "other"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			c := &Controller{store: &candidateFakeStore{fakeStore: &fakeStore{}, list: []store.DeployCandidate{tc.candidate}}, logger: slog.New(slog.DiscardHandler), dashboardDial: tc.dial, gateSecret: "s"}
			routes := c.staticCandidateRoutes(context.Background(), tc.claimed)
			if !tc.routed {
				if len(routes) != 0 {
					t.Fatalf("routed: %+v", routes)
				}
				return
			}
			if len(routes) != 1 || routes[0].AuthGate == nil {
				t.Fatalf("routes = %+v, want one behind the sign-in", routes)
			}
			// Even if a caller set them, a gated site must not get ungated side routes.
			routes[0].Proxies = []ingress.StaticProxy{{From: "/api/*", Path: "/:splat", Dial: "127.0.0.1:9999"}}
			routes[0].FormsDial, routes[0].FormsApp = "127.0.0.1:8080", "site"
			cfg, err := ingress.BuildRoutesConfig(ingress.RoutesOptions{ServerName: "srv", ListenAddr: ":80", StaticRoutes: routes})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got := string(raw)
			gate, files := strings.Index(got, "/api/v1/gate/check"), strings.Index(got, tc.candidate.StaticDir)
			if gate < 0 || files < gate || strings.Contains(got, "9999") || strings.Contains(got, "/_forms/") || !strings.Contains(got, "private, no-store") {
				t.Fatalf("config = %s", got)
			}
		})
	}
}
