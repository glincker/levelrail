package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionIaCExportDrift(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"web", "gone"} {
		if err := db.SetIaCExportTarget(ctx, store.IaCExportTarget{App: app, Repo: "org/secret-repo", Path: "infra/app.yaml", Base: "main"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetIaCDriftResult(ctx, app, "differs", "abc", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	items := rt.iacExportDriftAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "web" || items[0].Link != "/apps/web" {
		t.Fatalf("items = %+v, want one for web", items)
	}
	assertNoText(t, items, "secret-repo", "infra/app.yaml")
	if got := rt.iacExportDriftAttentionItems(req, nil); got != nil {
		t.Fatalf("without read ability items = %+v", got)
	}

	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.iacExportDriftAttentionItems(deniedReq, []string{AbilityRead}); got != nil {
		t.Fatalf("denied caller saw %+v", got)
	}

	if err := db.SetIaCDriftResult(ctx, "web", "same", "def", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := rt.iacExportDriftAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("good check did not clear: %+v", got)
	}
}
