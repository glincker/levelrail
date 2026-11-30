package k8sconn

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func serverCreds(srv *httptest.Server) Credentials {
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	return Credentials{Server: srv.URL, CA: ca, Token: "tok"}
}

func TestClientGuardAndRedirect(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, "https://169.254.169.254/", http.StatusFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	to := 5 * time.Second

	// Loopback refused unless allowed.
	if _, err := NewClient(ctx, Config{Creds: serverCreds(srv), Timeout: to}); err == nil {
		t.Fatal("loopback accepted without AllowLoopback")
	}
	// Metadata refused even with private and loopback allowed.
	allow := trafficpolicy.EgressGuard{AllowPrivate: true, AllowLoopback: true}
	meta := Credentials{Server: "https://169.254.169.254", Token: "t"}
	if _, err := NewClient(ctx, Config{Creds: meta, Guard: allow, Timeout: to}); err == nil {
		t.Fatal("metadata address accepted")
	}
	// Plain http refused.
	if _, err := NewClient(ctx, Config{Creds: Credentials{Server: "http://10.0.0.1"}, Guard: allow}); err == nil {
		t.Fatal("http accepted")
	}

	c, err := NewClient(ctx, Config{Creds: serverCreds(srv), Guard: allow, Timeout: to})
	if err != nil {
		t.Fatal(err)
	}
	body, err := c.Do(ctx, "GET", "/version", nil)
	if err != nil || !strings.Contains(string(body), "ok") {
		t.Fatalf("get: %s %v", body, err)
	}
	before := hits.Load()
	_, err = c.Do(ctx, "GET", "/redir", nil)
	var se *StatusError
	ok := errors.As(err, &se)
	if !ok || se.Code != http.StatusFound {
		t.Fatalf("redirect not surfaced as status: %v", err)
	}
	if hits.Load() != before+1 {
		t.Error("redirect was followed")
	}
}

func TestParseServerRejectsUserinfoQueryFragment(t *testing.T) {
	for _, raw := range []string{"https://u:p@h:6443", "https://h:6443?x=1", "https://h:6443#f", "http://h", "https://h?"} {
		if _, err := ParseServer(raw); err == nil {
			t.Errorf("ParseServer(%q) accepted", raw)
		} else if strings.Contains(err.Error(), "u:p") {
			t.Errorf("error echoes credentials: %v", err)
		}
	}
	if u, err := ParseServer("https://h:6443/prefix/"); err != nil || u.Path != "/prefix/" {
		t.Fatalf("base path refused: %v", err)
	}
}

func TestClientKeepsBasePathAndHonoursServerName(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prefix/version" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	guard := trafficpolicy.EgressGuard{AllowLoopback: true}
	mk := func(serverName string) *Client {
		creds := serverCreds(srv)
		creds.Server += "/prefix"
		creds.ServerName = serverName
		c, err := NewClient(context.Background(), Config{Creds: creds, Guard: guard, Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	// The httptest certificate covers example.com, so a matching override verifies.
	if _, err := mk("example.com").Do(context.Background(), "GET", "/version", nil); err != nil {
		t.Fatalf("matching tls-server-name failed: %v", err)
	}
	if _, err := mk("wrong.invalid").Do(context.Background(), "GET", "/version", nil); err == nil || !strings.Contains(err.Error(), "tls verification failed") {
		t.Fatalf("mismatched tls-server-name = %v, want tls failure", err)
	}
}

type fakeResolver map[string][]netip.Addr

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	return f[host], nil
}

func TestGuardForOnlyLocalOrSettingOpensPrivate(t *testing.T) {
	if g := GuardFor(false, false); g.AllowLoopback || g.AllowPrivate {
		t.Fatal("remote row without the setting must refuse loopback and private")
	}
	for _, g := range []trafficpolicy.EgressGuard{GuardFor(true, false), GuardFor(false, true)} {
		if !g.AllowLoopback || !g.AllowPrivate {
			t.Fatal("local row or the setting must allow loopback and private")
		}
	}
}

func TestRemoteRowNeverReachesLoopbackOrPrivate(t *testing.T) {
	ctx := context.Background()
	res := fakeResolver{
		"api.example.test":   {netip.MustParseAddr("127.0.0.1")},
		"mixed.example.test": {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("10.0.0.5")},
	}
	remote := GuardFor(false, false)
	for _, server := range []string{"https://127.0.0.1:6443", "https://[::1]:6443", "https://10.1.2.3:6443", "https://192.168.1.9", "https://api.example.test", "https://mixed.example.test"} {
		_, err := NewClient(ctx, Config{Creds: Credentials{Server: server, Token: "t"}, Guard: remote, Resolver: res})
		if !errors.Is(err, trafficpolicy.ErrBlockedTarget) {
			t.Fatalf("%s: remote row not refused: %v", server, err)
		}
	}
	// Even a local row never reaches metadata or link-local addresses.
	local := GuardFor(true, false)
	if _, err := NewClient(ctx, Config{Creds: Credentials{Server: "https://169.254.169.254", Token: "t"}, Guard: local}); err == nil {
		t.Fatal("local row reached metadata")
	}
}

func TestLocalRowRedirectIsNotFollowed(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "https://10.9.9.9/", http.StatusFound)
	}))
	defer srv.Close()
	c, err := NewClient(context.Background(), Config{Creds: serverCreds(srv), Guard: GuardFor(true, false), Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Do(context.Background(), "GET", "/x", nil)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusFound || hits.Load() != 1 {
		t.Fatalf("redirect followed or not surfaced: %v hits=%d", err, hits.Load())
	}
}
