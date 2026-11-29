package domainconnect

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// testFetcher maps every name to the loopback test server and trusts its certificate.
func testFetcher(t *testing.T, srv *httptest.Server, timeout time.Duration, maxBytes int64) *Fetcher {
	t.Helper()
	f, err := NewFetcher(timeout, maxBytes)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	f.tlsConfig = &tls.Config{RootCAs: pool}
	f.allowLoopback = true
	f.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	return f
}

func portOf(srv *httptest.Server) string {
	return srv.Listener.Addr().String()[strings.LastIndex(srv.Listener.Addr().String(), ":"):]
}

func TestGuardedClientRefusesPrivate(t *testing.T) {
	for _, ip := range []string{"10.1.2.3", "172.16.0.1", "192.168.1.1", "127.0.0.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fd00::1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "224.0.0.1"} {
		f, _ := NewFetcher(time.Second, 1024)
		f.lookup = func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr(ip)}, nil }
		if _, _, err := f.Get(context.Background(), "https://example.com/x"); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s: err = %v", ip, err)
		}
	}
	f, _ := NewFetcher(time.Second, 1024)
	for _, u := range []string{"http://example.com/", "https://10.0.0.1/", "https://[::1]/", "https://u:p@example.com/", "ftp://example.com/", "https:///x"} {
		if _, _, err := f.Get(context.Background(), u); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

func TestGuardedClientRefusesRedirect(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://internal.example.com/secret", http.StatusFound)
	}))
	defer srv.Close()
	f := testFetcher(t, srv, 2*time.Second, 1024)
	if _, _, err := f.Get(context.Background(), "https://example.com"+portOf(srv)+"/"); !errors.Is(err, ErrRedirect) {
		t.Fatalf("err = %v", err)
	}
}

func TestGuardedClientRebinding(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
	defer srv.Close()
	f := testFetcher(t, srv, 2*time.Second, 1024)
	var calls atomic.Int32
	f.lookup = func(context.Context, string) ([]netip.Addr, error) {
		if calls.Add(1) == 1 {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
	}
	if _, _, err := f.Get(context.Background(), "https://example.com"+portOf(srv)+"/"); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("request reached the server")
	}
}

func TestGuardedClientCapsBody(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", 200)))
	}))
	defer srv.Close()
	u := "https://example.com" + portOf(srv) + "/"
	if _, _, err := testFetcher(t, srv, 2*time.Second, 100).Get(context.Background(), u); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	body, status, err := testFetcher(t, srv, 2*time.Second, 200).Get(context.Background(), u)
	if err != nil || status != 200 || len(body) != 200 {
		t.Fatalf("body %d status %d err %v", len(body), status, err)
	}
}

func TestGuardedClientSlowBody(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		for i := 0; i < 20; i++ {
			_, _ = w.Write([]byte("x"))
			fl.Flush()
			select {
			case <-time.After(100 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
	}))
	defer srv.Close()
	start := time.Now()
	if _, _, err := testFetcher(t, srv, 300*time.Millisecond, 1024).Get(context.Background(), "https://example.com"+portOf(srv)+"/"); err == nil {
		t.Fatal("slow body accepted")
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatal("timeout not enforced")
	}
}

func TestNewFetcherNeedsLimits(t *testing.T) {
	if _, err := NewFetcher(0, 10); err == nil {
		t.Error("zero timeout accepted")
	}
	if _, err := NewFetcher(time.Second, 0); err == nil {
		t.Error("zero cap accepted")
	}
}
