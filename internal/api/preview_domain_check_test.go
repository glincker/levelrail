package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/store"
)

const checkSecret = "SECRET-PROVIDER-TEXT-9f3"

// checkProvider wraps the shared fake with injectable failures and write counters.
type checkProvider struct {
	*fakeZoneProvider
	verifyErr, zonesErr, upsertErr, deleteErr error
	upserts, deletes                          int
}

func (c *checkProvider) VerifyToken(context.Context) error { return c.verifyErr }

func (c *checkProvider) ListZones(ctx context.Context) ([]dnszones.Zone, error) {
	if c.zonesErr != nil {
		return nil, c.zonesErr
	}
	return c.fakeZoneProvider.ListZones(ctx)
}

func (c *checkProvider) UpsertRecordSet(ctx context.Context, z dnszones.Zone, rs dnszones.RecordSet) error {
	c.upserts++
	if c.upsertErr != nil {
		return c.upsertErr
	}
	return c.fakeZoneProvider.UpsertRecordSet(ctx, z, rs)
}

func (c *checkProvider) DeleteRecordSet(ctx context.Context, z dnszones.Zone, k dnszones.Key) error {
	c.deletes++
	if c.deleteErr != nil {
		return c.deleteErr
	}
	return c.fakeZoneProvider.DeleteRecordSet(ctx, z, k)
}

func cfErr(status int) error {
	return &dnszones.CloudflareError{Status: status, Messages: []string{checkSecret}}
}

func runPreviewCheck(t *testing.T, rt *Router, cookie *http.Cookie, domain string) (int, previewDomainCheckResponse, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, previewDomainBase+"/check", `{"domain":"`+domain+`"}`))
	var out previewDomainCheckResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func stepStatuses(res previewDomainCheckResponse) map[string]string {
	m := map[string]string{}
	for _, s := range res.Steps {
		m[s.ID] = s.Status
	}
	return m
}

func TestPreviewDomainCheckSteps(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(p *checkProvider)
		wantOK   bool
		want     map[string]string
		wantNext string
	}{
		{"all ok", func(*checkProvider) {}, true,
			map[string]string{"credential": "ok", "token": "ok", "zones": "ok", "zone": "ok", "dns_edit": "ok"}, ""},
		{"token invalid", func(p *checkProvider) { p.verifyErr = cfErr(401) }, false,
			map[string]string{"credential": "ok", "token": "failed", "zones": "skipped", "zone": "skipped", "dns_edit": "skipped"}, "new token"},
		{"token expired", func(p *checkProvider) { p.verifyErr = dnszones.ErrTokenNotActive }, false,
			map[string]string{"token": "failed", "dns_edit": "skipped"}, "new token"},
		{"zones forbidden", func(p *checkProvider) { p.zonesErr = cfErr(403) }, false,
			map[string]string{"token": "ok", "zones": "failed", "zone": "skipped", "dns_edit": "skipped"}, "Zone:Zone:Read"},
		{"rate limited", func(p *checkProvider) { p.zonesErr = cfErr(429) }, false,
			map[string]string{"zones": "failed"}, "again"},
		{"zones empty", func(p *checkProvider) { p.zones = nil }, false,
			map[string]string{"zones": "ok", "zone": "failed", "dns_edit": "skipped"}, "zone"},
		{"zone not on account", func(p *checkProvider) { p.zones = []dnszones.Zone{{ID: "z9", Name: "other.org"}} }, false,
			map[string]string{"zone": "failed", "dns_edit": "skipped"}, "zones listed"},
		{"probe write forbidden", func(p *checkProvider) { p.upsertErr = cfErr(403) }, false,
			map[string]string{"zone": "ok", "dns_edit": "failed"}, "Zone:DNS:Edit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &checkProvider{fakeZoneProvider: newFakeZoneProvider()}
			tc.mutate(p)
			rt, _, cookie := newDNSZoneTestRouter(t, p.fakeZoneProvider)
			rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
				return map[string]dnszones.Provider{"cloudflare": p}, nil
			}
			code, res, body := runPreviewCheck(t, rt, cookie, "preview.example.com")
			if code != http.StatusOK || res.OK != tc.wantOK {
				t.Fatalf("status %d ok=%v body=%s", code, res.OK, body)
			}
			got := stepStatuses(res)
			for id, st := range tc.want {
				if got[id] != st {
					t.Errorf("step %s = %q, want %q (%s)", id, got[id], st, body)
				}
			}
			if tc.wantNext != "" && !strings.Contains(body, tc.wantNext) {
				t.Errorf("body lacks next action %q: %s", tc.wantNext, body)
			}
			if strings.Contains(body, checkSecret) {
				t.Errorf("provider text leaked: %s", body)
			}
			if len(p.sets["z1"]) != 2 {
				t.Errorf("zone records changed: %v", p.sets["z1"])
			}
		})
	}
}

