package ingress

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// The app sees the key id the check answered with, never the key or a client's forged id.
func TestAppKeyRoute_BackendNeverSeesKey(t *testing.T) {
	skipUnderLoad(t)
	check := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Levelrail-Key-Id", "real")
	}))
	defer check.Close()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "id="+r.Header.Get("X-Levelrail-Key-Id")+" key="+r.Header.Get("X-API-Key")) //nolint:gosec // test backend echoes headers for assertions, no browser
	}))
	defer app.Close()

	route := ProxyRoute{Hosts: []string{"app.test"}, BackendDial: app.Listener.Addr().String(), AppKey: &AuthGate{
		URL: check.URL, CopyHeaders: []string{"X-Levelrail-Key-Id"}, DropHeaders: []string{"X-API-Key"}, Timeout: time.Second,
	}}
	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	cfg, err := BuildRoutesConfig(RoutesOptions{ServerName: "keyed", ListenAddr: addr, Routes: []ProxyRoute{route}, HTTPPort: freePort(t), StorageDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Apps.HTTP.Servers["keyed"].AutomaticHTTPS = &AutoHTTPSConfig{Disabled: true}
	d := New(testLogger(t))
	if err := d.Apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop(context.Background()) })

	get := func(key string) (int, string) {
		req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "app.test"
		req.Header.Set("X-Levelrail-Key-Id", "forged")
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}
	if code, body := get("good"); code != http.StatusOK || body != "id=real key=" {
		t.Fatalf("good key = %d %q", code, body)
	}
	if code, _ := get(""); code != http.StatusUnauthorized {
		t.Fatalf("no key = %d, want 401", code)
	}
}

func TestAccessHandlers_SignInGateNeverSeesKey(t *testing.T) {
	gate := &AuthGate{URL: "https://auth.example.com"}
	key := &AuthGate{URL: "http://127.0.0.1:9", DropHeaders: []string{"X-API-Key"}}
	deletes := func(appKey *AuthGate) [][]string {
		t.Helper()
		hs, err := accessHandlers(nil, gate, nil, appKey)
		if err != nil {
			t.Fatal(err)
		}
		var out [][]string
		for _, h := range hs {
			if p, ok := h.(ReverseProxyHandler); ok {
				out = append(out, p.Headers.Request.Delete)
			}
		}
		return out
	}
	got := deletes(key)
	if len(got) != 2 {
		t.Fatalf("subrequests = %d, want the sign-in gate and the key check", len(got))
	}
	if !slices.Equal(got[0], []string{"X-API-Key", "X_API_Key"}) {
		t.Errorf("sign-in subrequest drops %v, want the key header", got[0])
	}
	if len(got[1]) != 0 {
		t.Errorf("key check loses %v", got[1])
	}
	if got := deletes(nil); len(got) != 1 || len(got[0]) != 0 {
		t.Errorf("without a key gate the subrequest drops %v", got)
	}
}
