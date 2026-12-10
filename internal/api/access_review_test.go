package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type routedConnector struct{ docker.Runtime }

func (routedConnector) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{Labels: map[string]string{appspec.ReservedLabelPrefix + "role": "cloudflare-tunnel"}}, nil
}

func (routedConnector) TailLogs(context.Context, string, int) (string, error) {
	return `INF Updated to new configuration config="{\"ingress\":[{\"hostname\":\"secret.demohost.dev\",\"service\":\"http://host.docker.internal:8080\"}]}"`, nil
}

func newTunnelAccessRouter(t *testing.T) (*Router, *store.DB) {
	t.Helper()
	rt, db := newFixitRouter(t)
	rt.execRuntime = func(string) (docker.Runtime, error) { return routedConnector{}, nil }
	if err := db.UpdateCloudflareTunnelSettings(context.Background(), store.CloudflareTunnelSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	return rt, db
}

func TestAccessTunnelHostnamesAreRootOnly(t *testing.T) {
	t.Parallel()
	rt, db := newTunnelAccessRouter(t)
	cookie := loginTestSession(t, rt, db)
	_, reader := mintToken(t, rt, cookie, `{"name":"access-reader"}`)
	for _, path := range []string{"/api/v1/setup/access", "/api/v1/fixes?all=1"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if !strings.Contains(rec.Body.String(), "secret.demohost.dev") {
			t.Errorf("root %s: %d lacks the hostname: %s", path, rec.Code, rec.Body)
		}
		rec = httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, guideTokenRequest(http.MethodGet, path, "", reader.Token))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "secret.demohost.dev") {
			t.Errorf("reader %s: %d leaked or failed: %s", path, rec.Code, rec.Body)
		}
	}
}

func TestAccessApplyRefusesStaleSuggestion(t *testing.T) {
	t.Parallel()
	rt, db := newTunnelAccessRouter(t)
	cookie := loginTestSession(t, rt, db)
	for _, c := range []struct {
		path, body string
		want       int
	}{
		{"/api/v1/setup/access/apply", `{"confirm":true}`, http.StatusBadRequest},
		{"/api/v1/setup/access/apply", `{"confirm":true,"suggestion_id":"stale"}`, http.StatusConflict},
		{"/api/v1/fixes/" + accessFixID + "/apply", `{"params":{"suggestion_id":"stale"}}`, http.StatusConflict},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, c.path, c.body))
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d: %s", c.path, c.body, rec.Code, c.want, rec.Body)
		}
	}
	if s, err := db.GetIngressSettings(context.Background()); err != nil || s.PrimaryDomain != "" {
		t.Fatalf("a refused apply changed settings: %q %v", s.PrimaryDomain, err)
	}
}

func TestAccessSuggestionIgnoresUnservedRequestHost(t *testing.T) {
	t.Parallel()
	if s := suggestAccess(accessFacts{requestHost: "elsewhere.demohost.dev", httpsOK: true}); len(s.Changes) != 0 {
		t.Fatalf("unserved host produced changes %+v", s.Changes)
	}
}
