package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestWebhookRejectedAttention(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	deliver := func(valid bool) {
		rt.saveWebhookDelivery(ctx, "web", "github", "push", nil, valid, true, http.StatusUnauthorized, []byte("body-sekrit"), "invalid signature", "")
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	deliver(false)
	if got := rt.webhookRejectedAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("one rejection raised %+v", got)
	}
	deliver(false)
	items := rt.webhookRejectedAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "web" || items[0].Link != "/apps/web/source" {
		t.Fatalf("items = %+v, want one for web", items)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sekrit") {
		t.Fatalf("item carries delivery content: %s", raw)
	}
	if got := rt.webhookRejectedAttentionItems(req, nil); got != nil {
		t.Fatalf("without read ability items = %+v", got)
	}

	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.webhookRejectedAttentionItems(deniedReq, []string{AbilityRead}); got != nil {
		t.Fatalf("denied caller saw %+v", got)
	}

	deliver(true)
	if got := rt.webhookRejectedAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("verified delivery did not clear: %+v", got)
	}
}
