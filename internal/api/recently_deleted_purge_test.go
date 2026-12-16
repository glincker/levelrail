package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func TestPurgeRecentlyDeleted_App(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddEnvRevision(ctx, "web", "me", []string{"A"}, nil, 10, 0); err != nil {
		t.Fatal(err)
	}
	do := func(method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, target, body))
		return rec
	}
	if rec := do(http.MethodDelete, "/api/v1/apps/web", `{"confirm":"web"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	purge := "/api/v1/recently-deleted/app/web"
	if rec := do(http.MethodDelete, purge, `{"confirm":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong confirm = %d, want 400", rec.Code)
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web"); err != nil {
		t.Fatalf("entry must survive a refused purge: %v", err)
	}
	if rec := do(http.MethodDelete, "/api/v1/recently-deleted/database/web", `{"confirm":"web"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("database kind = %d, want 400", rec.Code)
	}
	if rec := do(http.MethodDelete, purge, `{"confirm":"web"}`); rec.Code != http.StatusOK {
		t.Fatalf("purge = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web"); err == nil {
		t.Fatal("entry still listed after purge")
	}
	if revs, _ := db.ListEnvRevisions(ctx, "web", 10); len(revs) != 0 {
		t.Fatalf("kept revisions after purge = %d, want 0", len(revs))
	}
	if rec := do(http.MethodDelete, purge, `{"confirm":"web"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("second purge = %d, want 404", rec.Code)
	}
	if rec := do(http.MethodPost, purge+"/restore", `{"confirm":"web"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("restore after purge = %d, want 404", rec.Code)
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{Action: AuditActionAppPurge})
	if err != nil || len(entries) != 1 {
		t.Fatalf("purge audit entries = %d, err %v, want 1", len(entries), err)
	}
}

func TestPurgeRecentlyDeleted_RootOnlyAndTeamIsolated(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, name := range []string{appA, appB} {
		if err := f.db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: name, Snapshot: `{"name":"` + name + `"}`, DeletedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	del := func(name string, mod func(*http.Request)) int {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/recently-deleted/app/"+name, strings.NewReader(`{"confirm":"`+name+`"}`))
		mod(req)
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	for _, role := range allTeamRoles {
		if got := del(appA, func(r *http.Request) { r.AddCookie(f.cookies[role]) }); got != http.StatusForbidden {
			t.Fatalf("%s purge = %d, want 403", role, got)
		}
	}
	const plaintext = "write-scoped-token" //nolint:gosec // test fixture
	if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok_w", Name: "writer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if got := del(appA, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+plaintext) }); got != http.StatusForbidden {
		t.Fatalf("write token purge = %d, want 403", got)
	}
	for _, name := range []string{appA, appB} {
		if _, err := f.db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, name); err != nil {
			t.Fatalf("%s entry lost by a refused purge: %v", name, err)
		}
	}
}

func TestPurgeRecentlyDeleted_PolicyDenyBlocksPurge(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "web", Snapshot: `{"name":"web"}`, DeletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	const plaintext = "root-token-with-deny" //nolint:gosec // test fixture
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_root", Name: "root", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny-web", Document: `{"Statement":[{"Effect":"Deny","Action":["root","write","read"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_deny", "pol_deny", store.PrincipalTypeToken, "tok_root"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/recently-deleted/app/web", strings.NewReader(`{"confirm":"web"}`))
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied purge = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web"); err != nil {
		t.Fatalf("entry lost by a denied purge: %v", err)
	}
}

func TestPurgeDeletedAppData_DropsEntryInStore(t *testing.T) {
	t.Parallel()
	_, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "web", Snapshot: `{"name":"web"}`, DeletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.PurgeDeletedAppData(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web"); err == nil {
		t.Fatal("undo entry survived the purge transaction")
	}
}

func TestKeptVolumeNames_ListsNamedVolumeNotImageCache(t *testing.T) {
	t.Parallel()
	snap := `{"name":"web","volumes":[{"name":"web-data"},{"name":"` + deploy.NextImageCacheVolume("web") + `"}]}`
	got := keptVolumeNames(snap, "web")
	if len(got) != 1 || got[0] != "web-data" {
		t.Fatalf("kept volumes = %v, want [web-data]", got)
	}
}
