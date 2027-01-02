package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionWebhookInbox(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	now := time.Now()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	svc, err := rt.apps.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	incarnation, err := rt.terminalRecordingIncarnation(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	hook := store.WebhookInboxHook{ID: "h1", AppName: "web", Incarnation: incarnation, Name: "gh", Mode: "github", TokenHash: "x", Enabled: true, CreatedAt: now, UpdatedAt: now}
	if err := db.CreateWebhookInboxHook(ctx, hook); err != nil {
		t.Fatal(err)
	}
	d := store.WebhookInboxDelivery{
		ID: "d1", HookID: "h1", AppName: "web", Incarnation: incarnation, DedupeKey: "k1", Size: 11,
		ReceivedAt: now, Headers: map[string][]string{"X-Token": {"head-sekrit"}}, Body: []byte("body-sekrit"),
	}
	if _, _, err := db.AddWebhookInboxDelivery(ctx, d, store.WebhookInboxLimits{AppPending: 10, AppPendingBytes: 1 << 20, GlobalBytes: 1 << 20}); err != nil {
		t.Fatal(err)
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	if got := rt.webhookInboxAttentionItems(req, []string{AbilityRead}, now); got != nil {
		t.Fatalf("far from the drop raised %+v", got)
	}
	// The default retention is 336h and the default warning 48h.
	late := now.Add(300 * time.Hour)
	items := rt.webhookInboxAttentionItems(req, []string{AbilityRead}, late)
	if len(items) != 1 || items[0].Subject != "web" || items[0].Params["count"] != "1" {
		t.Fatalf("items = %+v, want one for web", items)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sekrit") {
		t.Fatalf("item carries delivery content: %s", raw)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.webhookInboxAttentionItems(deniedReq, []string{AbilityRead}, late); got != nil {
		t.Fatalf("denied caller saw %+v", got)
	}
}
