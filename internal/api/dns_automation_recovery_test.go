package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cutover"
	"github.com/glincker/levelrail/internal/store"
	"github.com/libdns/libdns"
)

// flakyDNSManager applies a write and then reports it as failed.
type flakyDNSManager struct {
	fakeDNSManager
	failDelete, failAppendOnce bool
}

func (m *flakyDNSManager) DeleteRecords(ctx context.Context, z string, recs []libdns.Record) ([]libdns.Record, error) {
	if m.failDelete {
		_, _ = m.fakeDNSManager.DeleteRecords(ctx, z, recs[:1])
		return nil, errors.New("timeout")
	}
	return m.fakeDNSManager.DeleteRecords(ctx, z, recs)
}

func (m *flakyDNSManager) AppendRecords(ctx context.Context, z string, recs []libdns.Record) ([]libdns.Record, error) {
	out, err := m.fakeDNSManager.AppendRecords(ctx, z, recs)
	if m.failAppendOnce {
		m.failAppendOnce = false
		return nil, errors.New("timeout")
	}
	return out, err
}

type fakeProxy struct{ set []string }

func (p *fakeProxy) SetProxied(_ context.Context, _, _, _, content string, _ bool) (int, error) {
	p.set = append(p.set, content)
	return 1, nil
}

func (p *fakeProxy) ProxyDrift(context.Context, string, string, string, string, bool) (int, int, error) {
	return 1, 1, nil
}

func oldA(value string) libdns.RR {
	return libdns.RR{Name: "app", Type: "A", Data: value, TTL: time.Minute}
}

func applyReplace(t *testing.T, target *dnsTarget) (domainDNSResult, []undoAction) {
	t.Helper()
	f := newGoLiveFixture(t, "203.0.113.5")
	f.rt.domainAuto.resolveTarget = func(context.Context, string) (*dnsTarget, error) { return target, nil }
	return f.rt.applyDomainDNS(context.Background(), nil, "web", "app.example.com", dnsOpts{Mode: dnsModeAuto, Replace: true, CanWrite: true})
}

func TestApplyDomainDNSRestoresAfterPartialDelete(t *testing.T) {
	t.Parallel()
	mgr := &flakyDNSManager{failDelete: true, fakeDNSManager: fakeDNSManager{recs: []libdns.Record{oldA("198.51.100.9"), oldA("198.51.100.10")}}}
	res, undo := applyReplace(t, &dnsTarget{Manager: mgr, Provider: "fake", Zone: "example.com."})
	if res.DNS != dnsResultError || len(undo) != 0 || !strings.Contains(res.Message, "restored") {
		t.Fatalf("result = %+v undo = %+v", res, undo)
	}
	if len(mgr.recs) != 2 || !zoneHas(mgr.recs, oldA("198.51.100.9")) || !zoneHas(mgr.recs, oldA("198.51.100.10")) {
		t.Fatalf("records = %+v", mgr.recs)
	}
}

func TestApplyDomainDNSDoesNotRestoreOverAnAmbiguousCreate(t *testing.T) {
	t.Parallel()
	mgr := &flakyDNSManager{failAppendOnce: true, fakeDNSManager: fakeDNSManager{recs: []libdns.Record{oldA("198.51.100.9")}}}
	res, undo := applyReplace(t, &dnsTarget{Manager: mgr, Provider: "fake", Zone: "example.com."})
	if res.DNS != dnsResultError || len(undo) != 2 {
		t.Fatalf("result = %+v undo = %+v", res, undo)
	}
	if len(mgr.recs) != 1 || mgr.recs[0].RR().Data != "203.0.113.5" {
		t.Fatalf("records = %+v", mgr.recs)
	}
}

func TestApplyDomainDNSRestoreKeepsProxy(t *testing.T) {
	t.Parallel()
	mgr := &flakyDNSManager{failDelete: true, fakeDNSManager: fakeDNSManager{recs: []libdns.Record{oldA("198.51.100.9")}}}
	proxy := &fakeProxy{}
	applyReplace(t, &dnsTarget{Manager: mgr, Provider: "cloudflare", Zone: "example.com.", Proxy: proxy})
	if len(proxy.set) != 1 || proxy.set[0] != "198.51.100.9" {
		t.Fatalf("proxied = %v", proxy.set)
	}
}

