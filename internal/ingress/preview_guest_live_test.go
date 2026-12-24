package ingress

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestPreviewGuest_LiveStandsInForPassword(t *testing.T) {
	skipUnderLoad(t)
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("X-Forwarded-Uri"), "/_guest/") {
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusFound)
			return
		}
		if c, err := r.Cookie("gate_guest"); err != nil || c.Value != "good" {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer auth.Close()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "app cookie=%s", r.Header.Get("Cookie")) //nolint:gosec // test upstream echoes headers
	}))
	defer app.Close()
	hash, err := bcrypt.GenerateFromPassword([]byte("pw"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "guest", ListenAddr: addr, HTTPPort: freePort(t), StorageDir: t.TempDir(),
		Routes: []ProxyRoute{{
			Hosts: []string{"app.test"}, BackendDial: app.Listener.Addr().String(),
			BasicAuth:    &BasicAuthAccount{Username: "preview", Password: string(hash)},
			PreviewGuest: &AuthGate{URL: auth.URL, Timeout: time.Second},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Apps.HTTP.Servers["guest"].AutomaticHTTPS = &AutoHTTPSConfig{Disabled: true}
	d := New(testLogger(t))
	if err := d.Apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop(context.Background()) })

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, tc := range []struct {
		name, path, cookie, password string
		want                         int
		body                         string
	}{
		{"nobody", "/", "", "", http.StatusUnauthorized, ""},
		{"password", "/", "sid=1", "pw", http.StatusOK, "app cookie=sid=1"},
		{"wrong password", "/", "", "no", http.StatusUnauthorized, ""},
		{"guest", "/x", "sid=1; gate_guest=good", "", http.StatusOK, "app cookie=sid=1"},
		{"forged guest", "/x", "gate_guest=bad", "", http.StatusForbidden, ""},
		{"forged variable", "/x", previewGuestVar + "=1", "", http.StatusUnauthorized, ""},
		{"link", "/_guest/abc", "", "", http.StatusFound, ""},
	} {
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr+tc.path, nil)
		req.Host = "app.test"
		if tc.cookie != "" {
			req.Header.Set("Cookie", tc.cookie)
		}
		if tc.password != "" {
			req.SetBasicAuth("preview", tc.password)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want || strings.TrimSpace(string(body)) != tc.body {
			t.Errorf("%s = %d %q, want %d %q", tc.name, resp.StatusCode, body, tc.want, tc.body)
		}
	}
}
