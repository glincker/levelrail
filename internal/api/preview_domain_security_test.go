package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/libdns/libdns"
)

func trackWildcard(t *testing.T, f *goLiveFixture, domain, name, value string) {
	t.Helper()
	row := store.ManagedDNSRecord{Domain: domain, Provider: "fake", Zone: "example.com.", Name: name, RecordType: "A", Value: value}
	if err := f.db.SaveManagedDNSRecord(context.Background(), row); err != nil {
		t.Fatal(err)
	}
}

func disablePreviewDomain(t *testing.T, f *goLiveFixture) previewDomainDisableResponse {
	t.Helper()
	rec := f.do(t, http.MethodDelete, previewDomainBase, "")
	var out previewDomainDisableResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body.String())
	}
	return out
}

func TestPreviewDomainDisableKeepsAppsBaseWildcard(t *testing.T) {
	base := libdns.RR{Name: "*.preview", Type: "A", Data: "203.0.113.5", TTL: time.Minute}
	f := previewDomainSetupFixture(t, base)
	setIngressDomainsGoLive(t, f, "preview.example.com")
	trackWildcard(t, f, "*.preview.example.com", "*.preview", "203.0.113.5")
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body.String())
	}
	out := disablePreviewDomain(t, f)
	if !out.Disabled || len(out.Removed) != 1 || out.Removed[0].DNS != dnsResultLeftInPlace {
		t.Fatalf("disable = %+v", out)
	}
	if len(f.mgr.recs) != 1 {
		t.Fatalf("the base wildcard was deleted: %v", f.mgr.recs)
	}
	if rows, _ := f.db.ListManagedDNSRecords(context.Background(), "*.preview.example.com"); len(rows) != 1 {
		t.Fatalf("the base tracking row was dropped: %v", rows)
	}
}

// A record that is gone or changed is reported as left in place, audited, and its tracking row is
// cleared because it is no longer the record Levelrail wrote.
func TestPreviewDomainDisableReportsLeftInPlace(t *testing.T) {
	f := previewDomainSetupFixture(t)
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d", rec.Code)
	}
	f.mgr.recs = nil
	out := disablePreviewDomain(t, f)
	if len(out.Removed) != 1 || out.Removed[0].DNS != dnsResultLeftInPlace {
		t.Fatalf("removed = %+v", out.Removed)
	}
	actions := previewAuditActions(t, f)
	if !hasAction(actions, store.AuditActionDNSRecordLeftInPlace) || hasAction(actions, store.AuditActionDNSRecordDeleted) {
		t.Fatalf("audit actions = %v", actions)
	}
	if rows, _ := f.db.ListManagedDNSRecords(context.Background(), "*.preview.example.com"); len(rows) != 0 {
		t.Fatalf("tracking row kept: %v", rows)
	}
}

func TestPreviewDomainSetupRefusesSwitchingDomains(t *testing.T) {
	f := previewDomainSetupFixture(t)
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"a.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup a = %d", rec.Code)
	}
	rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"b.example.com","confirm":true}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("setup b = %d %s", rec.Code, rec.Body.String())
	}
	if len(f.mgr.recs) != 1 || f.rt.previewDomainSetting(context.Background()) != "a.example.com" {
		t.Fatalf("state changed by a refused switch: %v", f.mgr.recs)
	}
	// The same domain again is idempotent.
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"a.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("repeat a = %d", rec.Code)
	}
}

