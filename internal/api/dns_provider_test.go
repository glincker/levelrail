package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestDNSProviderSetAndResolutionTest(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPublicHost("203.0.113.5"))
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	if rec := do(http.MethodPut, "/api/v1/settings/dns-provider", `{"provider":"custom","custom_base_domain":"co.uk"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("public suffix accepted: %d", rec.Code)
	}
	if rec := do(http.MethodPut, "/api/v1/settings/dns-provider", `{"provider":"nip.io"}`); rec.Code != http.StatusOK {
		t.Fatalf("set default: %d %s", rec.Code, rec.Body.String())
	}
	if host, ok := rt.autoHost(t.Context(), "web"); !ok || host != "web.203-0-113-5.nip.io" {
		t.Fatalf("auto host = %q ok=%v", host, ok)
	}

	orig := dnsLookupHost
	t.Cleanup(func() { dnsLookupHost = orig })
	cases := []struct {
		name   string
		lookup func(context.Context, string) ([]string, error)
		want   string
	}{
		{"ok", func(context.Context, string) ([]string, error) { return []string{"203.0.113.5"}, nil }, dnsTestOK},
		{"wrong ip", func(context.Context, string) ([]string, error) { return []string{"198.51.100.9"}, nil }, dnsTestWrongIP},
		{"proxied", func(context.Context, string) ([]string, error) { return []string{"104.16.0.1"}, nil }, dnsTestProxied},
		{"not resolving", func(context.Context, string) ([]string, error) { return nil, errors.New("nxdomain") }, dnsTestNotResolving},
	}
	for _, tc := range cases {
		dnsLookupHost = tc.lookup
		rec := do(http.MethodPost, "/api/v1/settings/dns-provider/test", `{}`)
		var res dnsProviderTestResult
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Status != tc.want {
			t.Fatalf("%s: status %q (%v), want %q", tc.name, res.Status, err, tc.want)
		}
		if tc.want == dnsTestProxied {
			if res.Tunnel == nil || res.Tunnel.OriginServerName != res.Hostname || len(res.Fixes) != 0 {
				t.Errorf("proxied: %+v", res)
			}
		} else if tc.want != dnsTestOK && len(res.Fixes) == 0 {
			t.Errorf("%s: no fixes offered", tc.name)
		}
		if res.DigCommand == "" {
			t.Errorf("%s: no dig command", tc.name)
		}
	}
}

// Automatic names follow the saved, then the detected address, and never flap or turn private.
func TestAutoHostAddresses(t *testing.T) {
	const startup, detectedIP, saved = "203.0.113.5", "198.51.100.7", "192.0.2.10"
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPublicHost(startup), WithPublicHostSource("detected"))
	var detected []string
	rt.detectPublicIPs = func(context.Context) []string { return detected }
	step := func(name string, o store.ServerAddressOverride, ips []string, live string, previous ...string) {
		t.Helper()
		detected = ips
		rt.domainChecks = newDomainCheckCache()
		rt.autoDNS01.ipAt = time.Time{}
		if err := db.SetServerAddressOverride(t.Context(), o); err != nil {
			t.Fatal(err)
		}
		got, prev := rt.AutoHostAddresses(t.Context())
		if got != live || !slices.Equal(prev, previous) {
			t.Errorf("%s: got %s %v, want %s %v", name, got, prev, live, previous)
		}
		want, _ := ingress.FallbackDomain(live, "web")
		if host, _ := rt.autoHost(t.Context(), "web"); host != want {
			t.Errorf("%s: API shows %s, want %s", name, host, want)
		}
	}
	none := store.ServerAddressOverride{}
	step("no answer yet", none, nil, startup)
	step("address changed", none, []string{detectedIP}, detectedIP, startup)
	step("lookup failed", none, nil, detectedIP, startup)
	step("saved address", store.ServerAddressOverride{IPv4: saved}, []string{detectedIP}, saved, startup, detectedIP)
	step("private saved address", store.ServerAddressOverride{IPv4: "192.168.1.5"}, []string{detectedIP}, detectedIP, startup, saved)
	step("loopback saved address", store.ServerAddressOverride{IPv4: "127.0.0.1"}, []string{detectedIP}, detectedIP, startup, saved)
	step("only IPv6 saved", store.ServerAddressOverride{IPv6: "2001:db8::1"}, []string{detectedIP}, detectedIP, startup, saved)

	env := NewRouter(discardLogger(), testBrand(), db, WithPublicHost(startup), WithPublicHostSource("env"))
	if live, prev := env.AutoHostAddresses(t.Context()); live != startup || len(prev) != 0 {
		t.Errorf("without a usable saved address the configured host stays, got %s %v", live, prev)
	}
	if err := db.SetServerAddressOverride(t.Context(), store.ServerAddressOverride{IPv4: saved}); err != nil {
		t.Fatal(err)
	}
	if live, prev := env.AutoHostAddresses(t.Context()); live != saved || !slices.Contains(prev, startup) {
		t.Errorf("a saved address must replace the configured host and keep its names routed, got %s %v", live, prev)
	}
}

// Earlier addresses are saved, so after a restart old URLs stay routed and their names stay claimed.
func TestAutoHostHistorySurvivesRestart(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	for _, svc := range []store.DesiredService{
		{Name: "web", Image: "img:v1", Port: 80},
		{Name: "api", Image: "img:v1", Port: 80},
		{Name: "owner", Image: "img:v1", Port: 80, Domains: []string{"api.198-51-100-7.sslip.io"}},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	boot := func(startup, detected string) *Router {
		rt := NewRouter(discardLogger(), testBrand(), db, WithPublicHost(startup), WithPublicHostSource("detected"), WithFixit(db))
		rt.detectPublicIPs = func(context.Context) []string { return []string{detected} }
		return rt
	}
	boot("203.0.113.5", "198.51.100.7").AutoHostAddresses(ctx)

	rt := boot("192.0.2.10", "192.0.2.10")
	const old = "web.198-51-100-7.sslip.io"
	if got := rt.standaloneDomainOwner(ctx, old, nil); got == "" {
		t.Error("an earlier automatic name must stay claimed for standalone domains")
	}
	claims, err := rt.routeClaims(ctx)
	if err != nil || !slices.ContainsFunc(claims, func(c hostClaim) bool { return c.domain == old && c.app == "web" }) {
		t.Errorf("an earlier automatic name must stay claimed for the status page, err %v", err)
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := owners["api.198-51-100-7.sslip.io"]; !slices.Equal(got, []string{"owner"}) {
		t.Errorf("a chosen domain has owners %v, want only owner", got)
	}
	live, prev := rt.AutoHostAddresses(ctx)
	if live != "192.0.2.10" || !slices.Equal(prev, []string{"198.51.100.7"}) {
		t.Errorf("after a restart: got %s %v", live, prev)
	}
	for _, ip := range []string{"192.0.2.11", "192.0.2.12", "192.0.2.13", "192.0.2.14", "192.0.2.15", "192.0.2.16", "192.0.2.17"} {
		boot(ip, ip).AutoHostAddresses(ctx)
	}
	if _, prev = boot("192.0.2.17", "192.0.2.17").AutoHostAddresses(ctx); len(prev) != maxAutoHostHistory-1 {
		t.Errorf("the list must stay bounded, got %v", prev)
	}
}

// Records and checks follow the live address, not the one found at startup.
func TestDNSTargetFollowsLiveAddress(t *testing.T) {
	const startup, now = "203.0.113.5", "198.51.100.7"
	rt := NewRouter(discardLogger(), testBrand(), openTestDB(t), WithPublicHost(startup), WithPublicHostSource("detected"))
	rt.detectPublicIPs = func(context.Context) []string { return []string{now} }
	rt.AutoHostAddresses(t.Context())
	typ, val, err := rt.serverDNSTarget(t.Context(), store.IngressSettings{})
	if err != nil || typ != "A" || val != now {
		t.Errorf("target = %s %s %v, want A %s", typ, val, err, now)
	}
	if got := rt.advertisedPublicHost(t.Context()); got != now {
		t.Errorf("expected host = %s, want %s", got, now)
	}
}
