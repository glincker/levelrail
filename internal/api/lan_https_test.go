package api

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestLANDomainDNSTarget(t *testing.T) {
	t.Setenv("APP_INGRESS_LAN_DOMAIN", "home.example.com")
	t.Setenv("APP_INGRESS_LAN_ADDRESS", "192.168.1.20")
	rt := &Router{runtimeSettings: runtimesettings.New(nil, os.LookupEnv)}
	ctx := context.Background()
	for _, domain := range []string{"app.home.example.com", "*.home.example.com", "home.example.com"} {
		d, err := rt.desiredDNSRecord(ctx, store.IngressSettings{DNSCNAMETarget: "edge.example.net"}, &dnsTarget{Provider: "route53", Zone: "example.com."}, domain, "")
		if err != nil || d.Type != "A" || d.Value != "192.168.1.20" {
			t.Errorf("%s: got %q %q %v, want the LAN A record", domain, d.Type, d.Value, err)
		}
	}
	if ip, err := rt.lanAddressFor(ctx, "app.example.com"); ip != "" || err != nil {
		t.Errorf("outside the LAN domain: got %q %v", ip, err)
	}
}

func TestLANAddressCheck(t *testing.T) {
	for addr, want := range map[string]bool{"10.0.0.4": true, "172.20.1.1": true, "100.101.2.3": true, "8.8.8.8": false, "127.0.0.1": false, "fd00::1": false, "": false} {
		if got := runtimesettings.IsLANAddress(addr); got != want {
			t.Errorf("IsLANAddress(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestLANDomainSetupAndDisable(t *testing.T) {
	f := previewDomainSetupFixture(t)
	f.rt.runtimeSettings.SetWriteGuard(f.rt.settingWriteGuard)
	body := `{"domain":"home.example.com","address":"192.168.1.20"`
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"domain":"home.example.com","address":"8.8.8.8"}`, 422},
		{body + `}`, 200},
		{body + `,"confirm":true}`, 200},
	} {
		if rec := f.do(t, "POST", "/api/v1/settings/ingress/lan/setup", tc.body); rec.Code != tc.want {
			t.Fatalf("setup %s: status %d, want %d: %s", tc.body, rec.Code, tc.want, rec.Body.String())
		}
	}
	if got := f.rt.lanDomain(context.Background()); got != "home.example.com" {
		t.Fatalf("saved domain = %q", got)
	}
	if rec := f.do(t, "GET", "/api/v1/settings/ingress/lan", ""); rec.Code != 200 {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, "DELETE", "/api/v1/settings/ingress/lan", ""); rec.Code != 200 {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body.String())
	}
	if got := f.rt.lanDomain(context.Background()); got != "" {
		t.Fatalf("domain after disable = %q", got)
	}
}

func TestLANDomainRefusals(t *testing.T) {
	f := previewDomainSetupFixture(t)
	ctx := context.Background()
	f.rt.runtimeSettings.SetWriteGuard(f.rt.settingWriteGuard)
	seedAppWithDomains(t, f.db, "web.apps.example.com", "shop.example.com")
	if err := f.db.UpdateIngressSettings(ctx, store.IngressSettings{PrimaryDomain: "panel.admin.example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rt.runtimeSettings.Set(ctx, runtimesettings.KeyPreviewsDomain, json.RawMessage(`"pr.dev.example.com"`), "test"); err != nil {
		t.Fatal(err)
	}
	for domain, want := range map[string]int{
		"example.com":             400,
		"admin.example.com":       409,
		"panel.admin.example.com": 409,
		"dev.example.com":         409,
		"pr.dev.example.com":      409,
		"apps.example.com":        409,
		"shop.example.com":        409,
		"home.example.com":        200,
	} {
		body := `{"domain":"` + domain + `","address":"192.168.1.20"}`
		if rec := f.do(t, "POST", "/api/v1/settings/ingress/lan/setup", body); rec.Code != want {
			t.Errorf("setup %s: status %d, want %d: %s", domain, rec.Code, want, rec.Body.String())
		}
	}
	const generic = "/api/v1/settings/runtime/" + runtimesettings.KeyIngressLANDomain
	for _, method := range []string{"PUT", "DELETE"} {
		if rec := f.do(t, method, generic, `{"value":"example.com"}`); rec.Code != 400 {
			t.Errorf("%s generic setting: status %d: %s", method, rec.Code, rec.Body.String())
		}
	}
	if got := f.rt.lanDomain(ctx); got != "" {
		t.Errorf("lan domain = %q, want unset", got)
	}
}
