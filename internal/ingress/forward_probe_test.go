package ingress

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func probeRule(url string, mutate func(*trafficpolicy.Forwarder)) trafficpolicy.Forwarder {
	f := trafficpolicy.Forwarder{
		Match:  trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: "/docs"},
		Action: trafficpolicy.ActionURL, URL: url, StripPrefix: true,
	}
	if mutate != nil {
		mutate(&f)
	}
	return f
}

func probe(t *testing.T, f trafficpolicy.Forwarder, guard trafficpolicy.EgressGuard) ForwardProbeResult {
	t.Helper()
	return ProbeForwarder(context.Background(), ForwardProbe{
		Forwarder: f, Domain: "example.test", Logger: slog.New(slog.DiscardHandler),
		Guard: guard, Resolver: net.DefaultResolver, Timeout: time.Second,
	})
}

var loopbackOK = trafficpolicy.EgressGuard{AllowLoopback: true}

func TestProbeForwarder(t *testing.T) {
	var hits atomic.Int32
	var gotHost, gotPath atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotHost.Store(r.Host)
		gotPath.Store(r.URL.Path)
		switch {
		case strings.HasPrefix(r.URL.Path, "/moved"):
			w.Header().Set("Location", "/moved/next")
			w.WriteHeader(http.StatusMovedPermanently)
		case strings.HasPrefix(r.URL.Path, "/away"):
			w.Header().Set("Location", "https://other.invalid/x")
			w.WriteHeader(http.StatusFound)
		case r.Host == "example.test":
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	hostport := strings.TrimPrefix(srv.URL, "http://")

	t.Run("answers", func(t *testing.T) {
		res := probe(t, probeRule(srv.URL+"/site", nil), loopbackOK)
		if !res.OK || res.Status != http.StatusOK || res.Host != hostport || gotHost.Load() != hostport || gotPath.Load() != "/site/" {
			t.Fatalf("result = %+v host=%v path=%v", res, gotHost.Load(), gotPath.Load())
		}
	})
	t.Run("redirect is rewritten and not followed", func(t *testing.T) {
		before := hits.Load()
		res := probe(t, probeRule(srv.URL+"/moved", nil), loopbackOK)
		if res.Status != http.StatusMovedPermanently || res.Location != "/moved/next" || res.PublicLocation != "/docs/next" {
			t.Fatalf("result = %+v", res)
		}
		if hits.Load() != before+1 {
			t.Fatalf("redirect was followed, hits %d", hits.Load()-before)
		}
	})
	t.Run("redirect off the domain", func(t *testing.T) {
		res := probe(t, probeRule(srv.URL+"/away", nil), loopbackOK)
		if res.PublicLocation != "https://other.invalid/x" || !strings.Contains(res.Message, "leave example.test") {
			t.Fatalf("result = %+v", res)
		}
	})
	t.Run("preserved host that the target does not know", func(t *testing.T) {
		res := probe(t, probeRule(srv.URL, func(f *trafficpolicy.Forwarder) { f.Host = trafficpolicy.HostPreserve }), loopbackOK)
		if res.OK || res.Status != http.StatusNotFound || !strings.Contains(res.Message, "upstream") {
			t.Fatalf("result = %+v", res)
		}
	})
	t.Run("blocked address sends nothing", func(t *testing.T) {
		before := hits.Load()
		res := probe(t, probeRule(srv.URL, nil), trafficpolicy.EgressGuard{})
		if res.OK || res.Status != 0 || res.Message != "Nothing was sent, 127.0.0.1 resolves to an address that is not allowed." || hits.Load() != before {
			t.Fatalf("result = %+v hits=%d", res, hits.Load()-before)
		}
	})
}

type fixedDNS netip.Addr

func (d fixedDNS) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.Addr(d)}, nil
}

func TestProbeForwarder_RefusalKeepsTheAddressInTheLog(t *testing.T) {
	var logged strings.Builder
	res := ProbeForwarder(context.Background(), ForwardProbe{
		Forwarder: probeRule("https://inside.example.org", nil), Domain: "example.test",
		Resolver: fixedDNS(netip.MustParseAddr("10.1.2.3")), Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(&logged, nil)),
	})
	if res.Message != "Nothing was sent, inside.example.org resolves to an address that is not allowed." {
		t.Errorf("message = %q", res.Message)
	}
	if !strings.Contains(logged.String(), "10.1.2.3") {
		t.Errorf("log misses the address: %s", logged.String())
	}
}

func TestProbeMessage_HTTPSUpgrade(t *testing.T) {
	target := trafficpolicy.ResolvedTarget{Scheme: "http", Host: "site.example.org", Port: "80", BasePath: "/repo"}
	rule := probeRule("http://site.example.org/repo", nil)
	secure := target
	secure.Scheme, secure.Port = "https", "443"
	for _, tc := range []struct {
		name, location string
		target         trafficpolicy.ResolvedTarget
		hint           bool
	}{
		{"same host on https", "https://site.example.org/repo/", target, true},
		{"another host", "https://other.example.org/repo/", target, false},
		{"still http", "http://site.example.org/repo/", target, false},
		{"https target", "https://site.example.org/repo/", secure, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := ForwardProbeResult{OK: true, Status: 301, Location: tc.location, PublicLocation: publicLocation(rule, tc.target, tc.location)}
			msg := probeMessage(res, rule, tc.target, "example.test")
			if got := strings.Contains(msg, "use https://site.example.org/repo as the target URL"); got != tc.hint {
				t.Errorf("message = %q, want hint %v", msg, tc.hint)
			}
		})
	}
}

func TestProbeForwarder_Failures(t *testing.T) {
	t.Run("nothing listening", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		_ = l.Close()
		res := probe(t, probeRule("http://"+addr, nil), loopbackOK)
		if res.OK || !strings.Contains(res.Message, "Could not connect") {
			t.Fatalf("result = %+v", res)
		}
	})
	t.Run("untrusted certificate", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.NotFoundHandler())
		defer srv.Close()
		res := probe(t, probeRule(srv.URL, nil), loopbackOK)
		if res.OK || res.Status != 0 || !strings.Contains(res.Message, "certificate") {
			t.Fatalf("result = %+v", res)
		}
	})
}

func TestProbeForwarder_DialGuard(t *testing.T) {
	private := trafficpolicy.EgressGuard{AllowPrivate: true}
	tests := []struct {
		name    string
		guard   trafficpolicy.EgressGuard
		address string
		blocked bool
	}{
		{"cloud metadata", private, "169.254.169.254:80", true},
		{"link local v6", private, "[fe80::1]:443", true},
		{"metadata inside private v6", private, "[fd20:ce::254]:80", true},
		{"mapped metadata", private, "[::ffff:169.254.169.254]:80", true},
		{"loopback without opt in", private, "127.0.0.1:80", true},
		{"not an ip", private, "example.com:80", true},
		{"public", trafficpolicy.EgressGuard{}, "93.184.216.34:443", false},
		{"private with opt in", private, "10.0.0.5:80", false},
		{"loopback with opt in", loopbackOK, "127.0.0.1:80", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := guardedDialer(tc.guard).Control("tcp", tc.address, nil)
			if got := errors.Is(err, trafficpolicy.ErrBlockedTarget); got != tc.blocked {
				t.Errorf("%s: blocked = %v (err %v), want %v", tc.address, got, err, tc.blocked)
			}
		})
	}
}
