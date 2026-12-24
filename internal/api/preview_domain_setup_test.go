package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/libdns/libdns"
)

const previewDomainBase = "/api/v1/settings/previews/domain"

func previewDomainSetupFixture(t *testing.T, recs ...libdns.Record) *goLiveFixture {
	t.Helper()
	f := newGoLiveFixture(t, "203.0.113.5", recs...)
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(string) (string, bool) { return "", false })
	return f
}

func previewAuditActions(t *testing.T, f *goLiveFixture) []string {
	t.Helper()
	entries, err := f.db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Action != "" {
			out = append(out, e.Action)
		}
	}
	return out
}

func hasAction(actions []string, want string) bool {
	for _, a := range actions {
		if a == want {
			return true
		}
	}
	return false
}

func TestPreviewDomainSetupValidation(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		setup   func(t *testing.T, f *goLiveFixture)
		want    int
		wantMsg string
	}{
		{"bad syntax", `{"domain":"not a host"}`, nil, http.StatusBadRequest, "domain"},
		{"single label", `{"domain":"localhost"}`, nil, http.StatusBadRequest, "two labels"},
		{"empty", `{}`, nil, http.StatusBadRequest, "hostname"},
		{"zone not found", `{"domain":"preview.other.org"}`, nil, http.StatusUnprocessableEntity, "zone"},
		{"existing app host", `{"domain":"app.example.com"}`, func(t *testing.T, f *goLiveFixture) {
			seedAppWithDomains(t, f.db)
			f.patchDomains(t, `{"add":["app.example.com"]}`)
		}, http.StatusConflict, "app web"},
		{"primary domain", `{"domain":"dash.example.com"}`, func(t *testing.T, f *goLiveFixture) {
			setIngressDomainsGoLive(t, f, "")
		}, http.StatusBadRequest, "dedicated"},
		{"parent of primary", `{"domain":"example.com"}`, func(t *testing.T, f *goLiveFixture) {
			setIngressDomainsGoLive(t, f, "")
		}, http.StatusBadRequest, "dedicated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := previewDomainSetupFixture(t)
			if tc.setup != nil {
				tc.setup(t, f)
			}
			rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", tc.body)
			if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.wantMsg) {
				t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
			}
			if len(f.mgr.recs) != 0 {
				t.Fatalf("records written on a refused request: %v", f.mgr.recs)
			}
		})
	}
}

func setIngressDomainsGoLive(t *testing.T, f *goLiveFixture, base string) {
	t.Helper()
	ctx := context.Background()
	s, err := f.db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.AppsBaseDomain, s.PrimaryDomain = base, "dash.example.com"
	if err := f.db.UpdateIngressSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewDomainSetupDryRunAndConfirm(t *testing.T) {
	foreign := libdns.RR{Name: "*.preview", Type: "A", Data: "198.51.100.9", TTL: time.Minute}
	cases := []struct {
		name        string
		existing    []libdns.Record
		body        string
		wantStatus  int
		wantDNS     string
		wantEnabled bool
		wantData    string
		wantRecs    int
	}{
		{"dry run changes nothing", nil, `{"domain":"preview.example.com"}`, http.StatusOK, dnsResultPreview, false, "", 0},
		{"confirm creates and enables", nil, `{"domain":"preview.example.com","confirm":true}`, http.StatusOK, "created", true, "203.0.113.5", 1},
		{"conflict without replace", []libdns.Record{foreign}, `{"domain":"preview.example.com","confirm":true}`, http.StatusConflict, "conflict", false, "198.51.100.9", 1},
		{"replace opt in", []libdns.Record{foreign}, `{"domain":"preview.example.com","confirm":true,"replace":true}`, http.StatusOK, "updated", true, "203.0.113.5", 1},
		{"replace dry run keeps foreign", []libdns.Record{foreign}, `{"domain":"preview.example.com","replace":true}`, http.StatusOK, dnsResultPreview, false, "198.51.100.9", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := previewDomainSetupFixture(t, tc.existing...)
			rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", tc.body)
			var out previewDomainSetupResponse
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			if rec.Code != tc.wantStatus || out.DNS.DNS != tc.wantDNS || out.Enabled != tc.wantEnabled || out.DNS.Domain != "*.preview.example.com" {
				t.Fatalf("status=%d out=%+v", rec.Code, out)
			}
			if len(f.mgr.recs) != tc.wantRecs || (tc.wantData != "" && f.mgr.recs[0].RR().Data != tc.wantData) {
				t.Fatalf("records = %+v", f.mgr.recs)
			}
			if got := f.rt.previewDomainSetting(context.Background()); (got != "") != tc.wantEnabled {
				t.Fatalf("setting = %q, enabled want %v", got, tc.wantEnabled)
			}
			if got := hasAction(previewAuditActions(t, f), auditPreviewDomainEnable); got != tc.wantEnabled {
				t.Fatalf("enable audit = %v, want %v", got, tc.wantEnabled)
			}
			if strings.Contains(strings.ToLower(rec.Body.String()), "token") {
				t.Fatalf("response mentions a token: %s", rec.Body.String())
			}
		})
	}
}

