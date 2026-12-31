package ingress

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// Two signed in users of a gated route with a cache rule each get their own answer.
func TestGatedRoute_EachUserGetsOwnResponse(t *testing.T) {
	skipUnderLoad(t)
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-User", r.Header.Get("X-Token"))
		w.WriteHeader(http.StatusOK)
	}))
	defer auth.Close()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=300")
		_, _ = io.WriteString(w, "user="+r.Header.Get("X-User")+" token="+r.Header.Get("X-Token")) //nolint:gosec // test backend echoes headers for assertions, no browser
	}))
	defer app.Close()

	policy := &RoutePolicy{
		Policy: trafficpolicy.Policy{Cache: &trafficpolicy.Cache{Enabled: true, Rules: []trafficpolicy.CacheRule{{
			Match: trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: "/"}, TTLSeconds: 300, CacheWithCookies: true,
		}}}},
		Limits: trafficpolicy.DefaultLimits(),
	}
	check := &AuthGate{URL: auth.URL, CopyHeaders: []string{"X-User"}, Timeout: time.Second}
	keys := &AuthGate{URL: auth.URL, CopyHeaders: []string{"X-User"}, DropHeaders: []string{"X-Token"}, Timeout: time.Second}

	tests := []struct {
		name  string
		route ProxyRoute
	}{
		{"auth gate", ProxyRoute{AuthGate: check}},
		{"app key", ProxyRoute{AppKey: keys}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			route := tt.route
			route.Hosts, route.BackendDial, route.Policy = []string{"app.test"}, app.Listener.Addr().String(), policy
			addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
			cfg, err := BuildRoutesConfig(RoutesOptions{ServerName: "gated", ListenAddr: addr, Routes: []ProxyRoute{route}, HTTPPort: freePort(t), StorageDir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			cfg.Apps.HTTP.Servers["gated"].AutomaticHTTPS = &AutoHTTPSConfig{Disabled: true}
			d := New(testLogger(t))
			if err := d.Apply(context.Background(), cfg); err != nil {
				t.Fatalf("apply: %v", err)
			}
			t.Cleanup(func() { _ = d.Stop(context.Background()) })

			for _, user := range []string{"alice", "bob"} {
				req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/me", http.NoBody)
				if err != nil {
					t.Fatal(err)
				}
				req.Host = "app.test"
				req.Header.Set("X-Token", user)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				want := "user=" + user + " token="
				if route.AppKey == nil {
					want += user
				}
				if string(body) != want {
					t.Errorf("%s got %q, want %q", user, body, want)
				}
			}
		})
	}
}