func TestPreviewDomainSetupConcurrentDifferentDomains(t *testing.T) {
	f := previewDomainSetupFixture(t)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i, d := range []string{"a.example.com", "b.example.com"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"`+d+`","confirm":true}`).Code
		}()
	}
	wg.Wait()
	ok, conflict := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
			conflict++
		}
	}
	if ok != 1 || conflict != 1 || len(f.mgr.recs) != 1 {
		t.Fatalf("codes = %v records = %v", codes, f.mgr.recs)
	}
}

type failSetStore struct{ runtimesettings.Store }

func (failSetStore) SetRuntimeSetting(context.Context, string, string, string, time.Time) error {
	return errors.New("disk full")
}

func TestPreviewDomainSetupRestoresReplacedRecordWhenSaveFails(t *testing.T) {
	foreign := libdns.RR{Name: "*.preview", Type: "A", Data: "198.51.100.9", TTL: time.Minute}
	f := previewDomainSetupFixture(t, foreign)
	f.rt.runtimeSettings = runtimesettings.New(failSetStore{f.db}, func(string) (string, bool) { return "", false })
	rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true,"replace":true}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body.String())
	}
	if len(f.mgr.recs) != 1 || f.mgr.recs[0].RR().Data != "198.51.100.9" {
		t.Fatalf("the original record was not restored: %v", f.mgr.recs)
	}
}

func TestPreviewWildcardStateRidesOutProviderErrors(t *testing.T) {
	f := previewDomainSetupFixture(t)
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d", rec.Code)
	}
	clock := time.Now()
	f.rt.pdState.now = func() time.Time { return clock }
	good := f.rt.domainAuto.resolveTarget
	ctx := context.Background()
	f.rt.pdState.spawn = func(fn func()) { fn() }
	// The first pass only schedules the refresh; the second one sees its result.
	confirmed := func() bool {
		f.rt.PreviewWildcardState(ctx)
		_, c, _, _ := f.rt.PreviewWildcardState(ctx)
		return c
	}
	if !confirmed() {
		t.Fatal("not confirmed after setup")
	}
	f.rt.domainAuto.resolveTarget = func(context.Context, string) (*dnsTarget, error) { return nil, errors.New("429 too many requests") }
	for i := 0; i < 3; i++ {
		clock = clock.Add(time.Minute)
		if !confirmed() {
			t.Fatalf("pass %d flipped to false on a provider error inside the lifetime", i)
		}
	}
	clock = clock.Add(11 * time.Minute)
	if confirmed() {
		t.Fatal("still confirmed after the lifetime with no answer")
	}
	f.rt.domainAuto.resolveTarget = good
	clock = clock.Add(4 * time.Minute)
	if !confirmed() {
		t.Fatal("not confirmed again once the provider answers")
	}
	f.mgr.recs = nil
	clock = clock.Add(4 * time.Minute)
	if confirmed() {
		t.Fatal("a definite absent answer must drop at once")
	}
}

func TestPreviewDomainStatusReusesCachedProviderAnswer(t *testing.T) {
	f := previewDomainSetupFixture(t)
	f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`)
	clock := time.Now()
	f.rt.pdState.now = func() time.Time { return clock }
	calls := 0
	good := f.rt.domainAuto.resolveTarget
	f.rt.domainAuto.resolveTarget = func(c context.Context, d string) (*dnsTarget, error) {
		calls++
		return good(c, d)
	}
	f.do(t, http.MethodGet, previewDomainBase+"/status", "")
	first := calls
	for i := 0; i < 3; i++ {
		f.do(t, http.MethodGet, previewDomainBase+"/status", "")
	}
	if first == 0 || calls != first {
		t.Fatalf("provider calls: first=%d total=%d", first, calls)
	}
}

