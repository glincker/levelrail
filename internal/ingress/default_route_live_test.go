package ingress

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// TestDefaultRoute_Live proves unmatched hosts reach the default app on both
// listeners while known hosts and challenge paths never do.
func TestDefaultRoute_Live(t *testing.T) {
	skipUnderLoad(t)
	backend := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, name) }))
		t.Cleanup(s.Close)
		return s
	}
	web, def := backend("web"), backend("default")
	hash, err := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, protected := range []bool{false, true} {
		t.Run(fmt.Sprintf("protected=%v", protected), func(t *testing.T) {
			route := ProxyRoute{Hosts: []string{"def.test"}, BackendDial: def.Listener.Addr().String()}
			if protected {
				route.BasicAuth = &BasicAuthAccount{Username: "u", Password: string(hash)}
			}
			tlsPort, httpPort := freePort(t), freePort(t)
			hardening := DefaultHardening()
			cfg, err := BuildRoutesConfig(RoutesOptions{
				ServerName: "def", ListenAddr: fmt.Sprintf("127.0.0.1:%d", tlsPort), HTTPPort: httpPort,
				HTTPRedirect: true, TLS: true, StorageDir: t.TempDir(), Hardening: &hardening,
				Routes:  []ProxyRoute{{Hosts: []string{"web.test"}, BackendDial: web.Listener.Addr().String()}},
				Default: &DefaultRoute{Route: route, ExcludeHosts: []string{"web.test", "idle.test"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			d := New(testLogger(t))
			if err := d.Apply(context.Background(), cfg); err != nil {
				t.Fatalf("apply: %v", err)
			}
			t.Cleanup(func() { _ = d.Stop(context.Background()) })
			get := func(url, host string) (int, string) {
				c := &http.Client{
					Timeout:       5 * time.Second,
					Transport:     &http.Transport{TLSClientConfig: &tls.Config{ServerName: "web.test", InsecureSkipVerify: true}}, //nolint:gosec // local internal CA
					CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
				}
				deadline := time.Now().Add(15 * time.Second)
				for {
					req, _ := http.NewRequest(http.MethodGet, url, nil)
					req.Host = host
					resp, err := c.Do(req)
					if err != nil {
						if time.Now().After(deadline) {
							t.Fatalf("%s %s: %v", url, host, err)
						}
						time.Sleep(100 * time.Millisecond)
						continue
					}
					defer func() { _ = resp.Body.Close() }()
					return resp.StatusCode, readAll(resp)
				}
			}
			plain, secure := fmt.Sprintf("http://127.0.0.1:%d", httpPort), fmt.Sprintf("https://127.0.0.1:%d", tlsPort)
			if code, body := get(secure+"/", "203.0.113.7"); protected && code != http.StatusUnauthorized || !protected && body != "default" {
				t.Errorf("tls unmatched = %d %q", code, body)
			}
			code, body := get(plain+"/", "203.0.113.7")
			if protected && strings.Contains(body, "default") || !protected && body != "default" {
				t.Errorf("plain unmatched = %d %q", code, body)
			}
			if code, _ = get(plain+"/", "web.test"); code != http.StatusPermanentRedirect {
				t.Errorf("plain known host = %d, want 308", code)
			}
			if _, body = get(secure+"/", "web.test"); body != "web" {
				t.Errorf("tls known host = %q", body)
			}
			for _, u := range []string{plain, secure} {
				if code, body = get(u+"/", "idle.test"); body == "default" || code == http.StatusUnauthorized {
					t.Errorf("%s unrouted known host reached the default app: %d %q", u, code, body)
				}
				if code, body = get(u+"/.well-known/acme-challenge/token", "203.0.113.7"); body == "default" || code == http.StatusUnauthorized {
					t.Errorf("%s challenge path reached the default app: %d %q", u, code, body)
				}
			}
		})
	}
}