func TestPreviewDomainDisableRemovesOwnRecordsOnly(t *testing.T) {
	other := libdns.RR{Name: "www", Type: "A", Data: "198.51.100.1", TTL: time.Minute}
	f := previewDomainSetupFixture(t, other)
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body.String())
	}
	if len(f.mgr.recs) != 2 {
		t.Fatalf("records after setup = %v", f.mgr.recs)
	}
	rec := f.do(t, http.MethodDelete, previewDomainBase, "")
	var out previewDomainDisableResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusOK || !out.Disabled || len(out.Removed) != 1 {
		t.Fatalf("disable = %d %+v", rec.Code, out)
	}
	if len(f.mgr.recs) != 1 || f.mgr.recs[0].RR().Name != "www" {
		t.Fatalf("records after disable = %v", f.mgr.recs)
	}
	if got := f.rt.previewDomainSetting(context.Background()); got != "" {
		t.Fatalf("setting after disable = %q", got)
	}
	actions := previewAuditActions(t, f)
	if !hasAction(actions, auditPreviewDomainEnable) || !hasAction(actions, auditPreviewDomainDisable) || !hasAction(actions, store.AuditActionDNSRecordDeleted) {
		t.Fatalf("audit actions = %v", actions)
	}
}

func TestPreviewDomainDisableLeavesChangedAndUntrackedRecords(t *testing.T) {
	f := previewDomainSetupFixture(t)
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d", rec.Code)
	}
	// Someone repointed the wildcard after Levelrail wrote it.
	f.mgr.recs = []libdns.Record{libdns.RR{Name: "*.preview", Type: "A", Data: "198.51.100.77", TTL: time.Minute}}
	f.do(t, http.MethodDelete, previewDomainBase, "")
	if len(f.mgr.recs) != 1 {
		t.Fatalf("a changed record was removed: %v", f.mgr.recs)
	}
	// With nothing configured, disable is a no-op that deletes nothing.
	rec := f.do(t, http.MethodDelete, previewDomainBase, "")
	var out previewDomainDisableResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusOK || out.Disabled || len(f.mgr.recs) != 1 {
		t.Fatalf("second disable = %d %+v records=%v", rec.Code, out, f.mgr.recs)
	}
}

func TestPreviewDomainStatus(t *testing.T) {
	f := previewDomainSetupFixture(t)
	clock := time.Now()
	f.rt.pdState.now = func() time.Time { return clock }
	get := func() previewDomainStatusResponse {
		clock = clock.Add(11 * time.Minute) // past the cached provider answer
		rec := f.do(t, http.MethodGet, previewDomainBase+"/status", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
		}
		var out previewDomainStatusResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if off := get(); off.Enabled || off.Certificate != "not_applicable" || len(off.NextActions) == 0 || len(f.mgr.recs) != 0 {
		t.Fatalf("off status = %+v", off)
	}
	f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`)
	on := get()
	if !on.Enabled || !on.ZoneFound || !on.WildcardRecord || on.RecordValue != "203.0.113.5" || on.PrivateTarget {
		t.Fatalf("on status = %+v", on)
	}
	f.mgr.recs = []libdns.Record{libdns.RR{Name: "*.preview", Type: "A", Data: "10.0.0.5", TTL: time.Minute}}
	if priv := get(); !priv.PrivateTarget || priv.PrivateIPMode != "warn" || len(priv.NextActions) == 0 {
		t.Fatalf("private status = %+v", priv)
	}
	f.mgr.recs = nil
	if gone := get(); gone.WildcardRecord || len(gone.NextSteps) == 0 || gone.NextSteps[0].ID != pvStepWildcard {
		t.Fatalf("missing record status = %+v", gone)
	}
}

func TestPreviewDomainCertStateReportsACMEFailure(t *testing.T) {
	rt := &Router{}
	const wildcard = "*.acmefail.example.com"
	ingress.DefaultACMEFailures().Record(ingress.ACMEFailure{Identifier: wildcard, Error: "rate limited"})
	t.Cleanup(func() { ingress.DefaultACMEFailures().Clear(wildcard) })
	if got := rt.previewDomainCertState(context.Background(), "acmefail.example.com"); got != "failing" {
		t.Fatalf("state = %q, want failing", got)
	}
}

func TestPreviewDomainSetupNeedsRoot(t *testing.T) {
	f := previewDomainSetupFixture(t)
	assertProviderRoutesForbiddenForAbilities(t, f.rt, f.db, "pd-tok", "pd-secret-token", []string{AbilityRead, AbilityWrite}, []providerRouteCase{
		{http.MethodPost, previewDomainBase + "/setup", `{"domain":"preview.example.com","confirm":true}`},
		{http.MethodDelete, previewDomainBase, ""},
	})
	if len(f.mgr.recs) != 0 || f.rt.previewDomainSetting(context.Background()) != "" {
		t.Fatalf("a denied caller changed state: %v", f.mgr.recs)
	}
}
