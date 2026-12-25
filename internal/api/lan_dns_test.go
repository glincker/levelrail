package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/landns"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestLANDNSRequests(t *testing.T) {
	var rows []map[string]string
	dns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/add") {
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			rows = append(rows, in)
			return
		}
		_ = json.NewEncoder(w).Encode(append([]map[string]string{}, rows...))
	}))
	defer dns.Close()
	f := previewDomainSetupFixture(t)
	sec := &fakeSecretSetter{}
	f.rt.secrets, f.rt.fixit.store = sec, f.db
	seedAppWithDomains(t, f.db, "web.home.arpa")
	set := func(key, value string) {
		t.Helper()
		if _, err := f.rt.runtimeSettings.Set(t.Context(), key, json.RawMessage(value), "test"); err != nil {
			t.Fatal(err)
		}
	}
	post := func(extra string) (int, landns.Result, string) {
		t.Helper()
		rec := f.do(t, "POST", lanDNSPath+"/connect", `{"kind":"adguard","url":"`+dns.URL+`","username":"a","credential":"fake-credential","zone":"home.arpa","address":"192.168.1.20"`+extra+`}`)
		var out landns.Result
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out, rec.Body.String()
	}
	f.rt.attachPrivateNetworkSource()
	if code, _, body := post(""); code != 422 || !strings.Contains(body, errCodePrivateNetwork) {
		t.Fatalf("private address without the setting: %d %s", code, body)
	}
	set(runtimesettings.KeyLANDNSAllowPrivate, "true")
	code, plan, body := post("")
	if code != 200 || !plan.DryRun || len(plan.Plan.Add) != 1 || len(plan.Plan.Pending) != 1 || len(rows) != 0 {
		t.Fatalf("preview: %d %s", code, body)
	}
	if code, _, body = post(`,"confirm":true`); code != 409 || !strings.Contains(body, errCodePlanChanged) || len(rows) != 0 {
		t.Fatalf("confirm without the plan hash: %d %s", code, body)
	}
	if code, _, body = post(`,"confirm":true,"plan_hash":"` + plan.Plan.Hash + `"`); code != 200 || len(rows) != 1 {
		t.Fatalf("confirm: %d %s", code, body)
	}
	if e := lanDNSAudit(t, f, auditLANDNSConnect); e.StatusCode != 200 || !strings.Contains(e.Detail, `"added":"web.home.arpa"`) || !strings.Contains(e.Detail, `"approved":"web.home.arpa"`) {
		t.Errorf("audit: %+v", e)
	}
	if rec := f.do(t, "GET", lanDNSPath, ""); rec.Code != 200 || strings.Contains(rec.Body.String(), "fake-credential") || !strings.Contains(rec.Body.String(), "web.home.arpa") {
		t.Errorf("status: %d %s", rec.Code, rec.Body.String())
	}
	if !f.rt.lanDNSCovers(t.Context(), "apps.home.arpa") || f.rt.lanDNSCovers(t.Context(), "nothome.arpa") {
		t.Error("covers")
	}
	sec.resolveValues = map[string]string{sec.lastService + "/" + sec.lastKey: sec.lastValue}
	if rec := f.do(t, "POST", lanDNSPath+"/sync", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("sync: %d %s", rec.Code, rec.Body.String())
	}
	set(runtimesettings.KeyLANDNSAllowPrivate, "false")
	if rec := f.do(t, "POST", lanDNSPath+"/sync", `{}`); rec.Code != 422 || !strings.Contains(rec.Body.String(), errCodePrivateNetwork) {
		t.Errorf("an open connection must not outlive the setting: %d %s", rec.Code, rec.Body.String())
	}
	set(runtimesettings.KeyLANDNSRequestsPerMinute, "1")
	if rec := f.do(t, "POST", lanDNSPath+"/sync", `{}`); rec.Code != http.StatusTooManyRequests {
		t.Errorf("budget: %d", rec.Code)
	}
}

func TestLANDNSWait(t *testing.T) {
	for failures, want := range map[int]time.Duration{0: time.Minute, 2: 4 * time.Minute, 50: 30 * time.Minute} {
		if got := lanDNSWait(time.Minute, 30*time.Minute, failures); got != want {
			t.Errorf("%d failures: %s, want %s", failures, got, want)
		}
	}
	if got := lanDNSWait(time.Hour, 30*time.Minute, 3); got != time.Hour {
		t.Errorf("a backoff below the interval must not shorten it: %s", got)
	}
}

func lanDNSAudit(t *testing.T, f *goLiveFixture, action string) store.AuditEntry {
	t.Helper()
	entries, err := f.db.ListAuditEntries(t.Context(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == action {
			return e
		}
	}
	t.Fatalf("no %s entry", action)
	return store.AuditEntry{}
}

func TestLANDNSAuditsAFailedRunOfAGoneClient(t *testing.T) {
	f := previewDomainSetupFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	req := authedRequest(t, f.cookie, "POST", lanDNSPath+"/disconnect", "").WithContext(ctx)
	cancel()
	removed := []landns.Record{{Name: "web.home.arpa"}}
	for _, tc := range []struct {
		action, runErr string
		err            error
		want           int
	}{{auditLANDNSSync, "refused", nil, 502}, {auditLANDNSDisconnect, "", errors.New("busy"), 500}} {
		f.rt.writeLANDNSResult(httptest.NewRecorder(), req, tc.action, landns.Result{Run: &landns.Run{Error: tc.runErr, Removed: removed}}, tc.err)
		if e := lanDNSAudit(t, f, tc.action); e.StatusCode != tc.want || e.ActorID == "unknown" || !strings.Contains(e.Detail, `"removed":"web.home.arpa"`) {
			t.Errorf("%s: %+v", tc.action, e)
		}
	}
}

func TestLANDNSGeneratedNamesAndPublicZones(t *testing.T) {
	f := previewDomainSetupFixture(t)
	f.rt.fixit.store = f.db
	seedAppWithDomains(t, f.db, "web.home.arpa", "router.home.arpa")
	s, err := f.db.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.AppsBaseDomain, s.PrimaryDomain = "home.arpa", "panel.home.arpa"
	if err := f.db.UpdateIngressSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	hosts, err := f.rt.lanDNSHosts(t.Context())
	if err != nil || len(hosts) != 3 {
		t.Fatalf("hosts %+v %v", hosts, err)
	}
	for _, h := range hosts {
		if h.Auto != (h.Name != "router.home.arpa") {
			t.Errorf("%+v", h)
		}
	}
	// The fixture's public DNS provider manages example.com only.
	for zone, local := range map[string]bool{"example.com": false, "home.arpa": true} {
		if err := f.db.SetFixitSetting(t.Context(), "lan_dns_connection", `{"zone":"`+zone+`"}`, "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		req := authedRequest(t, f.cookie, "POST", "/api/v1/apps", "")
		res := f.rt.dnsForAutoDomain(t.Context(), req, "new", "new."+zone)
		if got := strings.Contains(res.Message, "local DNS server"); got != local {
			t.Errorf("%s: %+v", zone, res)
		}
	}
}
