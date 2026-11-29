package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/libdns/libdns"
)

func previewDomainFixture(t *testing.T) *lifecycleFixture {
	t.Helper()
	f := newLifecycleFixture(t)
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(string) (string, bool) { return "", false })
	return f
}

func setPreviewSetting(t *testing.T, f *lifecycleFixture, key, jsonValue string) {
	t.Helper()
	if _, err := f.rt.runtimeSettings.Set(context.Background(), key, json.RawMessage(jsonValue), "test"); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

func setIngressDomains(t *testing.T, f *lifecycleFixture, base, primary string) {
	t.Helper()
	ctx := context.Background()
	s, err := f.db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.AppsBaseDomain, s.PrimaryDomain = base, primary
	if err := f.db.UpdateIngressSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
}

// With previews.domain empty the host order is the one in docs/previews.md, unchanged.
func TestPreviewDomainOffKeepsHosts(t *testing.T) {
	cases := []struct {
		name, base, primary, want string
	}{
		{"apps base domain", "apps.example.com", "dash.example.com", "web-pr-7.apps.example.com"},
		{"primary domain", "", "example.com", "pr-7.web.example.com"},
		{"host and port", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := previewDomainFixture(t)
			setIngressDomains(t, f, tc.base, tc.primary)
			if got, _ := f.rt.previewHostFor(context.Background(), "web", 7, "feat/x"); got != tc.want {
				t.Fatalf("host = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPreviewDomainHostOrder(t *testing.T) {
	cases := []struct {
		name, style, base, primary, want string
	}{
		{"preview domain beats base", "pr", "apps.example.com", "dash.example.com", "web-pr-7.preview.example.com"},
		{"preview domain without base", "pr", "", "dash.example.com", "web-pr-7.preview.example.com"},
		{"branch style", "branch", "apps.example.com", "", "web-feat-x.preview.example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := previewDomainFixture(t)
			setIngressDomains(t, f, tc.base, tc.primary)
			setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"preview.example.com"`)
			setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomainNameStyle, `"`+tc.style+`"`)
			if got, _ := f.rt.previewHostFor(context.Background(), "web", 7, "feat/x"); got != tc.want {
				t.Fatalf("host = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPreviewDomainLabelLimit(t *testing.T) {
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"preview.example.com"`)
	long := "a-very-long-application-name-that-goes-on-and-on-and-on-and-on"
	h, _ := f.rt.previewHostFor(context.Background(), long, 123, "")
	label := strings.TrimSuffix(h, ".preview.example.com")
	if len(label) > 63 || !strings.HasSuffix(label, "-pr-123") {
		t.Fatalf("label %q (%d) breaks the 63 character rule or lost the PR number", label, len(label))
	}
}

// The stored host is reused on every push, even after the style setting changes.
func TestPreviewNameStableAcrossPushes(t *testing.T) {
	f := previewDomainFixture(t)
	ctx := context.Background()
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"preview.example.com"`)
	seedPreviewWildcard(f)

	if rec := f.send("opened", 42, "sha1"); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	const host = "web-pr-42.preview.example.com"
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil || p.Domain != host {
		t.Fatalf("preview = %+v err %v, want domain %q", p, err, host)
	}
	if hasRecord(f.dns.recs, "web-pr-42.preview") {
		t.Errorf("per-preview DNS records written under the wildcard: %v", f.dns.recs)
	}

	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomainNameStyle, `"readable"`)
	if rec := f.send("synchronize", 42, "sha2"); rec.Code != http.StatusOK {
		t.Fatalf("push: %d %s", rec.Code, rec.Body.String())
	}
	p, err = f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil || p.Domain != host {
		t.Fatalf("after style change domain = %q (err %v), want %q kept", p.Domain, err, host)
	}

	if rec := f.send("closed", 42, "sha2"); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if _, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42); err == nil {
		t.Error("preview row still present after close")
	}
}

// Another preview's host is never reused: the second preview gets a numbered label.
func TestPreviewDomainNeverShadowsExistingHost(t *testing.T) {
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"preview.example.com"`)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomainReserved, `["web-pr-9"]`)
	got, _ := f.rt.previewHostFor(context.Background(), "web", 9, "")
	if got != "web-pr-9-preview.preview.example.com" {
		t.Fatalf("reserved label host = %q", got)
	}
}

// Closes the gap in the ADR: previewDNS writes nothing for one label under a wildcard base.
func TestPreviewDNSSkippedUnderBaseWildcard(t *testing.T) {
	cases := []struct {
		name     string
		policy   string
		wantSkip bool
	}{
		{"wildcard on", `{"auto_dns":true,"wildcard_for_base_domain":true}`, true},
		{"wildcard off", `{"auto_dns":true,"wildcard_for_base_domain":false}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := previewDomainFixture(t)
			ctx := context.Background()
			if err := f.db.SetDomainAutomationRaw(ctx, tc.policy); err != nil {
				t.Fatal(err)
			}
			res := f.rt.previewDNS(ctx, "web-pr-5", "web-pr-5.apps.example.com")
			if skipped := res.DNS == dnsResultSkipped; skipped != tc.wantSkip {
				t.Fatalf("skipped = %v (%+v), want %v", skipped, res, tc.wantSkip)
			}
			if tc.wantSkip && len(f.dns.recs) != 0 {
				t.Errorf("records written: %v", f.dns.recs)
			}
		})
	}
}

func seedPreviewWildcard(f *lifecycleFixture) {
	f.dns.recs = append(f.dns.recs, libdns.RR{Name: "*.preview", Type: "A", Data: "203.0.113.5", TTL: time.Minute})
}

func TestPreviewDomainDNSSkippedUnderPreviewDomain(t *testing.T) {
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"preview.example.com"`)
	seedPreviewWildcard(f)
	res := f.rt.previewDNS(context.Background(), "web-pr-5", "web-pr-5.preview.example.com")
	if res.DNS != dnsResultSkipped || len(f.dns.recs) != 1 {
		t.Fatalf("res = %+v records = %v, want skipped with only the wildcard", res, f.dns.recs)
	}
}

// Without a confirmed wildcard record nothing covers the host, so the per-preview record is still written.
func TestPreviewDomainDNSWrittenWhenWildcardMissing(t *testing.T) {
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"preview.example.com"`)
	res := f.rt.previewDNS(context.Background(), "web-pr-5", "web-pr-5.preview.example.com")
	if res.DNS == dnsResultSkipped || !hasRecord(f.dns.recs, "web-pr-5.preview") {
		t.Fatalf("res = %+v records = %v, want a per-preview record", res, f.dns.recs)
	}
}
