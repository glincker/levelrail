package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionPreviews(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{store.PreviewStatusFailed, store.PreviewStatusFailed, store.PreviewStatusAwaitingApproval, store.PreviewStatusRemoving, store.PreviewStatusActive} {
		id, err := store.NewPreviewEnvironmentID()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
			ID: id, AppName: "web", PRNumber: i + 1, PreviewAppID: "web-pr-" + id, Branch: "feat",
			Status: status, StatusReason: "build-sekrit",
		}); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	items := rt.previewAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || items[0].Link != "/apps/web/previews" {
		t.Fatalf("items = %+v, want one for web", items)
	}
	if want := "2 failed to deploy, 1 waiting for approval"; !strings.Contains(items[0].Detail, want) {
		t.Fatalf("detail = %q, want %q", items[0].Detail, want)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sekrit") {
		t.Fatalf("item carries the status reason: %s", raw)
	}

	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.previewAttentionItems(deniedReq, []string{AbilityRead}); got != nil {
		t.Fatalf("denied caller saw %+v", got)
	}
}
