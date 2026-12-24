package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestEnvRename(t *testing.T) {
	f := newEnvFixture(t)
	ctx := t.Context()
	const path = "/api/v1/apps/web/env/apply"
	moveDB := `{"rename":{"DB_PASSWORD":"PG_PASSWORD"}}`

	writeOnly := restoreGateToken(t, f, "rn1", []string{AbilityWrite})
	if rec := f.serve(bearerRequest(http.MethodPost, path, moveDB, writeOnly)); rec.Code != http.StatusForbidden {
		t.Fatalf("secret rename without write:sensitive = %d, want 403", rec.Code)
	}
	f.do(t, f.cookie, http.MethodPost, path, `{"rename":{"DB_PASSWORD":"PORT"}}`, http.StatusConflict)
	f.do(t, f.cookie, http.MethodPost, path, `{"rename":{"NOPE":"OTHER"}}`, http.StatusNotFound)

	if err := f.db.SetSecretLocked(ctx, "web", "DB_PASSWORD", true); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetPreviewEnvExclude(ctx, "web", "DB_PASSWORD", true); err != nil {
		t.Fatal(err)
	}
	f.do(t, f.cookie, http.MethodPost, path, moveDB, http.StatusConflict)
	rec := f.do(t, f.cookie, http.MethodPost, path, `{"overwrite_locked":true,"rename":{"DB_PASSWORD":"PG_PASSWORD"}}`, http.StatusOK)
	assertNoSecretValues(t, "secret rename", rec.Body.String())

	svc, err := f.db.GetDesiredService(ctx, "web")
	if err != nil || strings.Join(store.SecretEnvNames(svc.SecretEnv), ",") != "PG_PASSWORD" {
		t.Fatalf("declared secrets = %v, %v", svc.SecretEnv, err)
	}
	m := f.rt.secrets.(*secrets.Manager)
	if v, err := m.Resolve(ctx, "web", "PG_PASSWORD"); err != nil || v != storedSecretValue {
		t.Fatalf("renamed secret did not keep its value: %v", err)
	}
	if _, err := m.Resolve(ctx, "web", "DB_PASSWORD"); err == nil {
		t.Fatal("old secret row is still stored")
	}
	if _, locked, _ := f.db.GetSecretKeyLocked(ctx, "web", "PG_PASSWORD"); !locked {
		t.Fatal("rename dropped the lock")
	}
	if ex, _ := f.db.ListPreviewEnvExcludes(ctx, "web"); strings.Join(ex, ",") != "PG_PASSWORD" {
		t.Fatalf("preview excludes = %v", ex)
	}

	// A plain value masked only by its name stays masked under a harmless one.
	f.do(t, f.cookie, http.MethodPost, path, `{"rename":{"API_SECRET":"GREETING"}}`, http.StatusOK)
	svc, _ = f.db.GetDesiredService(ctx, "web")
	if _, old := svc.Env["API_SECRET"]; old || svc.Env["GREETING"] != plainSecretValue {
		t.Fatal("plain rename did not move the value")
	}
	assertNoSecretValues(t, "app after rename", f.do(t, f.cookie, http.MethodGet, "/api/v1/apps/web", "", http.StatusOK).Body.String())

	if err := f.db.SetServicePreviewEnvOverride(ctx, "web", "PORT", ptrTo("1")); err != nil {
		t.Fatal(err)
	}
	f.do(t, f.cookie, http.MethodPost, path, `{"rename":{"PORT":"HTTP_PORT"}}`, http.StatusConflict)

	entries, err := f.db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	audited := false
	for _, e := range entries {
		assertNoSecretValues(t, "audit", e.Detail)
		audited = audited || strings.Contains(e.Detail, `"renamed":{"DB_PASSWORD":"PG_PASSWORD"}`)
	}
	if !audited {
		t.Fatal("rename was not audited")
	}
}
