package ingress

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/trafficpolicy"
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

// TestDefaultRoute_LiveDashboardCookies proves the default app and its address
// routes never see or set dashboard cookies, while other hosts are untouched.
func TestDefaultRoute_LiveDashboardCookies(t *testing.T) {
	skipUnderLoad(t)
	sets := []string{"session_token=evil; Path=/", " session_token =evil", "=session_token=evil", "__Host-gate_session=evil; Secure; Path=/", "authx_session=evil", "mine=1; Path=/", "session_token_app=2", "theme=session_token=x"}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, c := range sets {
			w.Header().Add("Set-Cookie", c)
		}
		if r.URL.Path == "/upgrade" {
			conn, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSet-Cookie: session_token=evil\r\nSet-Cookie: mine=1\r\n\r\n")
			_ = buf.Flush()
			return
		}
		_, _ = fmt.Fprint(w, strings.Join(r.Header.Values("Cookie"), "|")) //nolint:gosec // test backend echoes headers back to the test
	}))
	t.Cleanup(app.Close)
	dial := app.Listener.Addr().String()
	tlsPort, httpPort := freePort(t), freePort(t)
	hardening := DefaultHardening()
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "def", ListenAddr: fmt.Sprintf("127.0.0.1:%d", tlsPort), HTTPPort: httpPort,
		HTTPRedirect: true, TLS: true, StorageDir: t.TempDir(), Hardening: &hardening,
		Routes: []ProxyRoute{
			{Hosts: []string{"web.test"}, BackendDial: dial},
			{Hosts: []string{"198.51.100.4"}, BackendDial: dial, ServerAddress: true},
		},
		Default: &DefaultRoute{Route: ProxyRoute{Hosts: []string{"def.test"}, BackendDial: dial}, ExcludeHosts: []string{"web.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := New(testLogger(t))
	if err := d.Apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop(context.Background()) })
	c := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{ServerName: "web.test", InsecureSkipVerify: true}}, //nolint:gosec // local internal CA
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	get := func(url, host string, upgrade bool) (string, []string) {
		deadline := time.Now().Add(15 * time.Second)
		for {
			req, _ := http.NewRequest(http.MethodGet, url, nil)
			req.Host = host
			req.Header["Cookie"] = []string{"a=1;session_token = s1 ;b=2", "session_token=s2", "c=\"3\"; __Secure-saml_flow=s3;  trusted_device=s4;d=session_token", "=session_token=s5; __Host-gate_session=s6"}
			if upgrade {
				req.Header.Set("Connection", "Upgrade")
				req.Header.Set("Upgrade", "websocket")
			}
			resp, err := c.Do(req)
			if err != nil {
				if time.Now().After(deadline) {
					t.Fatalf("%s %s: %v", url, host, err)
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			defer func() { _ = resp.Body.Close() }()
			if upgrade {
				if resp.StatusCode != http.StatusSwitchingProtocols {
					t.Fatalf("upgrade = %d", resp.StatusCode)
				}
				return "", resp.Header.Values("Set-Cookie")
			}
			return readAll(resp), resp.Header.Values("Set-Cookie")
		}
	}
	plain, secure := fmt.Sprintf("http://127.0.0.1:%d", httpPort), fmt.Sprintf("https://127.0.0.1:%d", tlsPort)
	const wantSeen = `a=1;b=2|c="3";d=session_token`
	wantSet := []string{"mine=1; Path=/", "session_token_app=2", "theme=session_token=x"}
	for _, tc := range []struct{ url, host string }{
		{plain, "203.0.113.7"}, {secure, "203.0.113.7"}, {plain, "other.test"}, {plain, "198.51.100.4"}, {secure, "198.51.100.4"},
	} {
		body, got := get(tc.url+"/", tc.host, false)
		if body != wantSeen {
			t.Errorf("%s %s app saw %q, want %q", tc.url, tc.host, body, wantSeen)
		}
		if !slices.Equal(got, wantSet) {
			t.Errorf("%s %s set %q", tc.url, tc.host, got)
		}
	}
	if _, got := get(plain+"/upgrade", "203.0.113.7", true); !slices.Equal(got, []string{"mine=1"}) {
		t.Errorf("upgrade set %q", got)
	}
	body, got := get(secure+"/", "web.test", false)
	if !strings.Contains(body, "session_token=s2") || len(got) != len(sets) {
		t.Errorf("own host was filtered: %q %q", body, got)
	}
}

func TestDefaultRouteMatcherAndCache(t *testing.T) {
	d := &DefaultRoute{Route: ProxyRoute{SourceRanges: []string{"10.0.0.0/8"}}}
	if m := d.rematch(Route{Match: []Matcher{{}}}).Match[0]; m.RemoteIP == nil || !slices.Equal(m.RemoteIP.Ranges, d.Route.SourceRanges) {
		t.Fatalf("matcher = %+v", m)
	}
	store := NewResponseCache(1 << 20)
	m := &cacheModule{Key: "app.test", CatchAll: true, Rules: []trafficpolicy.CacheRule{{Match: trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: "/"}, TTLSeconds: 60}}, store: store}
	for _, host := range []string{"a.test", "b.test", "c.test"} {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
		next := caddyhttp.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error {
			w.Header().Set("Cache-Control", "max-age=60")
			_, err := w.Write([]byte("ok"))
			return err
		})
		if err := m.ServeHTTP(httptest.NewRecorder(), r, next); err != nil {
			t.Fatal(err)
		}
	}
	if hosts := store.Hosts(); !slices.Equal(hosts, []string{"app.test"}) || store.UsedBytes() != 0 || store.Stats("app.test").Bypasses != 3 {
		t.Fatalf("hosts = %v used = %d", hosts, store.UsedBytes())
	}
}