func TestPreviewDomainCheckNoCredential(t *testing.T) {
	rt, _, cookie := newDNSZoneTestRouter(t, nil)
	code, res, _ := runPreviewCheck(t, rt, cookie, "preview.example.com")
	st := stepStatuses(res)
	if code != http.StatusOK || res.OK || st["credential"] != "failed" || st["dns_edit"] != "skipped" {
		t.Fatalf("status %d res %+v", code, res)
	}
}

func TestPreviewDomainCheckProbeCleanupFailureReportsLeftover(t *testing.T) {
	p := &checkProvider{fakeZoneProvider: newFakeZoneProvider(), deleteErr: cfErr(500)}
	rt, _, cookie := newDNSZoneTestRouter(t, p.fakeZoneProvider)
	rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
		return map[string]dnszones.Provider{"cloudflare": p}, nil
	}
	_, res, body := runPreviewCheck(t, rt, cookie, "preview.example.com")
	if !res.OK || res.LeftoverProbe != "_levelrail-probe.preview.example.com" || len(res.Warnings) != 1 {
		t.Fatalf("res %+v body %s", res, body)
	}
	if strings.Contains(body, checkSecret) {
		t.Fatalf("provider text leaked: %s", body)
	}
}

func TestPreviewDomainCheckFailedWriteStillAttemptsDelete(t *testing.T) {
	p := &checkProvider{fakeZoneProvider: newFakeZoneProvider(), upsertErr: cfErr(403)}
	rt, _, cookie := newDNSZoneTestRouter(t, p.fakeZoneProvider)
	rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
		return map[string]dnszones.Provider{"cloudflare": p}, nil
	}
	runPreviewCheck(t, rt, cookie, "preview.example.com")
	if p.deletes != 1 {
		t.Fatalf("deletes = %d, want 1", p.deletes)
	}
}

func TestPreviewDomainCheckNeverTouchesExistingProbeName(t *testing.T) {
	p := &checkProvider{fakeZoneProvider: newFakeZoneProvider()}
	existing := dnszones.RecordSet{Name: "_levelrail-probe.preview", Type: "TXT", TTL: 300, Values: []string{"user-owned"}}
	p.sets["z1"] = append(p.sets["z1"], existing)
	rt, _, cookie := newDNSZoneTestRouter(t, p.fakeZoneProvider)
	rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
		return map[string]dnszones.Provider{"cloudflare": p}, nil
	}
	_, res, _ := runPreviewCheck(t, rt, cookie, "preview.example.com")
	if res.OK || stepStatuses(res)["dns_edit"] != "failed" {
		t.Fatalf("res %+v", res)
	}
	if p.upserts != 0 || p.deletes != 0 || !slices.ContainsFunc(p.sets["z1"], func(e dnszones.RecordSet) bool { return e.Key() == existing.Key() && e.Values[0] == "user-owned" }) {
		t.Fatalf("existing record touched: upserts=%d deletes=%d sets=%v", p.upserts, p.deletes, p.sets["z1"])
	}
}

func TestPreviewDomainCheckAuditsProbeWriteAndDelete(t *testing.T) {
	p := &checkProvider{fakeZoneProvider: newFakeZoneProvider()}
	rt, db, cookie := newDNSZoneTestRouter(t, p.fakeZoneProvider)
	rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
		return map[string]dnszones.Provider{"cloudflare": p}, nil
	}
	if _, res, body := runPreviewCheck(t, rt, cookie, "preview.example.com"); !res.OK {
		t.Fatalf("body %s", body)
	}
	entries, err := db.ListAuditEntries(context.Background(), 100, nil, storeAuditFilter())
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range entries {
		actions = append(actions, e.Action)
	}
	if !slices.Contains(actions, auditDNSRecordCreate) || !slices.Contains(actions, auditDNSRecordDelete) {
		t.Fatalf("audit actions = %v", actions)
	}
}

func TestPreviewDomainCheckRootOnly(t *testing.T) {
	p := &checkProvider{fakeZoneProvider: newFakeZoneProvider()}
	rt, db, _ := newDNSZoneTestRouter(t, p.fakeZoneProvider)
	rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
		return map[string]dnszones.Provider{"cloudflare": p}, nil
	}
	u := storeUserWithAbilitiesForTest(t, db, "writer@example.com", []string{AbilityRead, AbilityWrite})
	code, _, _ := runPreviewCheck(t, rt, sessionCookieForTest(t, rt, u.ID), "preview.example.com")
	if code != http.StatusForbidden || p.upserts != 0 {
		t.Fatalf("status %d upserts %d", code, p.upserts)
	}
}

func TestPreviewDomainCheckRejectsBadDomain(t *testing.T) {
	rt, _, cookie := newDNSZoneTestRouter(t, nil)
	if code, _, _ := runPreviewCheck(t, rt, cookie, "not a host"); code != http.StatusBadRequest {
		t.Fatalf("status %d", code)
	}
}

func storeAuditFilter() store.AuditEntryFilter { return store.AuditEntryFilter{} }
