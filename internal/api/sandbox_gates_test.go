package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type listFailSandboxes struct{ *store.DB }

func (listFailSandboxes) ListSandboxes(context.Context) ([]store.Sandbox, error) {
	return nil, errors.New("sandbox store down")
}

func seedSandboxGateFixture(t *testing.T, db *store.DB, secret string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "api", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "api", "proj_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_g", Name: "g", TokenHash: hashToken(secret), Abilities: []string{AbilityRead, AbilityWrite, AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
}

func postSandboxGate(rt *Router, secret string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/sandboxes", `{"source_app":"api","ref":"main","name":"gate","ttl_seconds":300}`, secret))
	return rec
}

func assertNoSandboxCreated(t *testing.T, db *store.DB) {
	t.Helper()
	if _, err := db.GetDesiredService(context.Background(), "api-gate"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("clone exists after a refused create: %v", err)
	}
	if all, _ := db.ListSandboxes(context.Background()); len(all) != 0 {
		t.Fatalf("sandbox rows = %d, want 0", len(all))
	}
}

func TestSandboxCreateHonorsDenyRuleOnCloneName(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedSandboxGateFixture(t, db, "sbx-deny")
	attachTestPolicy(t, db, "deny-api-clones", "Deny", AbilityWrite, "app:api-*", store.PrincipalTypeToken, "tok_g")
	rec := postSandboxGate(rt, "sbx-deny")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "an access rule denies creating an app named api-gate") {
		t.Fatalf("create = %d %s, want 403 deny", rec.Code, rec.Body.String())
	}
	assertNoSandboxCreated(t, db)
}

func TestSandboxCreateRefusedWhileFrozen(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedSandboxGateFixture(t, db, "sbx-frozen")
	rt.deploySafety = db
	if err := db.SetEmergencyLock(context.Background(), "tester", "drill", time.Now()); err != nil {
		t.Fatal(err)
	}
	rec := postSandboxGate(rt, "sbx-frozen")
	if rec.Code != http.StatusLocked {
		t.Fatalf("create = %d %s, want 423", rec.Code, rec.Body.String())
	}
	assertNoSandboxCreated(t, db)
}

func TestSandboxCreateRefusedWhenCapCheckFails(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedSandboxGateFixture(t, db, "sbx-cap")
	rt.apps = listFailSandboxes{db}
	rec := postSandboxGate(rt, "sbx-cap")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("create = %d %s, want 503", rec.Code, rec.Body.String())
	}
	assertNoSandboxCreated(t, db)
}