// assertRestoreRun checks that a failed replace left a saved run holding the removed record.
func assertRestoreRun(t *testing.T, db *store.DB) {
	t.Helper()
	runs, err := db.ListDomainAutomationRuns(t.Context(), 5)
	if err != nil || len(runs) != 1 || !strings.Contains(runs[0].Undo, "198.51.100.9") {
		t.Fatalf("runs = %+v err = %v", runs, err)
	}
}

func rejectingTarget(name string) func(context.Context, string) (*dnsTarget, error) {
	mgr := &errDNSManager{writeErr: errors.New("rejected"), fakeDNSManager: fakeDNSManager{recs: []libdns.Record{
		libdns.RR{Name: name, Type: "A", Data: "198.51.100.9", TTL: time.Minute}}}}
	return func(context.Context, string) (*dnsTarget, error) {
		return &dnsTarget{Manager: mgr, Provider: "fake", Zone: "example.com."}, nil
	}
}

func TestBaseWildcardSavesUndoRun(t *testing.T) {
	t.Parallel()
	f := newGoLiveFixture(t, "203.0.113.5")
	if _, err := f.db.ExecContext(t.Context(), `UPDATE ingress_settings SET apps_base_domain = 'apps.example.com'`); err != nil {
		t.Fatal(err)
	}
	f.rt.domainAuto.resolveTarget = rejectingTarget("*.apps")
	rec := f.do(t, http.MethodPost, "/api/v1/settings/ingress/apps-base-domain/wildcard", `{"confirm":true,"replace":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	assertRestoreRun(t, f.db)
}

func TestStatusPageDomainDNSSavesUndoRun(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	rt.publicHost = "203.0.113.10"
	rt.detectPublicIPs = func(context.Context) []string { return nil }
	rt.domainAuto.resolveTarget = rejectingTarget("status")
	if rec := putStatusDomain(t, rt, cookie, "status.example.com"); rec.Code != http.StatusOK {
		t.Fatalf("set domain = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/domain/dns", `{"confirm":true,"replace":true}`); rec.Code != http.StatusOK {
		t.Fatalf("dns = %d, body = %s", rec.Code, rec.Body.String())
	}
	assertRestoreRun(t, db)
}

func TestCutoverApplyFailureSavesUndoRun(t *testing.T) {
	t.Parallel()
	f := newGoLiveFixture(t, "203.0.113.5")
	f.rt.domainAuto.resolveTarget = rejectingTarget("app")
	item := store.AppImportItem{SessionID: "s1", SourceID: "a", TargetName: "web", State: store.AppImportVerified, Selected: true, Domains: []string{"app.example.com"}}
	if err := f.db.CreateAppImportSession(t.Context(), store.AppImportSession{ID: "s1", CreatedAt: time.Now()}, []store.AppImportItem{item}); err != nil {
		t.Fatal(err)
	}
	if _, err := (cutoverBackend{rt: f.rt}).Apply(t.Context(), "app.example.com"); err == nil {
		t.Fatal("want an error")
	}
	assertRestoreRun(t, f.db)
}

func TestUndoAndCutoverRestoreKeepProxy(t *testing.T) {
	t.Parallel()
	f := newGoLiveFixture(t, "203.0.113.5")
	proxy := &fakeProxy{}
	target := &dnsTarget{Manager: &fakeDNSManager{}, Provider: "cloudflare", Zone: "example.com.", Proxy: proxy}
	f.rt.domainAuto.resolveTarget = func(context.Context, string) (*dnsTarget, error) { return target, nil }
	u := restoreUndo("app.example.com", oldA("198.51.100.9"), proxyState{on: []libdns.RR{oldA("198.51.100.9")}})
	if _, err := f.rt.undoOne(t.Context(), nil, "web", u); err != nil {
		t.Fatal(err)
	}
	prev := []cutover.Record{{Name: "app", Type: "A", Value: "198.51.100.9", Proxied: true}}
	if err := (cutoverBackend{rt: f.rt}).Restore(t.Context(), "app.example.com", prev, nil); err != nil {
		t.Fatal(err)
	}
	if len(proxy.set) != 2 {
		t.Fatalf("proxied = %v", proxy.set)
	}
}
