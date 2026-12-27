package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestUndoStaysOpenWhenAStepFails(t *testing.T) {
	t.Parallel()
	f := newGoLiveFixture(t, "203.0.113.5")
	mgr := &flakyDNSManager{failAppendOnce: true}
	f.rt.domainAuto.resolveTarget = func(context.Context, string) (*dnsTarget, error) {
		return &dnsTarget{Manager: mgr, Provider: "fake", Zone: "example.com."}, nil
	}
	run := store.DomainAutomationRun{ID: "run_undo", Domain: "app.example.com", Result: "ok", Steps: "[]", CreatedAt: time.Now(),
		Undo: `[{"kind":"` + undoKindDNSRestore + `","domain":"app.example.com","name":"app","record_type":"A","value":"198.51.100.9","ttl_seconds":60}]`}
	if err := f.db.SaveDomainAutomationRun(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	for i, wantUndone := range []bool{false, true} {
		if rec := f.do(t, http.MethodPost, "/api/v1/domains/automation/runs/run_undo/undo", ""); rec.Code != http.StatusOK {
			t.Fatalf("undo %d = %d %s", i, rec.Code, rec.Body.String())
		}
		got, err := f.db.GetDomainAutomationRun(t.Context(), "run_undo")
		if err != nil || (got.UndoneAt != nil) != wantUndone {
			t.Fatalf("undo %d: undone = %v, err = %v", i, got.UndoneAt, err)
		}
	}
	if len(mgr.recs) != 1 {
		t.Fatalf("records = %+v, want one", mgr.recs)
	}
}

func TestRunsWithoutAppHiddenFromNarrowedCallers(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for id, app := range map[string]string{"run_platform": "", "run_web": "web"} {
		if err := db.SaveDomainAutomationRun(ctx, store.DomainAutomationRun{ID: id, AppName: app, Domain: "app.example.com", Result: "ok", Steps: "[]", Undo: "[]", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	token := seedMatrixToken(t, db, "narrowed", []string{AbilityRead})
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_narrow", Name: "narrow", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["app:other"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_narrow", "pol_narrow", store.PrincipalTypeToken, "narrowed"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/domains/automation/runs", "/api/v1/domains/app.example.com/changes"} {
		rec := bindingsDo(t, rt, http.MethodGet, path, token, "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "run_web") || strings.Contains(rec.Body.String(), "run_platform") {
			t.Errorf("GET %s = %d %s, want only run_web", path, rec.Code, rec.Body.String())
		}
	}
}

func TestRetryReleaseRefusedForStoppedApp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceSuspended(ctx, "shop", true); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveServiceProcesses(ctx, "shop", "shop:v1", map[string]spec.Process{"release": {Command: []string{"migrate"}}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/shop/processes/release/retry", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "stopped") {
		t.Fatalf("retry = %d %s, want stopped refusal", rec.Code, rec.Body.String())
	}
}
