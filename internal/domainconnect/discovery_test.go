package domainconnect

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProvider struct {
	srv      *httptest.Server
	settings string
	status   int
	hits     atomic.Int32
	lastPath atomic.Value
}

func newFakeProvider(t *testing.T, status int, settings string) *fakeProvider {
	t.Helper()
	p := &fakeProvider{settings: settings, status: status}
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.hits.Add(1)
		p.lastPath.Store(r.URL.Path)
		w.WriteHeader(p.status)
		_, _ = w.Write([]byte(p.settings))
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func newTestDiscoverer(t *testing.T, p *fakeProvider, txt map[string]string) *Discoverer {
	t.Helper()
	d, err := NewDiscoverer(Config{DiscoveryTimeout: 2 * time.Second, CacheTTL: time.Minute, MaxResponseBytes: 4096})
	if err != nil {
		t.Fatal(err)
	}
	d.fetch = testFetcher(t, p.srv, 2*time.Second, 4096)
	d.lookupTXT = func(_ context.Context, name string) ([]string, error) {
		if v, ok := txt[name]; ok {
			return []string{v}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	return d
}

func providerTXT(p *fakeProvider) string { return "example.com" + portOf(p.srv) }

func TestDiscoverySyncAvailable(t *testing.T) {
	p := newFakeProvider(t, 200, `{"providerId":"dns.example.com","providerName":"Example DNS","urlSyncUX":"https://dash.example.com/sync/","urlAPI":"https://api.example.com/dc"}`)
	d := newTestDiscoverer(t, p, map[string]string{"_domainconnect.example.com": providerTXT(p)})
	got, err := d.Discover(context.Background(), "App.Example.com.")
	if err != nil {
		t.Fatal(err)
	}
	want := Discovery{Domain: "app.example.com", Zone: "example.com", Host: "app", ProviderID: "dns.example.com", ProviderName: "Example DNS", URLSyncUX: "https://dash.example.com/sync", URLAPI: "https://api.example.com/dc", SyncAvailable: true}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("got %+v", *got)
	}
	if path, _ := p.lastPath.Load().(string); path != "/v2/example.com/settings" {
		t.Fatalf("settings path %q", path)
	}
	if _, err := d.Discover(context.Background(), "app.example.com"); err != nil || p.hits.Load() != 1 {
		t.Fatalf("cache miss: hits %d err %v", p.hits.Load(), err)
	}
	d.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, err := d.Discover(context.Background(), "app.example.com"); err != nil || p.hits.Load() != 2 {
		t.Fatalf("expired entry reused: hits %d", p.hits.Load())
	}
}

func TestDiscoveryNoSyncUX(t *testing.T) {
	p := newFakeProvider(t, 200, `{"providerId":"dns.example.com","providerName":"Example DNS","urlAsyncUX":"https://dash.example.com/async"}`)
	d := newTestDiscoverer(t, p, map[string]string{"_domainconnect.example.com": providerTXT(p)})
	got, err := d.Discover(context.Background(), "example.com")
	if err != nil || got.SyncAvailable || got.Host != "" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestDiscovery404(t *testing.T) {
	p := newFakeProvider(t, 404, ``)
	d := newTestDiscoverer(t, p, map[string]string{"_domainconnect.example.com": providerTXT(p)})
	if _, err := d.Discover(context.Background(), "example.com"); !errors.Is(err, ErrNotHosted) {
		t.Fatalf("err = %v", err)
	}
}

func TestDiscoveryNoRecord(t *testing.T) {
	p := newFakeProvider(t, 200, `{}`)
	d := newTestDiscoverer(t, p, nil)
	if _, err := d.Discover(context.Background(), "app.example.com"); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("err = %v", err)
	}
	if p.hits.Load() != 0 {
		t.Fatal("provider contacted without a TXT record")
	}
}

func TestDiscoveryRejectsUnsafeSettings(t *testing.T) {
	for name, body := range map[string]string{
		"http sync url":     `{"providerName":"X","urlSyncUX":"http://dash.example.com/s"}`,
		"ip sync url":       `{"providerName":"X","urlSyncUX":"https://10.0.0.1/s"}`,
		"foreign sync host": `{"providerName":"X","urlSyncUX":"https://dash.example.org/s"}`,
		"no provider name":  `{"urlSyncUX":"https://dash.example.com/s"}`,
		"not json":          `<html>`,
	} {
		p := newFakeProvider(t, 200, body)
		d := newTestDiscoverer(t, p, map[string]string{"_domainconnect.example.com": providerTXT(p)})
		if _, err := d.Discover(context.Background(), "example.com"); !errors.Is(err, ErrBadSettings) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestDiscoveryRejectsUnsafeTXT(t *testing.T) {
	p := newFakeProvider(t, 200, `{}`)
	for _, v := range []string{"10.0.0.1", "user@example.com", "example.com?x=1", "exa mple.com", ""} {
		d := newTestDiscoverer(t, p, map[string]string{"_domainconnect.example.com": v})
		if _, err := d.Discover(context.Background(), "example.com"); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
	if p.hits.Load() != 0 {
		t.Fatal("provider contacted")
	}
}

func TestZoneRootWalk(t *testing.T) {
	cases := map[string][]string{
		"example.com":          {"example.com"},
		"a.b.example.com":      {"a.b.example.com", "b.example.com", "example.com"},
		"shop.example.co.uk":   {"shop.example.co.uk", "example.co.uk"},
		"x.user.github.io":     {"x.user.github.io", "user.github.io"},
		"WWW.Example.com.":     {"www.example.com", "example.com"},
		"deep.sub.example.com": {"deep.sub.example.com", "sub.example.com", "example.com"},
	}
	for in, want := range cases {
		got, err := ZoneCandidates(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v err %v", in, got, err)
		}
	}
	for _, in := range []string{"com", "co.uk", "github.io", "10.0.0.1", "localhost", "", "a b.example.com", "-x.example.com", "*.example.com"} {
		if _, err := ZoneCandidates(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}