func TestPreviewDomainSettingIgnoresUnsafeValues(t *testing.T) {
	for _, bad := range []string{"dash.example.com", "example.com", "co.uk"} {
		f := previewDomainSetupFixture(t)
		setIngressDomainsGoLive(t, f, "")
		// Straight into the store, the way a check-skipping write would.
		if err := f.db.SetRuntimeSetting(context.Background(), runtimesettings.KeyPreviewsDomain, bad, "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		f.rt.runtimeSettings = runtimesettings.New(f.db, func(string) (string, bool) { return "", false })
		if got := f.rt.previewDomainSetting(context.Background()); got != "" {
			t.Fatalf("%q reached the host code as %q", bad, got)
		}
	}
	env := func(k string) (string, bool) {
		if k == "APP_PREVIEWS_DOMAIN" {
			return "example.com", true
		}
		return "", false
	}
	f := previewDomainSetupFixture(t)
	setIngressDomainsGoLive(t, f, "")
	f.rt.runtimeSettings = runtimesettings.New(f.db, env)
	if got := f.rt.previewDomainSetting(context.Background()); got != "" {
		t.Fatalf("env seed reached the host code as %q", got)
	}
}

// A provider that never answers must not hold up an ingress pass, and a short outage inside the
// lifetime keeps the wildcard.
func TestPreviewWildcardIngressNeverWaitsOnProvider(t *testing.T) {
	f := previewDomainSetupFixture(t)
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d", rec.Code)
	}
	clock := time.Now()
	f.rt.pdState.now = func() time.Time { return clock }
	var pending []func()
	f.rt.pdState.spawn = func(fn func()) { pending = append(pending, fn) }
	ctx := context.Background()
	f.rt.PreviewWildcardState(ctx)
	if len(pending) != 1 {
		t.Fatalf("refreshes scheduled = %d", len(pending))
	}
	pending[0]()
	pending = nil
	if _, c, _, _ := f.rt.PreviewWildcardState(ctx); !c {
		t.Fatal("not confirmed after the refresh")
	}
	hung := make(chan struct{})
	t.Cleanup(func() { close(hung) })
	f.rt.domainAuto.resolveTarget = func(context.Context, string) (*dnsTarget, error) {
		<-hung
		return nil, errors.New("hung")
	}
	clock = clock.Add(4 * time.Minute)
	done := make(chan bool)
	go func() {
		_, c, _, _ := f.rt.PreviewWildcardState(ctx)
		done <- c
	}()
	select {
	case c := <-done:
		if !c {
			t.Fatal("a short outage inside the lifetime dropped the wildcard")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the ingress pass waited on the provider")
	}
	if len(pending) != 1 {
		t.Fatalf("refreshes scheduled = %d", len(pending))
	}
}

func TestPreviewDomainDisableKeepsSettingWhenRecordStays(t *testing.T) {
	f := previewDomainSetupFixture(t)
	if rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("setup = %d", rec.Code)
	}
	good := f.rt.domainAuto.resolveTarget
	f.rt.domainAuto.resolveTarget = func(context.Context, string) (*dnsTarget, error) { return nil, errors.New("provider down") }
	rec := f.do(t, http.MethodDelete, previewDomainBase, "")
	var out previewDomainDisableResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusBadGateway || out.Disabled || len(out.Leftover) != 1 {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body.String())
	}
	if f.rt.previewDomainRaw(context.Background()) != "preview.example.com" {
		t.Fatal("the setting was cleared although the record stays")
	}
	rec = f.do(t, http.MethodDelete, previewDomainBase+"?force=true", "")
	if rec.Code != http.StatusOK || f.rt.previewDomainRaw(context.Background()) != "" {
		t.Fatalf("forced disable = %d %s", rec.Code, rec.Body.String())
	}
	f.rt.domainAuto.resolveTarget = good
}

func TestPreviewDomainSetupBlocksPrivateTarget(t *testing.T) {
	f := newGoLiveFixture(t, "10.0.0.5")
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(string) (string, bool) { return "", false })
	if _, err := f.rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyPreviewsDomainPrivateIP, json.RawMessage(`"block"`), "test"); err != nil {
		t.Fatal(err)
	}
	rec := f.do(t, http.MethodPost, previewDomainBase+"/setup", `{"domain":"preview.example.com","confirm":true}`)
	if rec.Code != http.StatusUnprocessableEntity || len(f.mgr.recs) != 0 || f.rt.previewDomainRaw(context.Background()) != "" {
		t.Fatalf("setup = %d recs = %v", rec.Code, f.mgr.recs)
	}
}
